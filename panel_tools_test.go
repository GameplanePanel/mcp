package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/GameplanePanel/gameplane/mcp-server/internal/kube"
	"github.com/GameplanePanel/gameplane/mcp-server/internal/panel"
)

// panelRecorder is a fake Gameplane API that answers every GET with a small
// JSON body naming the path, and records each request.
type panelRecorder struct {
	mu   sync.Mutex
	reqs []*http.Request
}

func (p *panelRecorder) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	p.reqs = append(p.reqs, r.Clone(context.Background()))
	p.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, `{"path":"`+r.URL.Path+`"}`)
}

func (p *panelRecorder) last(t *testing.T) *http.Request {
	t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.reqs) == 0 {
		t.Fatal("no request recorded")
	}
	return p.reqs[len(p.reqs)-1]
}

func (p *panelRecorder) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.reqs)
}

func newPanelSession(t *testing.T) (*mcp.ClientSession, *panelRecorder) {
	t.Helper()
	rec := &panelRecorder{}
	srv := httptest.NewServer(rec)
	t.Cleanup(srv.Close)
	pc, err := panel.New(srv.URL, "gpmcp_test_token", "")
	if err != nil {
		t.Fatalf("panel.New: %v", err)
	}
	return connectInMemory(t, newMCPServer(pc)), rec
}

func callToolError(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) string {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("CallTool(%s): %v", name, err)
	}
	if !res.IsError {
		t.Fatalf("CallTool(%s): want a tool error, got success", name)
	}
	var texts []string
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			texts = append(texts, tc.Text)
		}
	}
	return strings.Join(texts, "\n")
}

// TestPanelToolsHitTheirRoutes calls every panel-only tool against a fake
// API and checks the GET path and query it sends.
func TestPanelToolsHitTheirRoutes(t *testing.T) {
	cs, rec := newPanelSession(t)
	srv := map[string]any{"name": "mc-1", "namespace": "games", "cluster": "edge"}
	with := func(base map[string]any, extra map[string]any) map[string]any {
		out := map[string]any{}
		for k, v := range base {
			out[k] = v
		}
		for k, v := range extra {
			out[k] = v
		}
		return out
	}

	cases := []struct {
		tool  string
		args  map[string]any
		path  string
		query url.Values
	}{
		{"whoami", nil, "/users/me", url.Values{}},
		{"list_clusters", nil, "/clusters", url.Values{}},
		{"list_namespaces", map[string]any{"cluster": "edge"}, "/namespaces", url.Values{"cluster": {"edge"}}},
		{"get_server_status", srv, "/servers/mc-1/status", url.Values{"cluster": {"edge"}, "namespace": {"games"}}},
		{"get_server_capabilities", srv, "/servers/mc-1/capabilities", url.Values{"cluster": {"edge"}, "namespace": {"games"}}},
		{"get_server_access", srv, "/servers/mc-1/access", url.Values{"cluster": {"edge"}, "namespace": {"games"}}},
		{"get_effective_template", srv, "/servers/mc-1/template", url.Values{"cluster": {"edge"}, "namespace": {"games"}}},
		{"list_mods", srv, "/servers/mc-1/mods", url.Values{"cluster": {"edge"}, "namespace": {"games"}}},
		{"check_mod_versions", srv, "/servers/mc-1/mods/updates", url.Values{"cluster": {"edge"}, "namespace": {"games"}}},
		{"get_modpack", srv, "/servers/mc-1/modpack", url.Values{"cluster": {"edge"}, "namespace": {"games"}}},
		{"list_captures", srv, "/servers/mc-1:captures", url.Values{"cluster": {"edge"}, "namespace": {"games"}}},
		{"list_players", map[string]any{"name": "mc-1"}, "/servers/mc-1/players", url.Values{}},
		{"list_players", map[string]any{"name": "mc-1", "list": "online"}, "/servers/mc-1/players", url.Values{}},
		{"list_players", map[string]any{"name": "mc-1", "list": "banned"}, "/servers/mc-1/players/banned", url.Values{}},
		{"list_players", map[string]any{"name": "mc-1", "list": "operators"}, "/servers/mc-1/players/operators", url.Values{}},
		{"list_players", map[string]any{"name": "mc-1", "list": "whitelist"}, "/servers/mc-1/players/whitelist", url.Values{}},
		{"get_server_log_history", map[string]any{"name": "mc-1", "tail": 100, "from": "start"}, "/servers/mc-1/logs/history", url.Values{"tail": {"100"}, "from": {"start"}}},
		{"get_server_log_history", with(srv, map[string]any{"source": "pod", "before": "abc"}), "/servers/mc-1/logs/pod/history", url.Values{"cluster": {"edge"}, "namespace": {"games"}, "before": {"abc"}}},
		{"get_cluster_overview", nil, "/cluster", url.Values{}},
		{"get_cluster_overview", map[string]any{"part": "info", "cluster": "edge"}, "/cluster/info", url.Values{"cluster": {"edge"}}},
		{"get_cluster_overview", map[string]any{"part": "stats"}, "/cluster/stats", url.Values{}},
		{"get_fleet", map[string]any{"namespace": "games", "limit": 5}, "/fleet/inventory", url.Values{"namespace": {"games"}, "limit": {"5"}}},
		{"get_fleet", map[string]any{"part": "placements"}, "/fleet/placements", url.Values{}},
		{"list_backup_destinations", nil, "/backup-destinations", url.Values{}},
		{"list_backup_destinations", map[string]any{"name": "s3-main"}, "/backup-destinations/s3-main", url.Values{}},
		{"list_dns_zones", nil, "/dns/zones", url.Values{}},
		{"list_dns_zones", map[string]any{"zone": "example.org"}, "/dns/zones/example.org", url.Values{}},
		{"list_dns_zones", map[string]any{"zone": "example.org", "records": true}, "/dns/zones/example.org/records", url.Values{}},
		{"list_audit_events", map[string]any{"limit": 20, "before": 900}, "/admin/audit", url.Values{"limit": {"20"}, "before": {"900"}}},
		{"list_audit_events", nil, "/admin/audit", url.Values{}},
		{"verify_audit_chain", nil, "/admin/audit/verify", url.Values{}},
		{"list_roles", nil, "/roles", url.Values{}},
		{"list_roles", map[string]any{"permissions": true}, "/roles/permissions", url.Values{}},
		{"list_users", nil, "/users", url.Values{}},
		{"list_users", map[string]any{"id": "7", "cluster": "edge"}, "/users/7/bindings", url.Values{"cluster": {"edge"}}},
		{"get_installation", nil, "/admin/installation", url.Values{}},
	}

	covered := map[string]bool{}
	for _, tc := range cases {
		covered[tc.tool] = true
		text := callToolText(t, cs, tc.tool, tc.args)
		req := rec.last(t)
		if req.Method != http.MethodGet {
			t.Errorf("%s: method %s, want GET", tc.tool, req.Method)
		}
		if req.URL.Path != tc.path {
			t.Errorf("%s %v: path %q, want %q", tc.tool, tc.args, req.URL.Path, tc.path)
		}
		if got := req.URL.Query(); got.Encode() != tc.query.Encode() {
			t.Errorf("%s %v: query %q, want %q", tc.tool, tc.args, got.Encode(), tc.query.Encode())
		}
		if !strings.Contains(text, `"path": "`+tc.path+`"`) {
			t.Errorf("%s: result %q does not carry the pretty-printed body", tc.tool, text)
		}
	}
	for _, name := range panelToolNames {
		if !covered[name] {
			t.Errorf("panel tool %q has no route case", name)
		}
	}
}

