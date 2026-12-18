package panel

import (
	"context"
	"errors"
	"net/http"
	"testing"
)

// A fan-out whose parent context ends must fail, not return an empty list
// that reports every cluster as unavailable.
func TestFanOutReturnsParentContextError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c, _ := newTestClient(t, map[string]handlerFunc{
		"/clusters": reply(`{"items":[{"name":"east"},{"name":"west"}]}`),
		"/pods": func(*http.Request) (int, string) {
			cancel()
			return http.StatusInternalServerError, "cancelled"
		},
	})

	pods, err := c.ListPods(ctx, "games", "")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("ListPods error = %v (pods %v), want context.Canceled", err, pods)
	}
}

// The system-logs routes serve only the current container, so previous=true
// is refused before any request is sent.
func TestPodLogsRefusesPreviousForSystemPods(t *testing.T) {
	c, api := newTestClient(t, map[string]handlerFunc{
		"/admin/system-logs/api":      reply("current api log"),
		"/admin/system-logs/operator": reply("current operator log"),
	})
	for _, pod := range []string{"gameplane-api-7d9", "gameplane-operator-5c4"} {
		_, err := c.PodLogs(clusterCtx("prod"), "gameplane-system", pod, "", 0, true)
		if !errors.Is(err, errSystemPreviousLogs) {
			t.Errorf("PodLogs(%s, previous) error = %v, want errSystemPreviousLogs", pod, err)
		}
	}
	if reqs := api.requests(); len(reqs) != 0 {
		t.Errorf("want no request, got %d", len(reqs))
	}
}

// A game server pod without a server target still gets the "server is
// required" error when previous=true, not the system-pod one.
func TestPodLogsPreviousOnGamePodNeedsServer(t *testing.T) {
	c, _ := newTestClient(t, map[string]handlerFunc{})
	_, err := c.PodLogs(clusterCtx("prod"), "games", "mc-0", "", 0, true)
	if err == nil || errors.Is(err, errSystemPreviousLogs) {
		t.Fatalf("PodLogs(mc-0, previous) error = %v, want the server-required error", err)
	}
}
