package meshtastic

import (
	"fmt"
	"testing"
)

func TestNodeIDToEID(t *testing.T) {
	nodeID := uint32(0xA3F82B1C)
	eid := NodeIDToEID(nodeID)
	expected := "dtn://meshtastic/a3f82b1c"
	if eid != expected {
		t.Errorf("got %s, want %s", eid, expected)
	}
	fmt.Println("NodeID → EID:", eid)
}

func TestMeshPacketToBundle(t *testing.T) {
	packet := &MeshPacket{
		From:     0xA3F82B1C,
		To:       0xB9D12E44,
		ID:       12345,
		Payload:  []byte("hello from meshtastic"),
		HopLimit: 3,
	}

	bundle := packet.ToBundle()
	fmt.Println("Source EID:     ", bundle.SourceEID)
	fmt.Println("Destination EID:", bundle.DestinationEID)
	fmt.Println("Payload:        ", string(bundle.Payload))
}

func TestBundleToMeshPacket(t *testing.T) {
	bundle := &BPv7Bundle{
		SourceEID:      "dtn://meshtastic/a3f82b1c",
		DestinationEID: "dtn://meshtastic/b9d12e44",
		BundleID:       "test-bundle-1",
		Lifetime:       86400,
		Payload:        []byte("hello from DTN7"),
	}

	packet, err := bundle.ToMeshPacket()
	if err != nil {
		t.Fatal("conversion failed:", err)
	}
	fmt.Printf("From: %08x\n", packet.From)
	fmt.Printf("To:   %08x\n", packet.To)
	fmt.Println("Payload:", string(packet.Payload))
}
