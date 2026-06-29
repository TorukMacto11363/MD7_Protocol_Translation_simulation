// Package main implements the MD7 Bridge Gateway for the simulation environment.
//
// The gateway translates between DTN7 Bundle Protocol and Meshtastic LoRa mesh
// networking. In simulation mode it uses TCP connections and fake Meshtastic nodes
// instead of real hardware.
//
// Usage:
//
//	Bridge 1 (DTN side A): go run main.go :9000 dtn://test/bridge1 http://localhost:8080/rest
//	Bridge 2 (DTN side B): go run main.go :9001 dtn://node2/bridge http://localhost:8081/rest
package main

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/TorukMacto/md7-bridge/internal/fragment"
)

// BundlePayload holds the decoded content of a DTN bundle after fetching from dtnd.
// The payload may be plain text or JSON-wrapped Meshtastic metadata.
type BundlePayload struct {
	From    string `json:"from"`
	To      string `json:"to"`
	Payload string `json:"payload"`
}

// MeshPacket represents a packet exchanged between the bridge and the
// fake Meshtastic nodes over TCP. In real hardware this would be a
// protobuf-encoded Meshtastic packet transmitted over LoRa radio.
type MeshPacket struct {
	From     uint32
	To       uint32
	ID       uint32
	Payload  []byte
	HopLimit uint8
}

// Command-line configurable values — overridden by os.Args in main()
var (
	dtn7REST  = "http://localhost:8080/rest"
	meshPort  = ":9000"
	bridgeEID = "dtn://test/bridge1"
)

// Global reassembler collects incoming fragments and reconstructs bundles.
// Incomplete bundles are discarded after 2 minutes in simulation.
var reassembler = fragment.NewReassembler(2 * time.Minute)

// DTN7 REST API request/response types

type RegisterRequest struct {
	EndpointId string `json:"endpoint_id"`
}

type RegisterResponse struct {
	Error string `json:"error"`
	UUID  string `json:"uuid"`
}

type BuildRequest struct {
	UUID string                 `json:"uuid"`
	Args map[string]interface{} `json:"arguments"`
}

type BuildResponse struct {
	Error string `json:"error"`
}

type FetchRequest struct {
	UUID string `json:"uuid"`
}

// registerEndpoint registers the bridge's EID with dtnd and returns the
// session UUID used for all subsequent fetch and build calls.
func registerEndpoint() (string, error) {
	body, _ := json.Marshal(RegisterRequest{EndpointId: bridgeEID})

	resp, err := http.Post(dtn7REST+"/register", "application/json", bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("register request failed: %w", err)
	}
	defer resp.Body.Close()

	var result RegisterResponse
	json.NewDecoder(resp.Body).Decode(&result)
	if result.Error != "" {
		return "", fmt.Errorf("register error: %s", result.Error)
	}

	fmt.Printf("Registered as %s (UUID: %s)\n", bridgeEID, result.UUID)
	return result.UUID, nil
}

// sendBundle injects a new DTN bundle into dtnd via the /build endpoint.
// The bundle travels from srcEID to dstEID with the given payload.
func sendBundle(uuid, srcEID, dstEID string, payload []byte) error {
	body, _ := json.Marshal(BuildRequest{
		UUID: uuid,
		Args: map[string]interface{}{
			"source":                 srcEID,
			"destination":            dstEID,
			"payload_block":          string(payload),
			"creation_timestamp_now": true,
			"lifetime":               "24h",
		},
	})

	resp, err := http.Post(dtn7REST+"/build", "application/json", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("build request failed: %w", err)
	}
	defer resp.Body.Close()

	var result BuildResponse
	json.NewDecoder(resp.Body).Decode(&result)
	if result.Error != "" {
		return fmt.Errorf("build error: %s", result.Error)
	}

	fmt.Printf("  Bundle sent: %s -> %s\n", srcEID, dstEID)
	return nil
}

