package main

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net"
	"os"
	"time"
)

// Fragment mirrors the fragment.Fragment struct used by the bridge.
// It is redefined here to avoid import cycles between packages.
// In simulation, fragments are JSON-encoded — this matches the bridge's
// sendFragmented() function which uses json.Marshal(f) before sending.
type Fragment struct {
	BundleID    string
	Index       int
	Total       int
	PayloadSize int
	Data        []byte
}

// MeshPacket represents a Meshtastic network packet.
// In simulation these are JSON-encoded and exchanged over TCP.
// In real hardware, they are protobuf-encoded and sent over LoRa radio.
type MeshPacket struct {
	From     uint32
	To       uint32
	ID       uint32
	Payload  []byte
	HopLimit uint8
}

// readMessage reads one length-prefixed message from a TCP connection.
// The 4-byte big-endian uint32 length prefix tells us how many bytes to read.
func readMessage(conn net.Conn) ([]byte, error) {
	var length uint32
	if err := binary.Read(conn, binary.BigEndian, &length); err != nil {
		return nil, err
	}
	data := make([]byte, length)
	_, err := io.ReadFull(conn, data)
	return data, err
}

// writeMessage sends data over a TCP connection with a 4-byte length prefix.
func writeMessage(conn net.Conn, data []byte) error {
	if err := binary.Write(conn, binary.BigEndian, uint32(len(data))); err != nil {
		return err
	}
	_, err := conn.Write(data)
	return err
}

// isFragment tries to decode data as a JSON Fragment. Returns true if
// decoding succeeds and the BundleID is non-empty — indicating this is
// a fragmented DTN bundle rather than a plain MeshPacket.
func isFragment(data []byte) bool {
	var f Fragment
	return json.Unmarshal(data, &f) == nil && f.BundleID != ""
}

// dialWithRetry keeps trying to connect until it succeeds.
// The bridge or peer node may not be ready yet when this process starts.
func dialWithRetry(addr, label string) net.Conn {
	for {
		conn, err := net.Dial("tcp", addr)
		if err == nil {
			fmt.Printf("Connected to %s at %s\n", label, addr)
			return conn
		}
		fmt.Printf("Waiting for %s at %s...\n", label, addr)
		time.Sleep(2 * time.Second)
	}
}

