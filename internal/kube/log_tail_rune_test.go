package kube

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestReadLogTailStartsOnRuneBoundary(t *testing.T) {
	for name, char := range map[string]string{"two bytes": "é", "three bytes": "€", "four bytes": "🎮"} {
		t.Run(name, func(t *testing.T) {
			// Each trailing length moves the cut to another byte of the rune.
			for extra := range len(char) {
				input := strings.Repeat(char, maxLogBytes/len(char)+2) + strings.Repeat("x", extra)
				got, truncated, err := readLogTail(strings.NewReader(input))
				if err != nil || !truncated {
					t.Fatalf("extra %d: truncated=%v, err=%v", extra, truncated, err)
				}
				if !utf8.Valid(got) {
					t.Errorf("extra %d: tail splits a rune", extra)
				}
				if !strings.HasSuffix(input, string(got)) || len(got) <= maxLogBytes-len(char) {
					t.Errorf("extra %d: got %d bytes, want the newest bytes of the input", extra, len(got))
				}
			}
		})
	}
}

// Output that is not UTF-8 loses at most three bytes, not all of it.
func TestReadLogTailKeepsInvalidUTF8(t *testing.T) {
	got, truncated, err := readLogTail(strings.NewReader(strings.Repeat("\x80", maxLogBytes+1)))
	if err != nil || !truncated {
		t.Fatalf("truncated=%v, err=%v", truncated, err)
	}
	if want := maxLogBytes - 3; len(got) != want {
		t.Errorf("got %d bytes, want %d", len(got), want)
	}
}

// A complete log is returned as is, even when it starts mid-rune.
func TestReadLogTailLeavesCompleteLogAlone(t *testing.T) {
	const input = "\x80\x80partial"
	got, truncated, err := readLogTail(strings.NewReader(input))
	if err != nil || truncated || string(got) != input {
		t.Errorf("got %q, truncated=%v, err=%v; want the input unchanged", got, truncated, err)
	}
}