// fetchBundles polls dtnd for any bundles addressed to this bridge's EID.
// Returns a slice of decoded payloads. Skips any bundles with decode errors.
func fetchBundles(uuid string) ([]BundlePayload, error) {
	body, _ := json.Marshal(FetchRequest{UUID: uuid})

	resp, err := http.Post(dtn7REST+"/fetch", "application/json", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("fetch request failed: %w", err)
	}
	defer resp.Body.Close()

	rawBody, _ := io.ReadAll(resp.Body)

	var fetchResp struct {
		Error   string `json:"error"`
		Bundles []struct {
			PayloadBlock struct {
				Data string `json:"data"` // base64-encoded payload
			} `json:"payloadBlock"`
		} `json:"bundles"`
	}

	if err := json.Unmarshal(rawBody, &fetchResp); err != nil {
		return nil, fmt.Errorf("parse error: %w", err)
	}
	if fetchResp.Error != "" {
		return nil, fmt.Errorf("fetch error: %s", fetchResp.Error)
	}

	var payloads []BundlePayload
	for _, bundle := range fetchResp.Bundles {
		decoded, err := base64.StdEncoding.DecodeString(bundle.PayloadBlock.Data)
		if err != nil {
			fmt.Printf("  Warning: could not decode payload: %v\n", err)
			continue
		}
		var bp BundlePayload
		if err := json.Unmarshal(decoded, &bp); err != nil {
			// Payload is plain text, not a JSON envelope
			bp = BundlePayload{From: "unknown", To: "unknown", Payload: string(decoded)}
		}
		payloads = append(payloads, bp)
	}
	return payloads, nil
}

// sendFragmented splits a payload into JSON fragments and sends each one
// over the TCP connection to the fake Meshtastic node with a 4-byte length prefix.
func sendFragmented(conn net.Conn, payload []byte) error {
	fragments := fragment.Fragmentize(payload)
	fmt.Printf("  Splitting %d bytes into %d fragment(s)\n", len(payload), len(fragments))

	for _, f := range fragments {
		data, err := json.Marshal(f)
		if err != nil {
			return fmt.Errorf("fragment encode error: %w", err)
		}
		binary.Write(conn, binary.BigEndian, uint32(len(data)))
		conn.Write(data)
		fmt.Printf("  Sent %s\n", f.String())
		time.Sleep(100 * time.Millisecond)
	}
	return nil
}

// startFetchLoop runs in a goroutine for Bridge 1 only.
// It polls dtnd every 5 seconds and forwards any new bundles to the
// connected fake Meshtastic node as fragments.
func startFetchLoop(uuid string, meshConn *net.Conn) {
	fmt.Printf("[%s] Fetch loop started — polling every 5 seconds\n", bridgeEID)
	for {
		time.Sleep(5 * time.Second)

		bundles, err := fetchBundles(uuid)
		if err != nil || len(bundles) == 0 {
			continue
		}

		fmt.Printf("\n[DTN->MESH] Fetched %d bundle(s)\n", len(bundles))
		for _, bp := range bundles {
			fmt.Printf("  Payload: %q (%d bytes)\n", truncate(bp.Payload, 50), len(bp.Payload))

			if meshConn == nil || *meshConn == nil {
				fmt.Printf("  No Meshtastic node connected yet\n")
				continue
			}
			if err := sendFragmented(*meshConn, []byte(bp.Payload)); err != nil {
				fmt.Printf("  Fragment send failed: %v\n", err)
			}
		}
	}
}

