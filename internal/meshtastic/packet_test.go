package meshtastic

import (
	"fmt"
	"testing"
)

// TestNodeIDToEID verifies the core address translation in Goal 1.
// Meshtastic nodes are identified by a uint32 hardware ID.
// DTN7 uses URI-style Endpoint IDs (EIDs).
// This test checks that the mapping is correct and deterministic.
func TestNodeIDToEID(t *testing.T) {
	nodeID := uint32(0xA3F82B1C)
	expected := "dtn://meshtastic/a3f82b1c"

	result := NodeIDToEID(nodeID)

	if result != expected {
		t.Errorf("NodeIDToEID(0xA3F82B1C) = %q, want %q", result, expected)
	}
	fmt.Printf("NodeIDToEID: 0xA3F82B1C -> %s\n", result)
}

// TestEIDToNodeID verifies the reverse address translation.
func TestEIDToNodeID(t *testing.T) {
	eid := "dtn://meshtastic/a3f82b1c"
	expected := uint32(0xA3F82B1C)

	result, err := EIDToNodeID(eid)
	if err != nil {
		t.Fatalf("EIDToNodeID(%q) returned error: %v", eid, err)
	}
	if result != expected {
		t.Errorf("EIDToNodeID(%q) = 0x%X, want 0x%X", eid, result, expected)
	}
	fmt.Printf("EIDToNodeID: %s -> 0x%X\n", eid, result)
}

// TestRoundTrip verifies that NodeIDToEID and EIDToNodeID are true inverses.
func TestRoundTrip(t *testing.T) {
	original := uint32(0xFA4371A4)

	eid := NodeIDToEID(original)
	recovered, err := EIDToNodeID(eid)
	if err != nil {
		t.Fatalf("round-trip failed at EIDToNodeID: %v", err)
	}
	if recovered != original {
		t.Errorf("round-trip: got 0x%X, want 0x%X", recovered, original)
	}
	fmt.Printf("Round-trip: 0x%X -> %s -> 0x%X\n", original, eid, recovered)
}

// TestMeshPacketToBundle verifies translation from Meshtastic to DTN7 format.
// A MeshPacket with uint32 From/To addresses becomes a BPv7Bundle with EID strings.
func TestMeshPacketToBundle(t *testing.T) {
	pkt := &MeshPacket{
		From:     0xA3F82B1C,
		To:       0xB9D12E44,
		ID:       12345,
		Payload:  []byte("hello from meshtastic"),
		HopLimit: 3,
	}

	bundle := pkt.ToBundle()

	if bundle.SourceEID != NodeIDToEID(pkt.From) {
		t.Errorf("source EID mismatch: got %q", bundle.SourceEID)
	}
	if bundle.DestinationEID != NodeIDToEID(pkt.To) {
		t.Errorf("destination EID mismatch: got %q", bundle.DestinationEID)
	}
	if string(bundle.Payload) != string(pkt.Payload) {
		t.Error("payload was modified during translation")
	}

	fmt.Printf("MeshPacket -> Bundle:\n  source: %s\n  dest:   %s\n",
		bundle.SourceEID, bundle.DestinationEID)
}

// TestBundleToMeshPacket verifies translation from DTN7 to Meshtastic format.
// A BPv7Bundle with EID strings becomes a MeshPacket with uint32 From/To addresses.
func TestBundleToMeshPacket(t *testing.T) {
	bundle := &BPv7Bundle{
		SourceEID:      "dtn://meshtastic/a3f82b1c",
		DestinationEID: "dtn://meshtastic/b9d12e44",
		BundleID:       "test-bundle-1",
		Lifetime:       86400,
		Payload:        []byte("hello from DTN7"),
	}

	pkt, err := bundle.ToMeshPacket()
	if err != nil {
		t.Fatal("ToMeshPacket failed:", err)
	}
	if pkt.From != 0xA3F82B1C {
		t.Errorf("From address: got 0x%X, want 0xA3F82B1C", pkt.From)
	}
	if pkt.To != 0xB9D12E44 {
		t.Errorf("To address: got 0x%X, want 0xB9D12E44", pkt.To)
	}

	fmt.Printf("Bundle -> MeshPacket:\n  from: 0x%X\n  to:   0x%X\n", pkt.From, pkt.To)
}
