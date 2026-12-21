package panel

import (
	"net/http"
	"strings"
	"testing"

	"github.com/GameplanePanel/gameplane/mcp-server/internal/reader"
)

const labelledBackups = `{"items":[` +
	`{"metadata":{"name":"b1","namespace":"games","labels":{"schedule":"nightly"}}},` +
	`{"metadata":{"name":"b2","namespace":"games","labels":{"schedule":"weekly"}}},` +
	`{"metadata":{"name":"b3","namespace":"games"}}]}`

// The API ignores labelSelector on its CRD list routes, so the fake returns
// every object and the client must filter.
func TestListCRDAppliesLabelSelector(t *testing.T) {
	local := reader.Target{Cluster: "prod"}
	for _, tt := range []struct {
		name, namespace, selector, want string
		target                          reader.Target
	}{
		{name: "one namespace", target: local, namespace: "games", selector: "schedule=nightly", want: "b1"},
		{name: "every cluster", namespace: "games", selector: "schedule in (nightly, weekly)", want: "b1,b2,b1,b2"},
		{name: "namespace loop", target: local, selector: "!schedule", want: "b3"},
		{name: "empty selector keeps everything", target: local, namespace: "games", want: "b1,b2,b3"},
		{name: "no match", target: local, namespace: "games", selector: "schedule=none", want: ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := newTestClient(t, map[string]handlerFunc{
				"/clusters":   reply(clustersReply),
				"/namespaces": reply(`{"namespaces":["games"]}`),
				"/backups":    reply(labelledBackups),
			})
			list, err := c.ListCRD(reader.WithTarget(t.Context(), tt.target), "Backup", tt.namespace, tt.selector)
			if err != nil {
				t.Fatalf("ListCRD: %v", err)
			}
			if list.Items == nil {
				t.Error("Items is nil, want a non-nil slice")
			}
			names := make([]string, 0, len(list.Items))
			for _, it := range list.Items {
				names = append(names, it.GetName())
			}
			if got := strings.Join(names, ","); got != tt.want {
				t.Errorf("items = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestListCRDSelectorKeepsNotice(t *testing.T) {
	c, _ := newTestClient(t, map[string]handlerFunc{
		"/namespaces": reply(`{"namespaces":["games","locked"]}`),
		"/backups": func(r *http.Request) (int, string) {
			if r.URL.Query().Get("namespace") == "locked" {
				return http.StatusForbidden, "no access"
			}
			return http.StatusOK, labelledBackups
		},
	})
	list, err := c.ListCRD(reader.WithTarget(t.Context(), reader.Target{Cluster: "prod"}), "Backup", "", "schedule=nightly")
	if err != nil {
		t.Fatalf("ListCRD: %v", err)
	}
	if len(list.Items) != 1 {
		t.Errorf("got %d items, want 1", len(list.Items))
	}
	if got, want := list.GetResourceVersion(), "skipped namespaces: locked"; got != want {
		t.Errorf("resource version = %q, want %q", got, want)
	}
}

func TestListCRDRejectsMalformedSelector(t *testing.T) {
	for name, target := range map[string]reader.Target{"one cluster": {Cluster: "prod"}, "every cluster": {}} {
		t.Run(name, func(t *testing.T) {
			c, api := newTestClient(t, map[string]handlerFunc{})
			ctx := reader.WithTarget(t.Context(), target)
			_, err := c.ListCRD(ctx, "Backup", "games", "app in (")
			if err == nil || !strings.Contains(err.Error(), `parse label selector "app in ("`) {
				t.Errorf("error = %v, want a label selector parse error", err)
			}
			if n := len(api.requests()); n != 0 {
				t.Errorf("%d requests sent, want none", n)
			}
		})
	}
}
