package fragment

import (
	"fmt"
	"sort"
	"sync"
	"time"
)

// reassemblyBuffer holds the fragments received so far for one bundle.
// Fragments can arrive in any order — the buffer sorts them before reassembling.
type reassemblyBuffer struct {
	BundleID    string      // identifies which bundle this buffer belongs to
	Fragments   []*Fragment // fragments collected so far
	Total       int         // total number of fragments expected
	PayloadSize int         // expected size of the reassembled payload
	FirstSeen   time.Time   // used to expire stale incomplete bundles
}

// isComplete returns true when all expected fragments have arrived.
func (rb *reassemblyBuffer) isComplete() bool {
	return len(rb.Fragments) == rb.Total
}

// reassemble sorts collected fragments by index and joins their data slices.
// Returns an error if any fragment is missing (gap detected in the sequence).
func (rb *reassemblyBuffer) reassemble() ([]byte, error) {
	sort.Slice(rb.Fragments, func(i, j int) bool {
		return rb.Fragments[i].Index < rb.Fragments[j].Index
	})

	for i, f := range rb.Fragments {
		if f.Index != i {
			return nil, fmt.Errorf("missing fragment %d for bundle %s", i, rb.BundleID)
		}
	}

	result := make([]byte, 0, rb.PayloadSize)
	for _, f := range rb.Fragments {
		result = append(result, f.Data...)
	}
	return result, nil
}

// Reassembler collects incoming fragments and returns the complete payload
// once all fragments for a bundle have arrived.
// Safe for concurrent use from multiple goroutines.
//
// In simulation, bundles typically arrive in full within seconds over TCP.
// A 2-minute timeout is used here — in hardware this is extended to 10 minutes
// to account for EU868 duty cycle delays between retransmission attempts.
type Reassembler struct {
	mu      sync.Mutex
	buffers map[string]*reassemblyBuffer
	timeout time.Duration
}

// NewReassembler creates a Reassembler that discards incomplete bundles
// after the given timeout. Recommended: 2 minutes for simulation, 10 minutes
// for hardware where fragments may arrive across multiple DTN fetch cycles.
func NewReassembler(timeout time.Duration) *Reassembler {
	r := &Reassembler{
		buffers: make(map[string]*reassemblyBuffer),
		timeout: timeout,
	}
	go r.cleanupLoop()
	return r
}

// AddFragment adds an incoming fragment to the appropriate reassembly buffer.
// When the final fragment of a bundle arrives, it returns the complete payload
// and true. Otherwise it returns nil, false and waits for more fragments.
func (r *Reassembler) AddFragment(f *Fragment) ([]byte, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	buf, exists := r.buffers[f.BundleID]
	if !exists {
		buf = &reassemblyBuffer{
			BundleID:    f.BundleID,
			Total:       f.Total,
			PayloadSize: f.PayloadSize,
			FirstSeen:   time.Now(),
		}
		r.buffers[f.BundleID] = buf
		fmt.Printf("[REASSEMBLER] New bundle started: %s (expecting %d fragments)\n",
			f.BundleID[:8], f.Total)
	}

	buf.Fragments = append(buf.Fragments, f)
	fmt.Printf("[REASSEMBLER] Got fragment %d/%d for bundle %s\n",
		f.Index+1, f.Total, f.BundleID[:8])

	if buf.isComplete() {
		payload, err := buf.reassemble()
		if err != nil {
			fmt.Printf("[REASSEMBLER] Reassembly failed for %s: %v\n", f.BundleID[:8], err)
			delete(r.buffers, f.BundleID)
			return nil, false
		}
		fmt.Printf("[REASSEMBLER] Bundle %s complete — reassembled %d bytes\n",
			f.BundleID[:8], len(payload))
		delete(r.buffers, f.BundleID)
		return payload, true
	}

	return nil, false
}

// cleanupLoop runs in the background and discards reassembly buffers
// that have been waiting longer than the timeout. This prevents memory
// leaks when fragments are lost and a bundle can never be completed.
func (r *Reassembler) cleanupLoop() {
	for {
		time.Sleep(1 * time.Minute)
		r.mu.Lock()
		now := time.Now()
		for id, buf := range r.buffers {
			if now.Sub(buf.FirstSeen) > r.timeout {
				fmt.Printf("[REASSEMBLER] Discarding incomplete bundle %s (timeout)\n", id[:8])
				delete(r.buffers, id)
			}
		}
		r.mu.Unlock()
	}
}
