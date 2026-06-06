package fragment

import (
	"fmt"
	"testing"
	"time"
)

func TestFragmentSmallPayload(t *testing.T) {
	// Small payload — should produce exactly 1 fragment
	payload := []byte("Hello DTN world")
	fragments := Fragmentize(payload)

	if len(fragments) != 1 {
		t.Errorf("expected 1 fragment, got %d", len(fragments))
	}
	fmt.Printf("Small payload (%d bytes) → %d fragment\n",
		len(payload), len(fragments))
}

func TestFragmentLargePayload(t *testing.T) {
	// Large payload — should produce multiple fragments
	// Generate 600 bytes of test data
	payload := make([]byte, 600)
	for i := range payload {
		payload[i] = byte(i % 256)
	}

	fragments := Fragmentize(payload)
	expectedFragments := 3 // 600 / 200 = 3

	if len(fragments) != expectedFragments {
		t.Errorf("expected %d fragments, got %d", expectedFragments, len(fragments))
	}

	fmt.Printf("Large payload (%d bytes) → %d fragments\n",
		len(payload), len(fragments))

	for _, f := range fragments {
		fmt.Printf("  %s\n", f.String())
	}

	// Verify all fragments have same BundleID
	for _, f := range fragments {
		if f.BundleID != fragments[0].BundleID {
			t.Error("fragments have different BundleIDs")
		}
	}
}

func TestReassembleInOrder(t *testing.T) {
	// Fragment then reassemble in order — should get original back
	original := make([]byte, 500)
	for i := range original {
		original[i] = byte(i % 256)
	}

	fragments := Fragmentize(original)
	r := NewReassembler(5 * time.Minute)

	var result []byte
	for _, f := range fragments {
		payload, complete := r.AddFragment(f)
		if complete {
			result = payload
		}
	}

	if result == nil {
		t.Fatal("reassembly never completed")
	}

	if len(result) != len(original) {
		t.Errorf("length mismatch: got %d, want %d", len(result), len(original))
	}

	for i := range original {
		if result[i] != original[i] {
			t.Errorf("byte mismatch at position %d", i)
		}
	}

	fmt.Printf("Reassembly complete: %d bytes ✅\n", len(result))
}

func TestReassembleOutOfOrder(t *testing.T) {
	// Fragment then reassemble OUT of order — simulates LoRa reordering
	original := make([]byte, 600)
	for i := range original {
		original[i] = byte(i % 256)
	}

	fragments := Fragmentize(original)
	r := NewReassembler(5 * time.Minute)

	// Add fragments in REVERSE order — fragment 2, then 1, then 0
	var result []byte
	for i := len(fragments) - 1; i >= 0; i-- {
		payload, complete := r.AddFragment(fragments[i])
		if complete {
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

	fmt.Printf("Out-of-order reassembly complete: %d bytes ✅\n", len(result))
}

func TestFragmentExactBoundary(t *testing.T) {
	// Test payload exactly at boundary — 200 bytes = exactly 1 fragment
	payload := make([]byte, 200)
	fragments := Fragmentize(payload)
	if len(fragments) != 1 {
		t.Errorf("200 bytes should be 1 fragment, got %d", len(fragments))
	}

	// 201 bytes = exactly 2 fragments
	payload = make([]byte, 201)
	fragments = Fragmentize(payload)
	if len(fragments) != 2 {
		t.Errorf("201 bytes should be 2 fragments, got %d", len(fragments))
	}

	fmt.Println("Boundary tests passed ✅")
}
