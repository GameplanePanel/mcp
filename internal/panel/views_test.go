package panel

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

// TestViewTableIsTheExpectedRouteSet pins the complete list of routes the
// panel-only tools can reach. Adding a route here is a deliberate review
// point: it must be a side-effect-free GET that returns no secret, and the
// Gameplane API's MCP token allow-list must cover it.
func TestViewTableIsTheExpectedRouteSet(t *testing.T) {
	want := map[string]string{
		"whoami":              "/users/me",
		"clusters":            "/clusters",
		"namespaces":          "/namespaces",
		"server_status":       "/servers/{name}/status",
		"server_capabilities": "/servers/{name}/capabilities",
		"server_access":       "/servers/{name}/access",
		"server_template":     "/servers/{name}/template",
		"players":             "/servers/{name}/players",
		"players_banned":      "/servers/{name}/players/banned",
		"players_operators":   "/servers/{name}/players/operators",
		"players_whitelist":   "/servers/{name}/players/whitelist",
		"mods":                "/servers/{name}/mods",
		"mod_versions":        "/servers/{name}/mods/updates",
		"modpack":             "/servers/{name}/modpack",
		"game_log_history":    "/servers/{name}/logs/history",
		"pod_log_history":     "/servers/{name}/logs/pod/history",
		"captures":            "/servers/{name}:captures",
		"cluster":             "/cluster",
		"cluster_info":        "/cluster/info",
		"cluster_stats":       "/cluster/stats",
		"fleet_inventory":     "/fleet/inventory",
		"fleet_placements":    "/fleet/placements",
		"backup_destinations": "/backup-destinations",
		"backup_destination":  "/backup-destinations/{name}",
		"dns_zones":           "/dns/zones",
		"dns_zone":            "/dns/zones/{name}",
		"dns_records":         "/dns/zones/{name}/records",
		"audit":               "/admin/audit",
		"audit_verify":        "/admin/audit/verify",
		"roles":               "/roles",
		"permissions":         "/roles/permissions",
		"users":               "/users",
		"user_bindings":       "/users/{id}/bindings",
		"installation":        "/admin/installation",
	}
	if len(views) != len(want) {
		t.Errorf("views has %d entries, want %d", len(views), len(want))
	}
	for name, path := range want {
		v, ok := views[name]
		if !ok {
			t.Errorf("view %q missing", name)
			continue
		}
		if v.path != path {
			t.Errorf("view %q path = %q, want %q", name, v.path, path)
		}
	}
	for _, name := range ViewNames() {
		if _, ok := want[name]; !ok {
			t.Errorf("unexpected view %q", name)
		}
	}
}

// TestViewTableExcludesUnsafeRoutes guards against a later edit adding a
// route that starts a pod, streams, downloads or returns credentials.
func TestViewTableExcludesUnsafeRoutes(t *testing.T) {
	banned := []string{"/files", "/ws/", "/events", "download", "export", "credentials", "/sftp", "mcp-tokens", "/share", "security", "/config", ":capture-file", "/console", "/actions"}
	for name, v := range views {
		for _, b := range banned {
			if strings.Contains(v.path, b) {
				t.Errorf("view %q path %q contains banned fragment %q", name, v.path, b)
			}
		}
	}
}

