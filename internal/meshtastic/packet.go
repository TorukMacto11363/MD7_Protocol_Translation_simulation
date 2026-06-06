package meshtastic

import (
	"encoding/json"
	"fmt"
)

// MeshPacket represents a Meshtastic network packet.
// In real hardware this comes as a protobuf message.
// For simulation we use a simple struct.
type MeshPacket struct {
	From     uint32 // sender node ID e.g. 0xA3F82B1C
	To       uint32 // destination node ID. 0xFFFFFFFF = broadcast
	ID       uint32 // unique packet ID for deduplication
	Payload  []byte // the actual data bytes
	HopLimit uint8  // decremented at each relay, default 3
}

// BPv7Bundle represents a simplified DTN Bundle Protocol v7 bundle.
// In production this would be full CBOR encoded BPv7.
// For simulation we use JSON encoding.
type BPv7Bundle struct {
	SourceEID      string // e.g. "dtn://meshtastic/a3f82b1c"
	DestinationEID string // e.g. "dtn://meshtastic/b9d12e44"
	BundleID       string // unique ID
	Lifetime       int64  // how long bundle is valid in seconds
	Payload        []byte // the actual data
}

// NodeIDToEID converts a Meshtastic uint32 node ID
// to a DTN7 Endpoint ID string.
// Example: 0xA3F82B1C → "dtn://meshtastic/a3f82b1c"
func NodeIDToEID(nodeID uint32) string {
	return fmt.Sprintf("dtn://meshtastic/%08x", nodeID)
}

// EIDToNodeID converts a DTN7 EID string back
// to a Meshtastic uint32 node ID.
// Example: "dtn://meshtastic/a3f82b1c" → 0xA3F82B1C
func EIDToNodeID(eid string) (uint32, error) {
	var nodeID uint32
	_, err := fmt.Sscanf(eid, "dtn://meshtastic/%x", &nodeID)
	if err != nil {
		return 0, fmt.Errorf("invalid EID format: %s", eid)
	}
	return nodeID, nil
}

// ToBundle converts a MeshPacket into a BPv7Bundle.
// This is the core of Goal 1 — translation direction A.
func (p *MeshPacket) ToBundle() *BPv7Bundle {
	return &BPv7Bundle{
		SourceEID:      NodeIDToEID(p.From),
		DestinationEID: NodeIDToEID(p.To),
		BundleID:       fmt.Sprintf("%s-%d", NodeIDToEID(p.From), p.ID),
		Lifetime:       86400, // 24 hours in seconds
		Payload:        p.Payload,
	}
}

// ToMeshPacket converts a BPv7Bundle back into a MeshPacket.
// This is the core of Goal 1 — translation direction B.
func (b *BPv7Bundle) ToMeshPacket() (*MeshPacket, error) {
	fromID, err := EIDToNodeID(b.SourceEID)
	if err != nil {
		return nil, fmt.Errorf("bad source EID: %w", err)
	}

	toID, err := EIDToNodeID(b.DestinationEID)
	if err != nil {
		return nil, fmt.Errorf("bad destination EID: %w", err)
	}

	return &MeshPacket{
		From:     fromID,
		To:       toID,
		ID:       0, // assigned by mesh network
		Payload:  b.Payload,
		HopLimit: 3, // default hop limit
	}, nil
}

// Encode serialises a MeshPacket to JSON bytes for TCP transport.
func (p *MeshPacket) Encode() ([]byte, error) {
	return json.Marshal(p)
}

// DecodeMeshPacket deserialises JSON bytes into a MeshPacket.
func DecodeMeshPacket(data []byte) (*MeshPacket, error) {
	var p MeshPacket
	err := json.Unmarshal(data, &p)
	return &p, err
}

// EncodeBundle serialises a BPv7Bundle to JSON bytes.
func (b *BPv7Bundle) Encode() ([]byte, error) {
	return json.Marshal(b)
}

// DecodeBundle deserialises JSON bytes into a BPv7Bundle.
func DecodeBundle(data []byte) (*BPv7Bundle, error) {
	var b BPv7Bundle
	err := json.Unmarshal(data, &b)
	return &b, err
}
