package panel

import (
	"net/http"
	"testing"

	"github.com/GameplanePanel/gameplane/mcp-server/internal/reader"
)

const oneEvent = `{"items":[{"metadata":{"name":"ev1"}}],"truncated":false,"total":1}`

// cutEvents answers one event out of total.
func cutEvents(total string) handlerFunc {
	return reply(`{"items":[{"metadata":{"name":"ev1"}}],"truncated":true,"total":` + total + `}`)
}

// byNamespace dispatches on the namespace query parameter.
func byNamespace(m map[string]handlerFunc) handlerFunc {
	return func(r *http.Request) (int, string) {
		h, ok := m[r.URL.Query().Get("namespace")]
		if !ok {
			return http.StatusForbidden, "no access"
		}
		return h(r)
	}
}

func TestListEventsReportsEventsCutByTheAPI(t *testing.T) {
	const namespaces = `{"namespaces":["games","locked","ops","quiet"]}`
	east := byNamespace(map[string]handlerFunc{"games": cutEvents("342"), "ops": cutEvents("101"), "quiet": reply(oneEvent)})
	for _, tt := range []struct {
		name, namespace, want string
		target                reader.Target
	}{
		{name: "one namespace", target: reader.Target{Cluster: "east"}, namespace: "games",
			want: "events cut by the API: games (1 of 342)"},
		{name: "complete answer has no notice", target: reader.Target{Cluster: "east"}, namespace: "quiet"},
		{name: "namespace loop", target: reader.Target{Cluster: "east"},
			want: "skipped namespaces: locked; events cut by the API: games (1 of 342), ops (1 of 101)"},
		{name: "every cluster",
			want: "unavailable clusters: bad; skipped namespaces: east/locked; " +
				"events cut by the API: east/games (1 of 342), east/ops (1 of 101)"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := newTestClient(t, map[string]handlerFunc{
				"/clusters":   reply(`{"items":[{"name":"east"},{"name":"bad"}]}`),
				"/namespaces": reply(namespaces),
				"/kube-events": byCluster(map[string]handlerFunc{
					"east": east,
					"bad":  fail(http.StatusInternalServerError, "boom"),
				}),
			})
			list, err := c.ListEvents(reader.WithTarget(t.Context(), tt.target), tt.namespace, "")
			if err != nil {
				t.Fatalf("ListEvents: %v", err)
			}
			if len(list.Items) == 0 {
				t.Error("got no events")
			}
			if list.ResourceVersion != tt.want {
				t.Errorf("resource version = %q, want %q", list.ResourceVersion, tt.want)
			}
		})
	}
}
