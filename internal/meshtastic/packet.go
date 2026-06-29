// Package meshtastic provides types and functions for translating between
// Meshtastic network addresses/packets and DTN7 Bundle Protocol addresses/bundles.
//
// This is the address translation layer of the MD7 bridge — one of the three
// core components of Goal 1 (DTN-to-Meshtastic Protocol Translation).
package meshtastic

import (
	"encoding/json"
	"fmt"
)

// MeshPacket represents a packet on the Meshtastic LoRa mesh network.
//
// In real hardware, packets arrive as protobuf-encoded binary messages
// over USB serial from the Heltec LoRa device. In this simulation they
// are JSON-encoded and exchanged over TCP connections with the fake
// Meshtastic nodes.
type MeshPacket struct {
	From     uint32 // sender node ID — a 32-bit integer from the device's hardware MAC
	To       uint32 // destination node ID — 0xFFFFFFFF means broadcast to all nodes
	ID       uint32 // packet ID used by the mesh for deduplication and acknowledgement
	Payload  []byte // the raw data bytes this packet carries
	HopLimit uint8  // decremented at each relay node; packet dropped when it reaches 0
}

// BPv7Bundle is a simplified model of a DTN Bundle Protocol v7 bundle.
//
// A real BPv7 bundle is CBOR-encoded with a structured primary block
// (containing source/destination EIDs, timestamps, lifetime) and a
// payload block. In this project, dtnd handles the real BPv7 encoding.
// This struct models only the fields the bridge needs for address translation.
type BPv7Bundle struct {
	SourceEID      string // sender's DTN address, e.g. "dtn://meshtastic/a3f82b1c"
	DestinationEID string // receiver's DTN address, e.g. "dtn://meshtastic/b9d12e44"
	BundleID       string // globally unique identifier for this bundle
	Lifetime       int64  // seconds before this bundle should be discarded if undelivered
	Payload        []byte // the data this bundle is carrying
}

// NodeIDToEID converts a Meshtastic uint32 node ID to a DTN7 Endpoint ID string.
//
// This is one half of the address translation that Goal 1 proves. Meshtastic
// nodes have hardware-derived 32-bit integer IDs. DTN7 uses URI-style EIDs.
// The mapping zero-pads the hex node ID and places it in the dtn://meshtastic/ namespace.
//
// Example: 0xA3F82B1C -> "dtn://meshtastic/a3f82b1c"
func NodeIDToEID(nodeID uint32) string {
	return fmt.Sprintf("dtn://meshtastic/%08x", nodeID)
}

// EIDToNodeID converts a DTN7 EID string back to a Meshtastic uint32 node ID.
// This is the reverse of NodeIDToEID — the two functions are inverses of each other.
//
// Example: "dtn://meshtastic/a3f82b1c" -> 0xA3F82B1C
func EIDToNodeID(eid string) (uint32, error) {
	var nodeID uint32
	if _, err := fmt.Sscanf(eid, "dtn://meshtastic/%x", &nodeID); err != nil {
		return 0, fmt.Errorf("invalid EID format %q: %w", eid, err)
	}
	return nodeID, nil
}

// ToBundle converts a MeshPacket into a BPv7Bundle.
// This is translation direction A: Meshtastic -> DTN7.
// Used when a packet arrives from the LoRa mesh and needs to enter the DTN network.
func (p *MeshPacket) ToBundle() *BPv7Bundle {
	return &BPv7Bundle{
		SourceEID:      NodeIDToEID(p.From),
		DestinationEID: NodeIDToEID(p.To),
		BundleID:       fmt.Sprintf("%s-%d", NodeIDToEID(p.From), p.ID),
		Lifetime:       86400, // 24 hours
		Payload:        p.Payload,
	}
}

// ToMeshPacket converts a BPv7Bundle into a MeshPacket.
// This is translation direction B: DTN7 -> Meshtastic.
// Used when a bundle needs to leave the DTN network and travel over LoRa radio.
func (b *BPv7Bundle) ToMeshPacket() (*MeshPacket, error) {
	from, err := EIDToNodeID(b.SourceEID)
	if err != nil {
		return nil, fmt.Errorf("invalid source EID: %w", err)
	}
	to, err := EIDToNodeID(b.DestinationEID)
	if err != nil {
		return nil, fmt.Errorf("invalid destination EID: %w", err)
	}
	return &MeshPacket{
		From:     from,
		To:       to,
		ID:       0, // assigned by the mesh network on transmission
		Payload:  b.Payload,
		HopLimit: 3, // default — allows up to 3 relay hops across the mesh
	}, nil
}

// Encode serialises a MeshPacket to JSON bytes.
// Used in simulation mode to exchange packets over TCP connections.
// In hardware, packets are protobuf-encoded by the Meshtastic firmware.
func (p *MeshPacket) Encode() ([]byte, error) {
	return json.Marshal(p)
}

// DecodeMeshPacket deserialises JSON bytes into a MeshPacket.
func DecodeMeshPacket(data []byte) (*MeshPacket, error) {
	var p MeshPacket
	return &p, json.Unmarshal(data, &p)
}

// EncodeBundle serialises a BPv7Bundle to JSON bytes.
// Used for testing and debugging — the real BPv7 encoding is handled by dtnd.
func (b *BPv7Bundle) Encode() ([]byte, error) {
	return json.Marshal(b)
}

// DecodeBundle deserialises JSON bytes into a BPv7Bundle.
func DecodeBundle(data []byte) (*BPv7Bundle, error) {
	var b BPv7Bundle
	return &b, json.Unmarshal(data, &b)
}