// TestPanelToolsRejectBadArguments checks argument errors come back as tool
// errors without any request reaching the API.
func TestPanelToolsRejectBadArguments(t *testing.T) {
	cs, rec := newPanelSession(t)
	cases := []struct {
		tool string
		args map[string]any
		want string
	}{
		{"get_server_status", map[string]any{"name": "../admin"}, "invalid name"},
		{"list_players", map[string]any{"name": "mc-1", "list": "kick"}, "unsupported list"},
		{"get_server_log_history", map[string]any{"name": "mc-1", "source": "console"}, "source must be game or pod"},
		{"get_server_log_history", map[string]any{"name": "mc-1", "before": "x"}, "before applies to source=pod only"},
		{"get_server_log_history", map[string]any{"name": "mc-1", "source": "pod", "tail": 5}, "from and tail apply to source=game only"},
		{"get_cluster_overview", map[string]any{"part": "nodes"}, "unsupported part"},
		{"get_fleet", map[string]any{"part": "servers"}, "unsupported part"},
		{"list_dns_zones", map[string]any{"records": true}, "records needs zone"},
		{"list_users", map[string]any{"id": "abc"}, "numeric user ID"},
		{"list_users", map[string]any{"cluster": "edge"}, "cluster applies to a user's bindings only"},
	}
	for _, tc := range cases {
		msg := callToolError(t, cs, tc.tool, tc.args)
		if !strings.Contains(msg, tc.want) {
			t.Errorf("%s %v: error %q, want %q", tc.tool, tc.args, msg, tc.want)
		}
	}
	if n := rec.count(); n != 0 {
		t.Errorf("rejected calls sent %d requests, want 0", n)
	}
}

// TestPanelToolsArePerUserOnly checks every panel-only tool refuses in
// break-glass mode instead of reading anything.
func TestPanelToolsArePerUserOnly(t *testing.T) {
	cs := connectInMemory(t, newMCPServer(&kube.Client{}))
	needsName := map[string]bool{
		"get_server_status": true, "get_server_capabilities": true, "get_server_access": true,
		"get_effective_template": true, "list_players": true, "list_mods": true,
		"check_mod_versions": true, "get_modpack": true, "get_server_log_history": true,
		"list_captures": true,
	}
	for _, name := range panelToolNames {
		var args map[string]any
		if needsName[name] {
			args = map[string]any{"name": "mc-1"}
		}
		msg := callToolError(t, cs, name, args)
		if !strings.Contains(msg, "per-user mode only") {
			t.Errorf("%s: error %q, want per-user mode only", name, msg)
		}
	}
}
