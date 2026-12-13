package panel

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
)

// view is one fixed, read-only Gameplane API route that the panel-only MCP
// tools may read. The table below is the complete list: a tool names a view,
// never a path, so no tool can reach a route that is not written here.
type view struct {
	// path is the route, with {name} style placeholders for path arguments.
	path string
	// query lists the query keys the view forwards. Any other key is refused.
	query []string
}

// views maps a view name to its route. Every route is a GET in the Gameplane
// API that changes no panel or cluster state and returns no secret (the API
// may still audit the read, and status and player reads may query the game
// over RCON). Routes that write on read (server files can start a pod; the
// modpack read adopts legacy servers), stream (the events feed, websockets),
// download archives or return credentials are deliberately absent.
var views = map[string]view{
	"whoami":     {path: "/users/me"},
	"clusters":   {path: "/clusters"},
	"namespaces": {path: "/namespaces"},

	"server_status":       {path: "/servers/{name}/status", query: []string{"namespace"}},
	"server_capabilities": {path: "/servers/{name}/capabilities", query: []string{"namespace"}},
	"server_access":       {path: "/servers/{name}/access", query: []string{"namespace"}},
	"server_template":     {path: "/servers/{name}/template", query: []string{"namespace"}},
	"players":             {path: "/servers/{name}/players", query: []string{"namespace"}},
	"players_banned":      {path: "/servers/{name}/players/banned", query: []string{"namespace"}},
	"players_operators":   {path: "/servers/{name}/players/operators", query: []string{"namespace"}},
	"players_whitelist":   {path: "/servers/{name}/players/whitelist", query: []string{"namespace"}},
	"mods":                {path: "/servers/{name}/mods", query: []string{"namespace"}},
	"mod_versions":        {path: "/servers/{name}/mods/updates", query: []string{"namespace"}},
	"game_log_history":    {path: "/servers/{name}/logs/history", query: []string{"namespace", "before"}},
	"pod_log_history":     {path: "/servers/{name}/logs/pod/history", query: []string{"namespace", "before"}},
	"captures":            {path: "/servers/{name}:captures", query: []string{"namespace"}},

	"cluster":          {path: "/cluster"},
	"cluster_info":     {path: "/cluster/info"},
	"cluster_stats":    {path: "/cluster/stats"},
	"fleet_inventory":  {path: "/fleet/inventory", query: []string{"namespace", "limit"}},
	"fleet_placements": {path: "/fleet/placements", query: []string{"namespace", "limit"}},

	"backup_destinations": {path: "/backup-destinations", query: []string{"namespace"}},
	"backup_destination":  {path: "/backup-destinations/{name}", query: []string{"namespace"}},
	"dns_zones":           {path: "/dns/zones"},
	"dns_zone":            {path: "/dns/zones/{name}"},
	"dns_records":         {path: "/dns/zones/{name}/records"},

	"audit":         {path: "/admin/audit", query: []string{"limit", "before"}},
	"audit_verify":  {path: "/admin/audit/verify"},
	"roles":         {path: "/roles"},
	"permissions":   {path: "/roles/permissions"},
	"users":         {path: "/users"},
	"user_bindings": {path: "/users/{id}/bindings"},
	"installation":  {path: "/admin/installation"},
}

const maxQueryValueBytes = 2048

// pathArgRe bounds a path argument to one segment: Kubernetes names, DNS zone
// names and numeric user IDs all fit, and no value can add a segment, a query
// or a ":action" suffix.
var pathArgRe = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9._-]{0,252})?$`)

var placeholderRe = regexp.MustCompile(`\{([a-z]+)\}`)

// ViewNames returns every view name, sorted.
func ViewNames() []string {
	names := make([]string, 0, len(views))
	for n := range views {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// ReadView reads one fixed panel route by view name and returns the response
// body, pretty-printed when it is JSON. pathArgs fills the route's
// placeholders; query holds the optional query values the view accepts, and
// empty values are dropped. The cluster in the context is added as usual.
func (c *Client) ReadView(ctx context.Context, name string, pathArgs, query map[string]string) (string, error) {
	path, q, err := resolveView(name, pathArgs, query)
	if err != nil {
		return "", err
	}
	var body string
	if err := c.get(ctx, path, q, &body); err != nil {
		return "", err
	}
	return prettyJSON(body), nil
}

// resolveView builds the request path and query for a view, validating every
// argument against the view's declaration.
func resolveView(name string, pathArgs, query map[string]string) (string, url.Values, error) {
	v, ok := views[name]
	if !ok {
		return "", nil, fmt.Errorf("unknown panel view %q", name)
	}
	var argErr error
	used := map[string]bool{}
	path := placeholderRe.ReplaceAllStringFunc(v.path, func(m string) string {
		key := m[1 : len(m)-1]
		used[key] = true
		val := strings.TrimSpace(pathArgs[key])
		if val == "" {
			if argErr == nil {
				argErr = fmt.Errorf("%s is required", key)
			}
			return m
		}
		if !pathArgRe.MatchString(val) {
			if argErr == nil {
				argErr = fmt.Errorf("invalid %s %q: letters, digits, '.', '_' and '-' only", key, val)
			}
			return m
		}
		return url.PathEscape(val)
	})
	if argErr != nil {
		return "", nil, argErr
	}
	for key, val := range pathArgs {
		if !used[key] && strings.TrimSpace(val) != "" {
			return "", nil, fmt.Errorf("panel view %q takes no %s", name, key)
		}
	}

	q := url.Values{}
	for key, val := range query {
		val = strings.TrimSpace(val)
		if val == "" {
			continue
		}
		if !contains(v.query, key) {
			return "", nil, fmt.Errorf("panel view %q takes no %s", name, key)
		}
		if len(val) > maxQueryValueBytes {
			return "", nil, fmt.Errorf("%s is longer than %d bytes", key, maxQueryValueBytes)
		}
		q.Set(key, val)
	}
	return path, q, nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// prettyJSON indents body when it is a JSON document and returns it as is
// otherwise (plain-text log history, for example).
func prettyJSON(body string) string {
	trimmed := strings.TrimSpace(body)
	if trimmed == "" || !json.Valid([]byte(trimmed)) {
		return body
	}
	// json.Indent keeps numbers and key order exactly as the API sent them.
	var out bytes.Buffer
	if err := json.Indent(&out, []byte(trimmed), "", "  "); err != nil {
		return body
	}
	return out.String()
}
