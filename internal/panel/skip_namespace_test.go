package panel

import (
	"context"
	"net/http"
	"testing"
)

func lockedPods(r *http.Request) (int, string) {
	if r.URL.Query().Get("namespace") == "locked" {
		return http.StatusForbidden, "no pods access"
	}
	return http.StatusOK, `{"items":[{"metadata":{"name":"mc","namespace":"games"}}]}`
}

// A namespace the user may list but not read is skipped and named, as in
// break-glass mode, instead of failing the whole cluster.
func TestNamespaceLoopSkipsForbiddenNamespace(t *testing.T) {
	c, _ := newTestClient(t, map[string]handlerFunc{
		"/namespaces": reply(`{"namespaces":["games","locked"]}`),
		"/pods":       lockedPods,
	})
	pods, err := c.ListPods(clusterCtx("prod"), "", "")
	if err != nil {
		t.Fatalf("ListPods: %v", err)
	}
	if len(pods.Items) != 1 {
		t.Errorf("want 1 pod, got %d", len(pods.Items))
	}
	if want := "skipped namespaces: locked"; pods.ResourceVersion != want {
		t.Errorf("resource version = %q, want %q", pods.ResourceVersion, want)
	}
}

func TestFanOutNamesSkippedNamespacesPerCluster(t *testing.T) {
	c, _ := newTestClient(t, map[string]handlerFunc{
		"/clusters":   reply(`{"items":[{"name":"east"},{"name":"bad"}]}`),
		"/namespaces": reply(`{"namespaces":["games","locked"]}`),
		"/pods": byCluster(map[string]handlerFunc{
			"east": lockedPods,
			"bad":  fail(http.StatusInternalServerError, "boom"),
		}),
	})
	pods, err := c.ListPods(context.Background(), "", "")
	if err != nil {
		t.Fatalf("ListPods: %v", err)
	}
	if want := "unavailable clusters: bad; skipped namespaces: east/locked"; pods.ResourceVersion != want {
		t.Errorf("resource version = %q, want %q", pods.ResourceVersion, want)
	}
}
