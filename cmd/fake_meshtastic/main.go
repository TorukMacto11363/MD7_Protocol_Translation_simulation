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

// Fragment matches the fragment.Fragment struct exactly
// We redefine here to avoid import cycles
type Fragment struct {
	BundleID    string
	Index       int
	Total       int
	PayloadSize int
	Data        []byte
}

// MeshPacket represents a Meshtastic packet
type MeshPacket struct {
	From     uint32
	To       uint32
	ID       uint32
	Payload  []byte
	HopLimit uint8
}

// readMessage reads one length-prefixed message from connection
func readMessage(conn net.Conn) ([]byte, error) {
	var length uint32
	err := binary.Read(conn, binary.BigEndian, &length)
	if err != nil {
		return nil, err
	}
	data := make([]byte, length)
	_, err = io.ReadFull(conn, data)
	return data, err
}

// writeMessage sends one length-prefixed message over connection
func writeMessage(conn net.Conn, data []byte) error {
	length := uint32(len(data))
	err := binary.Write(conn, binary.BigEndian, length)
	if err != nil {
		return err
	}
	_, err = conn.Write(data)
	return err
}

// isFragment checks if incoming bytes are a Fragment or a MeshPacket
func isFragment(data []byte) bool {
	var f Fragment
	err := json.Unmarshal(data, &f)
	return err == nil && f.BundleID != ""
}

