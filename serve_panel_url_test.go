package main

import (
	"strings"
	"testing"
)

// A panel URL the client refuses stops start-up with an error that does not
// carry the token.
func TestRunServeRejectsBadPanelURL(t *testing.T) {
	const token = "gpmcp_serve_test"
	t.Setenv("GAMEPLANE_PANEL_URL", "")
	t.Setenv("GAMEPLANE_PANEL_CA", "")
	t.Setenv("GAMEPLANE_MCP_TOKEN", token)
	for name, tt := range map[string]struct{ url, want string }{
		"plain http":  {url: "http://panel.example.com", want: "must use https"},
		"no host":     {url: "https://", want: "must include a host"},
		"credentials": {url: "https://user:pw@panel.example.com", want: "must not contain credentials"},
	} {
		t.Run(name, func(t *testing.T) {
			err := runServe(t.Context(), []string{"--panel-url", tt.url})
			if err == nil {
				t.Fatal("runServe succeeded, want an error")
			}
			if msg := err.Error(); !strings.HasPrefix(msg, "build panel client: ") || !strings.Contains(msg, tt.want) || strings.Contains(msg, token) {
				t.Errorf("error = %q, want a panel client error with %q and no token", msg, tt.want)
			}
		})
	}
}
