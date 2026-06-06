package fragment

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
)

// MAX_FRAGMENT_SIZE is the maximum bytes per Meshtastic packet.
// Real LoRa hardware limit is ~230 bytes.
// We use 200 to leave room for fragment header overhead.
// Each fragment DATA is 200 bytes but when serialised to JSON the total becomes 347 bytes because the JSON adds overhead from the struct fields
const MAX_FRAGMENT_SIZE = 80

// Fragment represents one piece of a larger bundle.
// Each fragment carries enough information to reassemble the original.
type Fragment struct {
	BundleID    string // unique ID shared by all fragments of same bundle
	Index       int    // which fragment this is (0, 1, 2...)
	Total       int    // how many fragments in total
	PayloadSize int    // size of the original full payload
	Data        []byte // this fragment's chunk of data
}

// String returns a human readable description of the fragment
func (f *Fragment) String() string {
	return fmt.Sprintf("Fragment[%s index=%d/%d size=%d]",
		f.BundleID[:8], f.Index, f.Total-1, len(f.Data))
}

// generateBundleID creates a random unique ID for a bundle
func generateBundleID() string {
	bytes := make([]byte, 8)
	rand.Read(bytes)
	return hex.EncodeToString(bytes)
}

// Fragmentize splits a large payload into fragments
// each small enough for one Meshtastic LoRa packet.
// If payload fits in one fragment, returns a slice with one element.
func Fragmentize(payload []byte) []*Fragment {
	bundleID := generateBundleID()
	total := (len(payload) + MAX_FRAGMENT_SIZE - 1) / MAX_FRAGMENT_SIZE

	var fragments []*Fragment
	for i := 0; i < total; i++ {
		// Calculate start and end of this chunk
		start := i * MAX_FRAGMENT_SIZE
		end := start + MAX_FRAGMENT_SIZE
		if end > len(payload) {
			end = len(payload)
		}

		// Copy the chunk — never share underlying array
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
