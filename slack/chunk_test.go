package slack

import (
	"strings"
	"testing"
)

// TestSplitMessage_Empty: empty string
func TestSplitMessage_Empty(t *testing.T) {
	got := splitMessage("", 100)
	if len(got) != 0 {
		t.Errorf("expected empty slice; got %v", got)
	}
}

// TestSplitMessage_LessThanN: length less than n
func TestSplitMessage_LessThanN(t *testing.T) {
	got := splitMessage("hello", 100)
	if len(got) != 1 || got[0] != "hello" {
		t.Errorf("expected [hello]; got %v", got)
	}
}

// TestSplitMessage_EqualToN: length equal to n
func TestSplitMessage_EqualToN(t *testing.T) {
	got := splitMessage("abcde", 5)
	if len(got) != 1 || got[0] != "abcde" {
		t.Errorf("expected [abcde]; got %v", got)
	}
}

// TestSplitMessage_GreaterThanN: length greater than n (not a multiple)
func TestSplitMessage_GreaterThanN(t *testing.T) {
	got := splitMessage("abcdefg", 3)
	want := []string{"abc", "def", "g"}
	if len(got) != len(want) {
		t.Fatalf("expected %d chunks; got %d (%v)", len(want), len(got), got)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Errorf("chunk %d: expected %q; got %q", i, want[i], got[i])
		}
	}
}

// TestSplitMessage_ExactMultiple: length is an exact multiple of n
func TestSplitMessage_ExactMultiple(t *testing.T) {
	got := splitMessage("abcdef", 3)
	want := []string{"abc", "def"}
	if len(got) != len(want) {
		t.Fatalf("expected %d chunks; got %d (%v)", len(want), len(got), got)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Errorf("chunk %d: expected %q; got %q", i, want[i], got[i])
		}
	}
}

// TestSplitMessage_NonPositive: n <= 0 does not split
func TestSplitMessage_NonPositive(t *testing.T) {
	tests := []struct {
		name string
		n    int
	}{
		{"zero", 0},
		{"negative", -1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := splitMessage("abcdef", tt.n)
			if len(got) != 1 || got[0] != "abcdef" {
				t.Errorf("expected [abcdef]; got %v", got)
			}
		})
	}
}

// TestSplitMessage_MultiByte: multi-byte characters are split by rune (never in the middle of a byte sequence)
func TestSplitMessage_MultiByte(t *testing.T) {
	// The first 3 characters are kanji, 9 bytes in UTF-8
	got := splitMessage("日本語ABC", 2)
	want := []string{"日本", "語A", "BC"}
	if len(got) != len(want) {
		t.Fatalf("expected %d chunks; got %d (%v)", len(want), len(got), got)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Errorf("chunk %d: expected %q; got %q", i, want[i], got[i])
		}
	}
}

// TestSplitMessage_LargeText: large text is split into several chunks
func TestSplitMessage_LargeText(t *testing.T) {
	s := strings.Repeat("a", 10000)
	got := splitMessage(s, 3000)
	if len(got) != 4 {
		t.Errorf("expected 4 chunks for 10000 chars / 3000; got %d", len(got))
	}
	totalLen := 0
	for _, c := range got {
		totalLen += len(c)
	}
	if totalLen != 10000 {
		t.Errorf("total length mismatch: expected 10000; got %d", totalLen)
	}
}
