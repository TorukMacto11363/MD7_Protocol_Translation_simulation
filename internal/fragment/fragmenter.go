package fragment

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
)

// MAX_FRAGMENT_SIZE is the maximum number of data bytes per fragment.
// Each fragment is serialised to JSON before being sent over TCP. With 80 bytes
// of data, the resulting JSON packet is approximately 160-180 bytes — well within
// the TCP simulation's unlimited capacity.
//
// Note: in the hardware deployment this value was reduced to 38 bytes because
// real LoRa packets are limited to ~50 bytes total (due to PKC encryption overhead
// on Meshtastic firmware 2.7.15). In simulation there is no such constraint, so
// we keep 80 bytes for a cleaner demonstration with fewer fragments.
const MAX_FRAGMENT_SIZE = 80

// Fragment represents one piece of a larger DTN bundle payload.
// All fragments from the same bundle share the same BundleID so the
// receiver knows which fragments belong together.
//
// In simulation, fragments are JSON-encoded and sent over TCP connections.
// In hardware, they use a compact binary encoding to fit within LoRa limits.
type Fragment struct {
	BundleID    string // random hex ID shared by all fragments of one bundle
	Index       int    // this fragment's position in the sequence, 0-based
	Total       int    // total number of fragments in this bundle
	PayloadSize int    // byte length of the original complete payload
	Data        []byte // this fragment's slice of the payload
}

// String returns a short human-readable summary for log output.
func (f *Fragment) String() string {
	return fmt.Sprintf("Fragment[%s index=%d/%d size=%d]",
		f.BundleID[:8], f.Index, f.Total-1, len(f.Data))
}

// generateBundleID creates a random 16-character hex string to uniquely
// identify a bundle across all its fragments.
func generateBundleID() string {
	b := make([]byte, 8)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// Fragmentize splits a payload into a slice of fragments, each carrying at most
// MAX_FRAGMENT_SIZE bytes of data. All fragments share the same BundleID so
// the receiver can identify and reassemble them.
//
// If the entire payload fits in one fragment, a single-element slice is returned.
func Fragmentize(payload []byte) []*Fragment {
	bundleID := generateBundleID()
	total := (len(payload) + MAX_FRAGMENT_SIZE - 1) / MAX_FRAGMENT_SIZE

	var fragments []*Fragment
	for i := 0; i < total; i++ {
		start := i * MAX_FRAGMENT_SIZE
		end := start + MAX_FRAGMENT_SIZE
		if end > len(payload) {
			end = len(payload)
		}

		// Copy the slice — never share underlying array between fragments
		chunk := make([]byte, end-start)
		copy(chunk, payload[start:end])

		fragments = append(fragments, &Fragment{
			BundleID:    bundleID,
			Index:       i,
			Total:       total,
			PayloadSize: len(payload),
			Data:        chunk,
		})
	}
	return fragments
}
