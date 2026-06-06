package fragment

import (
	"fmt"
	"sort"
	"sync"
	"time"
)

// ReassemblyBuffer holds incoming fragments for one bundle
// until all pieces have arrived
type ReassemblyBuffer struct {
	BundleID    string
	Fragments   []*Fragment
	Total       int
	PayloadSize int
	FirstSeen   time.Time
}

// isComplete returns true when all fragments have arrived
func (rb *ReassemblyBuffer) isComplete() bool {
	return len(rb.Fragments) == rb.Total
}

// reassemble combines all fragments back into the original payload
func (rb *ReassemblyBuffer) reassemble() ([]byte, error) {
	// Sort fragments by index to handle out-of-order arrival
	sort.Slice(rb.Fragments, func(i, j int) bool {
		return rb.Fragments[i].Index < rb.Fragments[j].Index
	})

	// Verify no gaps
	for i, f := range rb.Fragments {
		if f.Index != i {
			return nil, fmt.Errorf("missing fragment %d for bundle %s", i, rb.BundleID)
		}
	}

	// Concatenate all fragment data in order
	result := make([]byte, 0, rb.PayloadSize)
	for _, f := range rb.Fragments {
		result = append(result, f.Data...)
	}

	return result, nil
}

// Reassembler manages multiple in-progress bundle reassemblies.
// It is safe for concurrent use from multiple goroutines.
type Reassembler struct {
	mu      sync.Mutex
	buffers map[string]*ReassemblyBuffer
	timeout time.Duration
}

// NewReassembler creates a new Reassembler.
// timeout is how long to wait for missing fragments before discarding.
func NewReassembler(timeout time.Duration) *Reassembler {
	r := &Reassembler{
		buffers: make(map[string]*ReassemblyBuffer),
		timeout: timeout,
	}
	// Start background cleanup goroutine
	go r.cleanupLoop()
	return r
}

// AddFragment adds an incoming fragment to the reassembly buffer.
// If this fragment completes the bundle, returns the full payload and true.
// Otherwise returns nil and false — still waiting for more fragments.
func (r *Reassembler) AddFragment(f *Fragment) ([]byte, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	// Get or create buffer for this bundle
	buf, exists := r.buffers[f.BundleID]
	if !exists {
		buf = &ReassemblyBuffer{
			BundleID:    f.BundleID,
			Total:       f.Total,
			PayloadSize: f.PayloadSize,
			FirstSeen:   time.Now(),
		}
		r.buffers[f.BundleID] = buf
		fmt.Printf("[REASSEMBLER] New bundle started: %s (expecting %d fragments)\n",
			f.BundleID[:8], f.Total)
	}

	// Add this fragment
	buf.Fragments = append(buf.Fragments, f)
	fmt.Printf("[REASSEMBLER] Got fragment %d/%d for bundle %s\n",
		f.Index+1, f.Total, f.BundleID[:8])

	// Check if all fragments arrived
	if buf.isComplete() {
		payload, err := buf.reassemble()
		if err != nil {
			fmt.Printf("[REASSEMBLER] Reassembly failed for %s: %v\n",
				f.BundleID[:8], err)
			delete(r.buffers, f.BundleID)
			return nil, false
		}

		fmt.Printf("[REASSEMBLER] Bundle %s complete! Reassembled %d bytes\n",
			f.BundleID[:8], len(payload))
		delete(r.buffers, f.BundleID)
		return payload, true
	}

	return nil, false
}

// cleanupLoop runs every minute and discards incomplete bundles
// whose fragments never fully arrived — prevents memory leaks
func (r *Reassembler) cleanupLoop() {
	for {
		time.Sleep(1 * time.Minute)
		r.mu.Lock()
		now := time.Now()
		for id, buf := range r.buffers {
			if now.Sub(buf.FirstSeen) > r.timeout {
				fmt.Printf("[REASSEMBLER] Discarding incomplete bundle %s (timeout)\n",
					id[:8])
				delete(r.buffers, id)
			}
		}
		r.mu.Unlock()
	}
}
