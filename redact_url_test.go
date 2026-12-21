package main

import "testing"

func TestRedactURL(t *testing.T) {
	for raw, want := range map[string]string{
		"https://panel.example.com":                      "https://panel.example.com",
		"https://panel.example.com/base?token=x#frag":    "https://panel.example.com/base",
		"https://user:secret@panel.example.com:8443/api": "https://panel.example.com:8443/api",
		"https://panel.example.com/%zz?token=x":          "<invalid URL>",
	} {
		if got := redactURL(raw); got != want {
			t.Errorf("redactURL(%q) = %q, want %q", raw, got, want)
		}
	}
}
