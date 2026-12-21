package main

import (
	"strings"
	"testing"
)

func TestOOMAdviceMatchesWholeWordOnly(t *testing.T) {
	for symptom, want := range map[string]bool{
		"OOM":                               true,
		"container was OOMKilled":           true,
		"last event is OOMKilling":          true,
		"pod got oom-killed twice":          true,
		"OOM killed after an hour":          true,
		"the server OOMs under load":        true,
		"java.lang.OutOfMemoryError":        true,
		"the node ran out of memory":        true,
		"players cannot join the room":      false,
		"zoom level resets on the live map": false,
		"boom sound missing":                false,
	} {
		got := false
		for _, rule := range matchFixRules(symptom) {
			got = got || strings.HasPrefix(rule.advice, "OOMKilled")
		}
		if got != want {
			t.Errorf("%q: OOM advice = %v, want %v", symptom, got, want)
		}
	}
}

func TestImagePullAdviceDoesNotBlameTheDialGuard(t *testing.T) {
	rules := matchFixRules("ImagePullBackOff")
	if len(rules) != 1 {
		t.Fatalf("got %d rules, want 1", len(rules))
	}
	if advice := rules[0].advice; strings.Contains(advice, "netguard") || !strings.Contains(advice, "can't reach. ") {
		t.Errorf("advice = %q, want no netguard mention", advice)
	}
}