func TestReadViewBuildsPathAndQuery(t *testing.T) {
	c, api := newTestClient(t, map[string]handlerFunc{
		"/servers/mc-1/logs/history": reply(`{"lines":["a","b"]}`),
		"/servers/mc-1:captures":     reply(`{"items":[]}`),
		"/users/7/bindings":          reply(`[]`),
	})

	got, err := c.ReadView(clusterCtx("edge"), "game_log_history",
		map[string]string{"name": "mc-1"},
		map[string]string{"namespace": "games-2", "tail": "50", "from": ""})
	if err != nil {
		t.Fatalf("ReadView: %v", err)
	}
	if want := "{\n  \"lines\": [\n    \"a\",\n    \"b\"\n  ]\n}"; got != want {
		t.Errorf("body = %q, want pretty JSON %q", got, want)
	}

	if _, err := c.ReadView(context.Background(), "captures", map[string]string{"name": "mc-1"}, nil); err != nil {
		t.Fatalf("ReadView captures: %v", err)
	}
	if _, err := c.ReadView(context.Background(), "user_bindings", map[string]string{"id": "7"}, nil); err != nil {
		t.Fatalf("ReadView user_bindings: %v", err)
	}

	reqs := api.requests()
	assertGETWithAuth(t, reqs)
	if len(reqs) != 3 {
		t.Fatalf("requests = %d, want 3", len(reqs))
	}
	q := reqs[0].query
	if q.Get("cluster") != "edge" || q.Get("namespace") != "games-2" || q.Get("tail") != "50" {
		t.Errorf("query = %v, want cluster, namespace and tail", q)
	}
	if q.Has("from") {
		t.Errorf("empty from was sent: %v", q)
	}
	if reqs[1].path != "/servers/mc-1:captures" || reqs[2].path != "/users/7/bindings" {
		t.Errorf("paths = %q, %q", reqs[1].path, reqs[2].path)
	}
}

func TestReadViewReturnsNonJSONAsIs(t *testing.T) {
	c, _ := newTestClient(t, map[string]handlerFunc{
		"/servers/mc-1/logs/pod/history": reply("line one\nline two\n"),
	})
	got, err := c.ReadView(context.Background(), "pod_log_history", map[string]string{"name": "mc-1"}, nil)
	if err != nil {
		t.Fatalf("ReadView: %v", err)
	}
	if got != "line one\nline two\n" {
		t.Errorf("body = %q, want raw text", got)
	}
}

func TestReadViewPropagatesAPIErrors(t *testing.T) {
	c, _ := newTestClient(t, map[string]handlerFunc{
		"/admin/audit": fail(http.StatusForbidden, "missing permission audit.view"),
	})
	_, err := c.ReadView(context.Background(), "audit", nil, map[string]string{"limit": "10"})
	if err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Fatalf("err = %v, want permission denied", err)
	}
}

func TestReadViewRejectsBadArguments(t *testing.T) {
	c, api := newTestClient(t, nil)
	cases := []struct {
		name     string
		view     string
		pathArgs map[string]string
		query    map[string]string
		want     string
	}{
		{"unknown view", "files", nil, nil, "unknown panel view"},
		{"missing name", "server_status", nil, nil, "name is required"},
		{"blank name", "server_status", map[string]string{"name": "  "}, nil, "name is required"},
		{"slash in name", "server_status", map[string]string{"name": "a/b"}, nil, "invalid name"},
		{"dot-dot name", "server_status", map[string]string{"name": "../users"}, nil, "invalid name"},
		{"colon in name", "server_status", map[string]string{"name": "a:capture-file"}, nil, "invalid name"},
		{"query in name", "server_status", map[string]string{"name": "a?x=1"}, nil, "invalid name"},
		{"leading dash", "dns_zone", map[string]string{"name": "-a"}, nil, "invalid name"},
		{"unexpected path arg", "whoami", map[string]string{"name": "x"}, nil, "takes no name"},
		{"unexpected query", "server_status", map[string]string{"name": "a"}, map[string]string{"format": "csv"}, "takes no format"},
		{"long query value", "audit", nil, map[string]string{"before": strings.Repeat("9", maxQueryValueBytes+1)}, "longer than"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := c.ReadView(context.Background(), tc.view, tc.pathArgs, tc.query)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
	if n := len(api.requests()); n != 0 {
		t.Errorf("rejected calls sent %d requests, want 0", n)
	}
}

func TestPrettyJSON(t *testing.T) {
	cases := map[string]string{
		"":           "",
		"   ":        "   ",
		"not json":   "not json",
		`{"a":1}`:    "{\n  \"a\": 1\n}",
		" [1,2] \n":  "[\n  1,\n  2\n]",
		`{"a":1} x`:  `{"a":1} x`,
		"\"string\"": "\"string\"",
	}
	for in, want := range cases {
		if got := prettyJSON(in); got != want {
			t.Errorf("prettyJSON(%q) = %q, want %q", in, got, want)
		}
	}
}