func main() {
	// Usage:
	//   Relay mode (simulates Heltec Node 1 — receives from Bridge1 and relays to Node2):
	//     go run main.go localhost:9000 relay localhost:9002
	//
	//   Receive mode (simulates Heltec Node 2 — receives relay and forwards to Bridge2):
	//     go run main.go localhost:9001 receive :9002
	//
	//   Standalone mode (sends test packets, not used in the main proof):
	//     go run main.go localhost:9000
	if len(os.Args) < 2 {
		fmt.Println("Usage: fake_meshtastic <bridge-addr> [relay <relay-addr> | receive <listen-addr>]")
		os.Exit(1)
	}

	bridgeAddr := os.Args[1]
	mode, relayAddr := "", ""
	if len(os.Args) >= 4 {
		mode = os.Args[2]
		relayAddr = os.Args[3]
	}

	// Node identity is determined by which bridge port we connect to
	nodeName := "MeshtasticNode1 (0xA3F82B1C)"
	myNodeID := uint32(0xA3F82B1C)
	otherNodeID := uint32(0xB9D12E44)
	if bridgeAddr == "localhost:9001" {
		nodeName = "MeshtasticNode2 (0xB9D12E44)"
		myNodeID = uint32(0xB9D12E44)
		otherNodeID = uint32(0xA3F82B1C)
	}

	fmt.Printf("=== %s ===\n", nodeName)
	bridgeConn := dialWithRetry(bridgeAddr, "bridge")
	defer bridgeConn.Close()

	// ── RELAY MODE ────────────────────────────────────────────────────────────
	// Simulates MeshtasticNode1 sitting next to Bridge1.
	// Receives fragments from Bridge1 over TCP and forwards them to Node2 over
	// another TCP connection — modelling what the LoRa radio would do in hardware.
	if mode == "relay" {
		fmt.Printf("[%s] Relay mode — forwarding to MeshtasticNode2 at %s\n", nodeName, relayAddr)
		relayConn := dialWithRetry(relayAddr, "MeshtasticNode2")
		defer relayConn.Close()

		fmt.Printf("[%s] Listening for fragments from Bridge1...\n", nodeName)
		for {
			data, err := readMessage(bridgeConn)
			if err != nil {
				fmt.Printf("[%s] Bridge disconnected: %v\n", nodeName, err)
				return
			}

			if isFragment(data) {
				var f Fragment
				json.Unmarshal(data, &f)
				fmt.Printf("[%s] Received fragment %d/%d (bundle %s) — relaying\n",
					nodeName, f.Index+1, f.Total, f.BundleID[:8])

				if err := writeMessage(relayConn, data); err != nil {
					fmt.Printf("[%s] Relay failed: %v\n", nodeName, err)
				}
			} else {
				var pkt MeshPacket
				json.Unmarshal(data, &pkt)
				fmt.Printf("[%s] Received MeshPacket: %s\n", nodeName, string(pkt.Payload))
			}
		}
	}

	// ── RECEIVE MODE ──────────────────────────────────────────────────────────
	// Simulates MeshtasticNode2 sitting next to Bridge2.
	// Listens for the relay connection from Node1, then forwards each fragment
	// to Bridge2 — completing the simulated LoRa hop.
	if mode == "receive" {
		fmt.Printf("[%s] Receive mode — listening on %s\n", nodeName, relayAddr)

		listener, err := net.Listen("tcp", relayAddr)
		if err != nil {
			fmt.Printf("[%s] Cannot listen on %s: %v\n", nodeName, relayAddr, err)
			return
		}
		defer listener.Close()

		fmt.Printf("[%s] Waiting for MeshtasticNode1 relay...\n", nodeName)
		relayConn, err := listener.Accept()
		if err != nil {
			fmt.Printf("[%s] Accept error: %v\n", nodeName, err)
			return
		}
		defer relayConn.Close()
		fmt.Printf("[%s] MeshtasticNode1 relay connected\n", nodeName)

		for {
			data, err := readMessage(relayConn)
			if err != nil {
				fmt.Printf("[%s] Relay connection lost: %v\n", nodeName, err)
				return
			}

			if isFragment(data) {
				var f Fragment
				json.Unmarshal(data, &f)
				fmt.Printf("[%s] Received relayed fragment %d/%d (bundle %s) — forwarding to Bridge2\n",
					nodeName, f.Index+1, f.Total, f.BundleID[:8])

				if err := writeMessage(bridgeConn, data); err != nil {
					fmt.Printf("[%s] Forward to Bridge2 failed: %v\n", nodeName, err)
				}
			} else {
				var pkt MeshPacket
				json.Unmarshal(data, &pkt)
				fmt.Printf("\n[%s] Received MeshPacket from %08x: %s\n",
					nodeName, pkt.From, string(pkt.Payload))
			}
		}
	}

	// ── STANDALONE MODE ───────────────────────────────────────────────────────
	// Sends test MeshPackets to the bridge every 5 seconds.
	// Not used in the main end-to-end proof but useful for testing
	// the bridge's receive path in isolation.
	fmt.Printf("[%s] Standalone mode — sending test packets every 5 seconds\n", nodeName)

	go func() {
		for {
			data, err := readMessage(bridgeConn)
			if err != nil {
				return
			}
			var pkt MeshPacket
			json.Unmarshal(data, &pkt)
			fmt.Printf("[%s] Received from bridge: %s\n", nodeName, string(pkt.Payload))
		}
	}()

	for count := 1; ; count++ {
		pkt := MeshPacket{
			From:     myNodeID,
			To:       otherNodeID,
			ID:       rand.Uint32(),
			Payload:  []byte(fmt.Sprintf("Hello from %s — packet %d", nodeName, count)),
			HopLimit: 3,
		}
		data, _ := json.Marshal(pkt)
		writeMessage(bridgeConn, data)
		fmt.Printf("[%s] Sent packet %d\n", nodeName, count)
		time.Sleep(5 * time.Second)
	}
}
