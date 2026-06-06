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

type FetchResponse struct {
	Error   string            `json:"error"`
	Bundles []json.RawMessage `json:"bundles"`
}

type BundlePayload struct {
	From    string `json:"from"`
	To      string `json:"to"`
	Payload string `json:"payload"`
}

// MeshPacket must match fake_meshtastic and packet.go
type MeshPacket struct {
	From     uint32
	To       uint32
	ID       uint32
	Payload  []byte
	HopLimit uint8
}

var dtn7REST = "http://localhost:8080/rest"

var meshPort = ":9000"
var bridgeEID = "dtn://test/bridge1"

// Reassembler handles incoming fragments — 10 min timeout for hardware
var reassembler = fragment.NewReassembler(10 * time.Minute)

func nodeIDToEID(nodeID uint32) string {
	return fmt.Sprintf("dtn://meshtastic/%08x", nodeID)
}

// --- DTN7 REST API structs ---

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

// --- DTN7 helper functions ---

// registerEndpoint registers our bridge EID with dtnd
// and returns a UUID we use for all future calls
func registerEndpoint() (string, error) {
	reqBody, _ := json.Marshal(RegisterRequest{
		EndpointId: bridgeEID,
	})

	resp, err := http.Post(
		dtn7REST+"/register",
		"application/json",
		bytes.NewReader(reqBody),
	)
	if err != nil {
		return "", fmt.Errorf("register failed: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	var regResp RegisterResponse
	json.Unmarshal(body, &regResp)

	if regResp.Error != "" {
		return "", fmt.Errorf("register error: %s", regResp.Error)
	}

	fmt.Println("Registered with dtnd, UUID:", regResp.UUID)
	return regResp.UUID, nil
}

// sendBundle sends a bundle to dtnd using the /build endpoint
func sendBundle(uuid, srcEID, dstEID string, payload []byte) error {
	args := map[string]interface{}{
		"source":                 srcEID,
		"destination":            dstEID,
		"payload_block":          string(payload),
		"creation_timestamp_now": true,
		"lifetime":               "24h",
	}

	reqBody, _ := json.Marshal(BuildRequest{
		UUID: uuid,
		Args: args,
	})

	resp, err := http.Post(
		dtn7REST+"/build",
		"application/json",
		bytes.NewReader(reqBody),
	)
	if err != nil {
		return fmt.Errorf("build failed: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	var buildResp BuildResponse
	json.Unmarshal(body, &buildResp)

	if buildResp.Error != "" {
		return fmt.Errorf("build error: %s", buildResp.Error)
	}

	fmt.Printf("  → Bundle sent: %s → %s via DTN7\n", srcEID, dstEID)
	return nil
}

// sendFragmented splits a large payload into fragments
// and sends each one as a separate Meshtastic packet
func sendFragmented(conn net.Conn, payload []byte) error {
	fragments := fragment.Fragmentize(payload)

	fmt.Printf("  [FRAGMENTER] Splitting %d bytes into %d fragment(s)\n",
		len(payload), len(fragments))

	for _, f := range fragments {
		// Encode fragment to JSON
		fragData, err := json.Marshal(f)
		if err != nil {
			return fmt.Errorf("fragment encode error: %w", err)
		}

		// Check fragment fits in LoRa packet
		if len(fragData) > 230 {
			fmt.Printf("  [WARNING] Fragment JSON is %d bytes — exceeds LoRa limit\n",
				len(fragData))
		}

		// Send with length prefix
		length := uint32(len(fragData))
		binary.Write(conn, binary.BigEndian, length)
		conn.Write(fragData)

		fmt.Printf("  [FRAGMENTER] Sent %s\n", f.String())

		// Small delay between fragments to avoid radio collisions
		// In simulation this is instant — on hardware LoRa needs time
		time.Sleep(100 * time.Millisecond)
	}
	return nil
}

// handleMeshConnection reads MeshPackets from TCP connection
// and forwards them to DTN7
func handleMeshConnection(conn net.Conn, uuid string) {
	defer conn.Close()
	fmt.Printf("[%s] Meshtastic node connected on %s\n", bridgeEID, meshPort)

	// Only Bridge 1 needs to fetch from dtnd and forward to Meshtastic
	// Bridge 2's job is to receive fragments and deliver to dtnd2
	if bridgeEID == "dtn://test/bridge1" {
		go startFetchLoop(uuid, &conn)
	}

	for {
		var length uint32
		err := binary.Read(conn, binary.BigEndian, &length)
		if err != nil {
			fmt.Printf("[%s] Meshtastic node disconnected\n", bridgeEID)
			return
		}

		data := make([]byte, length)
		_, err = io.ReadFull(conn, data)
		if err != nil {
			fmt.Printf("[%s] Read error: %v\n", bridgeEID, err)
			return
		}

		var packet MeshPacket
		err = json.Unmarshal(data, &packet)
		// Try to decode as a Fragment first
		var f fragment.Fragment
		fragErr := json.Unmarshal(data, &f)

		if fragErr == nil && f.BundleID != "" {
			// This is a fragment — add to reassembler
			fmt.Printf("\n[MESH→REASSEMBLER] %s received fragment\n", bridgeEID)
			fmt.Printf("  Fragment: %s\n", f.String())

			payload, complete := reassembler.AddFragment(&f)
			if complete {
				// All fragments arrived — send complete bundle to DTN7
				fmt.Printf("\n[REASSEMBLER→DTN7] Bundle complete, sending to DTN7\n")
				// Reassembled bundle arrived at its destination bridge
				// Deliver locally to this dtnd — use bridgeEID as both source and destination
				// This makes the bundle available for local DTN applications to receive
				// Deliver to the local DTN application endpoint on this node
				// This is the final destination — a DTN app can fetch from here
				localAppEID := strings.Replace(bridgeEID, "bridge", "app", 1)
				err := sendBundle(uuid, bridgeEID, localAppEID, payload)
				if err != nil {
					fmt.Printf("  [ERROR] Delivery to dtnd failed: %v\n", err)
				} else {
					fmt.Printf("\n╔══════════════════════════════════════════╗\n")
					fmt.Printf("║  BUNDLE DELIVERED TO DTN2 SUCCESSFULLY   ║\n")
					fmt.Printf("║  Endpoint: %-30s ║\n", localAppEID)
					fmt.Printf("║  Size: %-35d ║\n", len(payload))
					fmt.Printf("╚══════════════════════════════════════════╝\n\n")
				}
				if err != nil {
					fmt.Printf("  [ERROR] DTN7 send failed: %v\n", err)
				} else {
					fmt.Printf("  → Full bundle sent to DTN7 ✅\n")
				}
			}
		} else {
			// This is a regular MeshPacket (not fragmented)
			var packet MeshPacket
			json.Unmarshal(data, &packet)

			fmt.Printf("\n[MESH→DTN7] %s received MeshPacket on port %s\n",
				bridgeEID, meshPort)
			fmt.Printf("  From:    %08x\n", packet.From)
			fmt.Printf("  To:      %08x\n", packet.To)
			fmt.Printf("  Payload: %s\n", string(packet.Payload))

			meshPayload, _ := json.Marshal(map[string]interface{}{
				"from":    fmt.Sprintf("%08x", packet.From),
				"to":      fmt.Sprintf("%08x", packet.To),
				"payload": string(packet.Payload),
			})

			// Bridge 1 sends to Bridge 2's registered EID on dtnd2
			// Bridge 2 sends to Bridge 1's registered EID on dtnd1
			var destBridgeEID string
			if bridgeEID == "dtn://test/bridge1" {
				destBridgeEID = "dtn://node2/bridge" // → Bridge 2 on dtnd2
			} else {
				destBridgeEID = "dtn://test/bridge1" // → Bridge 1 on dtnd1
			}

			err := sendBundle(uuid, bridgeEID, destBridgeEID, meshPayload)
			if err != nil {
				fmt.Printf("  [ERROR] DTN7 send failed: %v\n", err)
			} else {
				fmt.Printf("  → Bundle sent to DTN7 ✅\n")
			}
		}
	}
}

// fetchBundles polls dtnd for incoming bundles and returns them
func fetchBundles(uuid string) ([]BundlePayload, error) {
	reqBody, _ := json.Marshal(FetchRequest{UUID: uuid})

	resp, err := http.Post(
		dtn7REST+"/fetch",
		"application/json",
		bytes.NewReader(reqBody),
	)
	if err != nil {
		return nil, fmt.Errorf("fetch failed: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)

	// Parse the response structure matching DTN7's actual format
	var fetchResp struct {
		Error   string `json:"error"`
		Bundles []struct {
			PrimaryBlock struct {
				Source      string `json:"source"`
				Destination string `json:"destination"`
			} `json:"primaryBlock"`
			PayloadBlock struct {
				Data string `json:"data"` // base64 encoded
			} `json:"payloadBlock"`
		} `json:"bundles"`
	}

	if err := json.Unmarshal(body, &fetchResp); err != nil {
		return nil, fmt.Errorf("parse error: %w", err)
	}

	if fetchResp.Error != "" {
		return nil, fmt.Errorf("fetch error: %s", fetchResp.Error)
	}

	var payloads []BundlePayload
	for _, bundle := range fetchResp.Bundles {
		// Decode base64 payload
		decoded, err := base64.StdEncoding.DecodeString(bundle.PayloadBlock.Data)
		if err != nil {
			fmt.Println("  Base64 decode error:", err)
			continue
		}

		// Parse the inner JSON (from, to, payload)
		var bp BundlePayload
		if err := json.Unmarshal(decoded, &bp); err != nil {
			// Payload is plain text not JSON — wrap it
			bp = BundlePayload{
				From:    "unknown",
				To:      "unknown",
				Payload: string(decoded),
			}
		}
		payloads = append(payloads, bp)
	}
	return payloads, nil
}

// startFetchLoop polls DTN7 every 5 seconds for incoming bundles
func startFetchLoop(uuid string, meshConn *net.Conn) {
	fmt.Printf("[%s] DTN7 fetch loop started — polling %s every 5 seconds\n", bridgeEID, dtn7REST)
	for {
		time.Sleep(5 * time.Second)

		bundles, err := fetchBundles(uuid)
		if err != nil {
			fmt.Printf("[%s] Fetch error: %v\n", bridgeEID, err)
			continue
		}

		if len(bundles) == 0 {
			continue
		}

		fmt.Printf("\n[DTN7→MESH] %s fetched %d bundle(s) from DTN7\n", bridgeEID, len(bundles))

		for _, bp := range bundles {
			fmt.Printf("  Payload: %.50s%s\n", bp.Payload, func() string {
				if len(bp.Payload) > 50 {
					return "..."
				}
				return ""
			}())
			fmt.Printf("  Payload size: %d bytes\n", len(bp.Payload))

			if meshConn != nil && *meshConn != nil {
				payloadBytes := []byte(bp.Payload)
				fragments := fragment.Fragmentize(payloadBytes)

				fmt.Printf("  → Splitting into %d fragment(s) for Meshtastic\n", len(fragments))

				err := sendFragmented(*meshConn, payloadBytes)
				if err != nil {
					fmt.Printf("  [ERROR] Fragment send failed: %v\n", err)
				} else {
					fmt.Printf("  → Sent %d fragment(s) to Meshtastic node ✅\n", len(fragments))
				}
			} else {
				fmt.Printf("  [WAITING] No Meshtastic node connected yet — bundle queued\n")
			}
		}
	}
}

func main() {
	// Allow overriding port and EID via command line arguments
	// Usage: go run cmd/gateway/main.go :9001 dtn://node2/bridge http://localhost:8081/rest
	if len(os.Args) >= 3 {
		meshPort = os.Args[1]
		bridgeEID = os.Args[2]
	}
	fmt.Println("=== MD7 Bridge Gateway ===")
	fmt.Println()

	// Wait for dtnd to be ready
	fmt.Print("Waiting for dtnd... ")
	httpClient := &http.Client{Timeout: 3 * time.Second}
	for {
		dtndBase := strings.Replace(dtn7REST, "/rest", "", 1)
		resp, err := httpClient.Get(dtndBase)
		if err == nil {
			resp.Body.Close()
			break
		}
		time.Sleep(1 * time.Second)
	}
	fmt.Println("dtnd is ready!")

	// Register our endpoint with dtnd
	uuid, err := registerEndpoint()
	if err != nil {
		fmt.Println("ERROR: Could not register with dtnd:", err)
		return
	}
	fmt.Println()

	// Listen for Meshtastic node
	if bridgeEID == "dtn://test/bridge1" {
		fmt.Printf("[%s] Listening for MeshtasticNode1 on port %s\n", bridgeEID, meshPort)
		fmt.Printf("[%s] Fetch loop polling dtnd1 at %s\n", bridgeEID, dtn7REST)
	} else {
		fmt.Printf("[%s] Listening for MeshtasticNode2 on port %s\n", bridgeEID, meshPort)
		fmt.Printf("[%s] Fetch loop polling dtnd2 at %s\n", bridgeEID, dtn7REST)
	}
	listener, err := net.Listen("tcp", meshPort)
	if err != nil {
		fmt.Println("ERROR: Could not start listener:", err)
		return
	}
	defer listener.Close()
	fmt.Println("Bridge is ready! Both directions active.")
	fmt.Println()

	for {
		conn, err := listener.Accept()
		if err != nil {
			fmt.Println("Accept error:", err)
			continue
		}
		go handleMeshConnection(conn, uuid)
	}
}