func main() {
	// Determine role from arguments
	// MeshtasticNode1: go run ... localhost:9000 relay localhost:9002
	// MeshtasticNode2: go run ... localhost:9001 receive :9002
	if len(os.Args) < 2 {
		fmt.Println("Usage: fake_meshtastic <bridge-addr> [relay <relay-addr> | receive <listen-addr>]")
		return
	}

	bridgeAddr := os.Args[1]
	mode := ""
	relayAddr := ""

	if len(os.Args) >= 4 {
		mode = os.Args[2]      // "relay" or "receive"
		relayAddr = os.Args[3] // relay target or listen address
	}

	// Determine node identity from bridge address
	nodeName := "MeshtasticNode1 (0xA3F82B1C)"
	myNodeID := uint32(0xA3F82B1C)
	otherNodeID := uint32(0xB9D12E44)

	if bridgeAddr == "localhost:9001" {
		nodeName = "MeshtasticNode2 (0xB9D12E44)"
		myNodeID = uint32(0xB9D12E44)
		otherNodeID = uint32(0xA3F82B1C)
	}

	fmt.Printf("=== %s ===\n", nodeName)
	fmt.Printf("Mode: %s\n", func() string {
		if mode == "" {
			return "standalone"
		}
		return mode
	}())

	// Connect to bridge
	fmt.Printf("Connecting to bridge at %s...\n", bridgeAddr)
	var bridgeConn net.Conn
	var err error
	for {
		bridgeConn, err = net.Dial("tcp", bridgeAddr)
		if err == nil {
			break
		}
		fmt.Printf("[%s] Bridge not ready, retrying...\n", nodeName)
		time.Sleep(2 * time.Second)
	}
	defer bridgeConn.Close()
	fmt.Printf("[%s] Connected to bridge at %s ✅\n", nodeName, bridgeAddr)

	// ── MeshtasticNode1 in RELAY mode ──────────────────────────────
	// Receives fragments from Bridge1 and relays to MeshtasticNode2
	if mode == "relay" {
		fmt.Printf("[%s] Relay mode — forwarding to MeshtasticNode2 at %s\n",
			nodeName, relayAddr)

		// Connect to MeshtasticNode2's receive port
		var relayConn net.Conn
		for {
			relayConn, err = net.Dial("tcp", relayAddr)
			if err == nil {
				break
			}
			fmt.Printf("[%s] MeshtasticNode2 not ready, retrying...\n", nodeName)
			time.Sleep(2 * time.Second)
		}
		defer relayConn.Close()
		fmt.Printf("[%s] Connected to MeshtasticNode2 relay at %s ✅\n",
			nodeName, relayAddr)

		// Main loop — receive from bridge, relay to MeshtasticNode2
		fmt.Printf("[%s] Listening for fragments from Bridge1...\n", nodeName)
		for {
			data, err := readMessage(bridgeConn)
			if err != nil {
				fmt.Printf("[%s] Bridge disconnected: %v\n", nodeName, err)
				break
			}

			if isFragment(data) {
				var f Fragment
				json.Unmarshal(data, &f)
				fmt.Printf("[%s] 📦 Received fragment %d/%d (bundle %s)\n",
					nodeName, f.Index+1, f.Total, f.BundleID[:8])
				fmt.Printf("[%s] 📡 Relaying over LoRa to MeshtasticNode2...\n", nodeName)

				err = writeMessage(relayConn, data)
				if err != nil {
					fmt.Printf("[%s] Relay failed: %v\n", nodeName, err)
				} else {
					fmt.Printf("[%s] ✅ Fragment relayed to MeshtasticNode2\n", nodeName)
				}
			} else {
				var packet MeshPacket
				json.Unmarshal(data, &packet)
				fmt.Printf("[%s] 📨 Received MeshPacket from bridge: %s\n",
					nodeName, string(packet.Payload))
			}
		}
		return
	}

	// ── MeshtasticNode2 in RECEIVE mode ───────────────────────────
	// Listens for relayed fragments from MeshtasticNode1
	// Forwards them to Bridge2
	if mode == "receive" {
		fmt.Printf("[%s] Receive mode — listening for relay on %s\n",
			nodeName, relayAddr)

		// Listen for incoming relay connection from MeshtasticNode1
		listener, err := net.Listen("tcp", relayAddr)
		if err != nil {
			fmt.Printf("[%s] ERROR: Cannot listen on %s: %v\n", nodeName, relayAddr, err)
			return
		}
		defer listener.Close()
		fmt.Printf("[%s] Waiting for MeshtasticNode1 relay connection on %s...\n",
			nodeName, relayAddr)

		relayConn, err := listener.Accept()
		if err != nil {
			fmt.Printf("[%s] Accept error: %v\n", nodeName, err)
			return
		}
		defer relayConn.Close()
		fmt.Printf("[%s] MeshtasticNode1 connected via relay ✅\n", nodeName)

		// Main loop — receive from MeshtasticNode1, forward to Bridge2
		fmt.Printf("[%s] Forwarding relayed fragments to Bridge2...\n", nodeName)
		for {
			data, err := readMessage(relayConn)
			if err != nil {
				fmt.Printf("[%s] Relay connection lost: %v\n", nodeName, err)
				break
			}

			if isFragment(data) {
				var f Fragment
				json.Unmarshal(data, &f)
				fmt.Printf("[%s] 📦 Received relayed fragment %d/%d (bundle %s)\n",
					nodeName, f.Index+1, f.Total, f.BundleID[:8])
				fmt.Printf("[%s] 📤 Forwarding to Bridge2...\n", nodeName)

				err = writeMessage(bridgeConn, data)
				if err != nil {
					fmt.Printf("[%s] Forward to bridge failed: %v\n", nodeName, err)
				} else {
					fmt.Printf("[%s] ✅ Fragment forwarded to Bridge2\n", nodeName)
				}
			} else {
				// Regular received packet — just print
				var packet MeshPacket
				json.Unmarshal(data, &packet)
				fmt.Printf("\n[%s] ← RECEIVED MeshPacket\n", nodeName)
				fmt.Printf("  From:    %08x\n", packet.From)
				fmt.Printf("  Payload: %s\n", string(packet.Payload))
			}
		}
		return
	}

	// ── Standalone mode (original behaviour) ──────────────────────
	fmt.Printf("[%s] Standalone mode — sending packets every 5 seconds\n", nodeName)

	go func() {
		for {
			var length uint32
			binary.Read(bridgeConn, binary.BigEndian, &length)
			data := make([]byte, length)
			io.ReadFull(bridgeConn, data)
			var packet MeshPacket
			json.Unmarshal(data, &packet)
			fmt.Printf("\n[%s] ← RECEIVED from bridge: %s\n", nodeName,
				string(packet.Payload))
		}
	}()

	count := 0
	for {
		count++
		packet := MeshPacket{
			From:     myNodeID,
			To:       otherNodeID,
			ID:       rand.Uint32(),
			Payload:  []byte(fmt.Sprintf("Hello from %s Packet #%d", nodeName, count)),
			HopLimit: 3,
		}
		data, _ := json.Marshal(packet)
		writeMessage(bridgeConn, data)
		fmt.Printf("[%s] → Sent packet #%d to bridge\n", nodeName, count)
		time.Sleep(5 * time.Second)
	}
}