// handleMeshConnection manages one TCP connection from a fake Meshtastic node.
// It reads incoming packets (fragments or plain MeshPackets) and delivers them
// to the local dtnd instance. Bridge 1 also starts the fetch loop here.
func handleMeshConnection(conn net.Conn, uuid string) {
	defer conn.Close()
	fmt.Printf("[%s] Meshtastic node connected\n", bridgeEID)

	// Only Bridge 1 fetches from dtnd and pushes to Meshtastic.
	// Bridge 2 only receives from Meshtastic and delivers to dtnd.
	if bridgeEID == "dtn://test/bridge1" {
		go startFetchLoop(uuid, &conn)
	}

	for {
		var length uint32
		if err := binary.Read(conn, binary.BigEndian, &length); err != nil {
			fmt.Printf("[%s] Node disconnected\n", bridgeEID)
			return
		}

		data := make([]byte, length)
		if _, err := io.ReadFull(conn, data); err != nil {
			fmt.Printf("[%s] Read error: %v\n", bridgeEID, err)
			return
		}

		// Try to decode as a JSON fragment first.
		// If BundleID is non-empty it is a fragment, otherwise treat as a MeshPacket.
		var f fragment.Fragment
		if err := json.Unmarshal(data, &f); err == nil && f.BundleID != "" {
			fmt.Printf("\n[MESH->REASSEMBLER] Received fragment: %s\n", f.String())

			payload, complete := reassembler.AddFragment(&f)
			if complete {
				localAppEID := strings.Replace(bridgeEID, "bridge", "app", 1)
				fmt.Printf("\n[REASSEMBLER->DTN7] Bundle complete — delivering to %s\n", localAppEID)

				if err := sendBundle(uuid, bridgeEID, localAppEID, payload); err != nil {
					fmt.Printf("  Delivery failed: %v\n", err)
				} else {
					fmt.Printf("\n+------------------------------------------+\n")
					fmt.Printf("|  BUNDLE DELIVERED TO DTN SUCCESSFULLY    |\n")
					fmt.Printf("|  Endpoint: %-30s |\n", localAppEID)
					fmt.Printf("|  Size: %-35d |\n", len(payload))
					fmt.Printf("+------------------------------------------+\n\n")
				}
			}
		} else {
			// Plain MeshPacket — wrap metadata and forward to dtnd
			var pkt MeshPacket
			json.Unmarshal(data, &pkt)
			fmt.Printf("\n[MESH->DTN7] Received MeshPacket from %08x\n", pkt.From)

			meshPayload, _ := json.Marshal(map[string]interface{}{
				"from":    fmt.Sprintf("%08x", pkt.From),
				"to":      fmt.Sprintf("%08x", pkt.To),
				"payload": string(pkt.Payload),
			})

			var dest string
			if bridgeEID == "dtn://test/bridge1" {
				dest = "dtn://node2/bridge"
			} else {
				dest = "dtn://test/bridge1"
			}

			if err := sendBundle(uuid, bridgeEID, dest, meshPayload); err != nil {
				fmt.Printf("  Forward failed: %v\n", err)
			}
		}
	}
}

// truncate returns s truncated to maxLen characters with "..." appended if cut.
func truncate(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}

func main() {
	if len(os.Args) >= 3 {
		meshPort = os.Args[1]
		bridgeEID = os.Args[2]
	}
	if len(os.Args) >= 4 {
		dtn7REST = os.Args[3]
	}

	fmt.Println("=== MD7 Bridge Gateway (Simulation) ===")
	fmt.Printf("Bridge EID: %s\n", bridgeEID)
	fmt.Printf("DTN7 REST:  %s\n\n", dtn7REST)

	// Wait until dtnd is accepting connections
	fmt.Print("Waiting for dtnd... ")
	httpClient := &http.Client{Timeout: 3 * time.Second}
	for {
		base := strings.Replace(dtn7REST, "/rest", "", 1)
		if resp, err := httpClient.Get(base); err == nil {
			resp.Body.Close()
			break
		}
		time.Sleep(1 * time.Second)
	}
	fmt.Println("ready")

	uuid, err := registerEndpoint()
	if err != nil {
		fmt.Println("Could not register with dtnd:", err)
		return
	}

	listener, err := net.Listen("tcp", meshPort)
	if err != nil {
		fmt.Println("Could not start TCP listener:", err)
		return
	}
	defer listener.Close()

	fmt.Printf("\n[%s] Listening for Meshtastic node on %s\n", bridgeEID, meshPort)
	fmt.Println("Bridge ready.")

	for {
		conn, err := listener.Accept()
		if err != nil {
			fmt.Println("Accept error:", err)
			continue
		}
		go handleMeshConnection(conn, uuid)
	}
}
