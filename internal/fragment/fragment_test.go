package fragment

import (
	"fmt"
	"testing"
	"time"
)

func TestFragmentSmallPayload(t *testing.T) {
	// A payload smaller than MAX_FRAGMENT_SIZE should produce exactly one fragment
	payload := []byte("Hello DTN world")
	fragments := Fragmentize(payload)

	if len(fragments) != 1 {
		t.Errorf("expected 1 fragment for small payload, got %d", len(fragments))
	}
	fmt.Printf("Small payload (%d bytes) -> %d fragment\n", len(payload), len(fragments))
}

func TestFragmentLargePayload(t *testing.T) {
	// A 600-byte payload with MAX_FRAGMENT_SIZE=80 should produce 8 fragments
	// (600 / 80 = 7.5 -> rounds up to 8)
	payload := make([]byte, 600)
	for i := range payload {
		payload[i] = byte(i % 256)
	}

	fragments := Fragmentize(payload)
	expectedFragments := (600 + MAX_FRAGMENT_SIZE - 1) / MAX_FRAGMENT_SIZE

	if len(fragments) != expectedFragments {
		t.Errorf("expected %d fragments for 600-byte payload, got %d",
			expectedFragments, len(fragments))
	}

	fmt.Printf("Large payload (%d bytes) -> %d fragments\n", len(payload), len(fragments))
	for _, f := range fragments {
		fmt.Printf("  %s\n", f.String())
	}

	// All fragments must share the same BundleID so the receiver can group them
	for _, f := range fragments {
		if f.BundleID != fragments[0].BundleID {
			t.Error("fragments from the same bundle have different BundleIDs")
		}
	}
}

func TestReassembleInOrder(t *testing.T) {
	// Fragment a payload and reassemble in arrival order — should return the original
	original := make([]byte, 500)
	for i := range original {
		original[i] = byte(i % 256)
	}

	fragments := Fragmentize(original)
	r := NewReassembler(5 * time.Minute)

	var result []byte
	for _, f := range fragments {
		if payload, complete := r.AddFragment(f); complete {
			result = payload
		}
	}

	if result == nil {
		t.Fatal("reassembly never completed — last AddFragment did not return complete=true")
	}
	if len(result) != len(original) {
		t.Errorf("length mismatch: got %d bytes, want %d", len(result), len(original))
	}
	for i := range original {
		if result[i] != original[i] {
			t.Errorf("byte mismatch at position %d", i)
		}
	}
	fmt.Printf("In-order reassembly: %d bytes correct\n", len(result))
}

func TestReassembleOutOfOrder(t *testing.T) {
	// Reassemble fragments delivered in reverse order.
	// This simulates LoRa network reordering where packets do not arrive sequentially.
	original := make([]byte, 600)
	for i := range original {
		original[i] = byte(i % 256)
	}

	fragments := Fragmentize(original)
	r := NewReassembler(5 * time.Minute)

	var result []byte
	for i := len(fragments) - 1; i >= 0; i-- {
		if payload, complete := r.AddFragment(fragments[i]); complete {
			result = payload
		}
	}

	if result == nil {
		t.Fatal("out-of-order reassembly never completed")
	}
	for i := range original {
		if result[i] != original[i] {
			t.Errorf("byte mismatch at position %d after out-of-order reassembly", i)
		}
	}
	fmt.Printf("Out-of-order reassembly: %d bytes correct\n", len(result))
}

func TestFragmentBoundary(t *testing.T) {
	// A payload exactly MAX_FRAGMENT_SIZE bytes should produce exactly 1 fragment.
	// One byte over should produce exactly 2.
	exact := make([]byte, MAX_FRAGMENT_SIZE)
	if n := len(Fragmentize(exact)); n != 1 {
		t.Errorf("%d bytes should produce 1 fragment, got %d", MAX_FRAGMENT_SIZE, n)
	}

	oneOver := make([]byte, MAX_FRAGMENT_SIZE+1)
	if n := len(Fragmentize(oneOver)); n != 2 {
		t.Errorf("%d bytes should produce 2 fragments, got %d", MAX_FRAGMENT_SIZE+1, n)
	}

	fmt.Println("Boundary tests passed")
}
