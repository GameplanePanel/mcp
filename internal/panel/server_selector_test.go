package panel

import (
	"errors"
	"strings"
	"testing"

	"github.com/GameplanePanel/gameplane/mcp-server/internal/reader"
)

// The per-server pod route takes no selector, so the client filters.
func TestListPodsForServerAppliesLabelSelector(t *testing.T) {
	for name, target := range map[string]reader.Target{
		"one cluster":   {Cluster: "east", Server: "mc"},
		"every cluster": {Server: "mc"},
	} {
		t.Run(name, func(t *testing.T) {
			c, _ := newTestClient(t, map[string]handlerFunc{
				"/clusters": reply(`{"items":[{"name":"east"}]}`),
				"/servers/mc/pods": reply(`{"items":[` +
					`{"metadata":{"name":"mc-0","labels":{"role":"game"}}},` +
					`{"metadata":{"name":"mc-backup","labels":{"role":"backup"}}}]}`),
			})
			pods, err := c.ListPods(reader.WithTarget(t.Context(), target), "games", "role=game")
			if err != nil {
				t.Fatalf("ListPods: %v", err)
			}
			if len(pods.Items) != 1 || pods.Items[0].Name != "mc-0" {
				t.Errorf("got %d pods, want only mc-0", len(pods.Items))
			}
		})
	}
}

func TestServerTargetRefusesBadSelectorsBeforeAnyRequest(t *testing.T) {
	for name, target := range map[string]reader.Target{
		"one cluster":   {Cluster: "east", Server: "mc"},
		"every cluster": {Server: "mc"},
	} {
		t.Run(name, func(t *testing.T) {
			c, api := newTestClient(t, map[string]handlerFunc{})
			ctx := reader.WithTarget(t.Context(), target)
			if _, err := c.ListEvents(ctx, "games", "reason=BackOff"); !errors.Is(err, errServerFieldSelector) {
				t.Errorf("ListEvents error = %v, want errServerFieldSelector", err)
			}
			if _, err := c.ListPods(ctx, "games", "app in ("); err == nil || !strings.Contains(err.Error(), "parse label selector") {
				t.Errorf("ListPods error = %v, want a label selector parse error", err)
			}
			if n := len(api.requests()); n != 0 {
				t.Errorf("%d requests sent, want none", n)
			}
		})
	}
}
