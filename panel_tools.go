// Panel-only tools: reads that exist only behind the Gameplane API (agent
// status, players, mods, audit log, roles, ...). Each handler names a view
// from the fixed table in internal/panel/views.go, never a path, and reads
// it through reader.ViewReader, which only the per-user panel.Client
// implements. In break-glass mode these tools answer errPerUserOnly.
package main

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/GameplanePanel/gameplane/mcp-server/internal/reader"
)

// errPerUserOnly is returned by a panel-only tool when the server runs in
// break-glass mode.
var errPerUserOnly = errors.New("this tool is available in per-user mode only (set GAMEPLANE_PANEL_URL and GAMEPLANE_MCP_TOKEN): its data exists only behind the Gameplane API")

// panelToolNames lists the panel-only tools in registration order.
var panelToolNames = []string{
	"whoami",
	"list_clusters",
	"list_namespaces",
	"get_server_status",
	"get_server_capabilities",
	"get_server_access",
	"get_effective_template",
	"list_players",
	"list_mods",
	"check_mod_versions",
	"get_server_log_history",
	"list_captures",
	"get_cluster_overview",
	"get_fleet",
	"list_backup_destinations",
	"list_dns_zones",
	"list_audit_events",
	"verify_audit_chain",
	"list_roles",
	"list_users",
	"get_installation",
}

// viewCall is one resolved panel read.
type viewCall struct {
	cluster  string
	view     string
	pathArgs map[string]string
	query    map[string]string
}

// readView runs call against vr.
func readView(ctx context.Context, vr reader.ViewReader, call viewCall) (*mcp.CallToolResult, any, error) {
	ctx = reader.WithTarget(ctx, reader.Target{Cluster: call.cluster})
	text, err := vr.ReadView(ctx, call.view, call.pathArgs, call.query)
	if err != nil {
		return nil, nil, err
	}
	return textResult(text), nil, nil
}

// viewHandler adapts a function that turns tool input into a viewCall. It
// returns errPerUserOnly, before looking at the input, when c cannot read
// panel views (break-glass mode).
func viewHandler[In any](c reader.Reader, build func(In) (viewCall, error)) mcp.ToolHandlerFor[In, any] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
		vr, ok := c.(reader.ViewReader)
		if !ok {
			return nil, nil, errPerUserOnly
		}
		call, err := build(in)
		if err != nil {
			return nil, nil, err
		}
		return readView(ctx, vr, call)
	}
}

// --- inputs ---

type clusterInput struct {
	Cluster string `json:"cluster,omitempty" jsonschema:"Optional registered cluster ID. Empty: the local cluster."`
}

type noInput struct{}

type serverInput struct {
	Cluster   string `json:"cluster,omitempty" jsonschema:"Optional registered cluster ID. Empty: the local cluster."`
	Name      string `json:"name" jsonschema:"GameServer name."`
	Namespace string `json:"namespace,omitempty" jsonschema:"Optional namespace of the server. Empty: the panel's default games namespace."`
}

type playersInput struct {
	Cluster   string `json:"cluster,omitempty" jsonschema:"Optional registered cluster ID. Empty: the local cluster."`
	Name      string `json:"name" jsonschema:"GameServer name."`
	Namespace string `json:"namespace,omitempty" jsonschema:"Optional namespace of the server. Empty: the panel's default games namespace."`
	List      string `json:"list,omitempty" jsonschema:"Which list: online (default), banned, operators or whitelist."`
}

type logHistoryInput struct {
	Cluster   string `json:"cluster,omitempty" jsonschema:"Optional registered cluster ID. Empty: the local cluster."`
	Name      string `json:"name" jsonschema:"GameServer name."`
	Namespace string `json:"namespace,omitempty" jsonschema:"Optional namespace of the server. Empty: the panel's default games namespace."`
	Source    string `json:"source,omitempty" jsonschema:"game (default): the game's own log history kept by the agent. pod: the server pod's container log history."`
	Before    string `json:"before,omitempty" jsonschema:"Optional paging cursor: the before value returned with the previous page. Empty: the newest page."`
}

type clusterOverviewInput struct {
	Cluster string `json:"cluster,omitempty" jsonschema:"Optional registered cluster ID. Empty: the local cluster."`
	Part    string `json:"part,omitempty" jsonschema:"view (default): the cluster page summary. info: version and platform details. stats: resource usage."`
}

type fleetInput struct {
	Cluster   string `json:"cluster,omitempty" jsonschema:"Optional registered cluster ID. Empty: every cluster you may read."`
	Part      string `json:"part,omitempty" jsonschema:"inventory (default): each cluster's nodes, health and capacity. placements: the templates available per cluster and namespace."`
	Namespace string `json:"namespace,omitempty" jsonschema:"Optional namespace filter, placements only."`
	Limit     int    `json:"limit,omitempty" jsonschema:"Optional maximum number of items."`
}

type destinationsInput struct {
	Cluster   string `json:"cluster,omitempty" jsonschema:"Optional registered cluster ID. Empty: the local cluster."`
	Namespace string `json:"namespace,omitempty" jsonschema:"Optional namespace. Empty: the panel's default games namespace."`
	Name      string `json:"name,omitempty" jsonschema:"Optional destination name. Empty lists all; set returns that one destination."`
}

type dnsZonesInput struct {
	Cluster string `json:"cluster,omitempty" jsonschema:"Optional registered cluster ID. Empty: the local cluster."`
	Zone    string `json:"zone,omitempty" jsonschema:"Optional zone, as its domain (example.com) or its object name (example-com). Empty lists all zones; set returns that zone."`
	Records bool   `json:"records,omitempty" jsonschema:"With zone: return the zone's records instead of the zone."`
}

type auditInput struct {
	Limit  int   `json:"limit,omitempty" jsonschema:"Optional maximum number of entries (the panel applies its own default and cap)."`
	Before int64 `json:"before,omitempty" jsonschema:"Optional entry ID: return entries older than this one, for paging."`
}

type rolesInput struct {
	Permissions bool `json:"permissions,omitempty" jsonschema:"If true, return the permission catalog instead of the roles."`
}

type usersInput struct {
	ID string `json:"id,omitempty" jsonschema:"Optional user ID. Empty lists users; set returns that user's role bindings in every cluster."`
}

// --- registration ---

// registerPanelTools installs every panel-only tool on s, backed by c.
func registerPanelTools(s *mcp.Server, c reader.Reader) {
	const perUser = " Per-user mode only. Read-only."

	mcp.AddTool(s, readOnlyTool("whoami",
		"Show the panel user the MCP token belongs to."+perUser,
	), viewHandler(c, func(noInput) (viewCall, error) { return viewCall{view: "whoami"}, nil }))

	mcp.AddTool(s, readOnlyTool("list_clusters",
		"List the registered clusters you may read, with their IDs for the cluster argument."+perUser,
	), viewHandler(c, func(noInput) (viewCall, error) { return viewCall{view: "clusters"}, nil }))

	mcp.AddTool(s, readOnlyTool("list_namespaces",
		"List the Gameplane namespaces you may read in a cluster."+perUser,
	), viewHandler(c, func(in clusterInput) (viewCall, error) {
		return viewCall{cluster: in.Cluster, view: "namespaces"}, nil
	}))

	serverTool := func(name, view, description string) {
		mcp.AddTool(s, readOnlyTool(name, description+perUser), viewHandler(c, func(in serverInput) (viewCall, error) {
			return serverCall(in.Cluster, view, in.Name, in.Namespace, nil), nil
		}))
	}
	serverTool("get_server_status", "server_status",
		"Live status of a game server as its agent reports it (state and the module's status metrics). The agent may query the game over RCON to answer.")
	serverTool("get_server_capabilities", "server_capabilities",
		"Network capture support for a game server: the transports it can use and the capture limits.")
	serverTool("get_server_access", "server_access",
		"Your own permissions on a game server and the cluster and namespace it lives in.")
	serverTool("get_effective_template", "server_template",
		"The GameTemplate a game server is actually running, which can differ from the catalog during a rollout.")
	serverTool("list_mods", "mods",
		"Mods or plugins installed on a game server, as its agent reports them.")
	serverTool("check_mod_versions", "mod_versions",
		"For each managed mod on a game server, whether its registry offers a newer version. Reads the registries; installs nothing.")
	serverTool("list_captures", "captures",
		"Network captures recorded for a game server: metadata only, never the capture files. The panel records each read in its audit log.")

	mcp.AddTool(s, readOnlyTool("list_players",
		"Players of a game server: online now (default), banned, operators or whitelist."+perUser,
	), viewHandler(c, func(in playersInput) (viewCall, error) {
		view, err := pick("list", in.List, map[string]string{
			"": "players", "online": "players", "banned": "players_banned",
			"operators": "players_operators", "whitelist": "players_whitelist",
		})
		if err != nil {
			return viewCall{}, err
		}
		return serverCall(in.Cluster, view, in.Name, in.Namespace, nil), nil
	}))

	mcp.AddTool(s, readOnlyTool("get_server_log_history",
		"Older log lines of a game server, a page at a time: the game's own log history (source=game) or the pod's container log history (source=pod). Page back with the returned before cursor."+perUser,
	), viewHandler(c, func(in logHistoryInput) (viewCall, error) {
		q := map[string]string{"before": in.Before}
		switch in.Source {
		case "", "game":
			return serverCall(in.Cluster, "game_log_history", in.Name, in.Namespace, q), nil
		case "pod":
			return serverCall(in.Cluster, "pod_log_history", in.Name, in.Namespace, q), nil
		}
		return viewCall{}, fmt.Errorf("source must be game or pod (got %q)", in.Source)
	}))

	mcp.AddTool(s, readOnlyTool("get_cluster_overview",
		"Cluster summary: nodes with their status and usage (default), Kubernetes and Gameplane versions, or capacity stats."+perUser,
	), viewHandler(c, func(in clusterOverviewInput) (viewCall, error) {
		view, err := pick("part", in.Part, map[string]string{
			"": "cluster", "view": "cluster", "info": "cluster_info", "stats": "cluster_stats",
		})
		if err != nil {
			return viewCall{}, err
		}
		return viewCall{cluster: in.Cluster, view: view}, nil
	}))

	mcp.AddTool(s, readOnlyTool("get_fleet",
		"Cross-cluster fleet view: each cluster's nodes and capacity (inventory, default; needs cluster-wide inventory grants) or the templates available per cluster and namespace (placements)."+perUser,
	), viewHandler(c, func(in fleetInput) (viewCall, error) {
		view, err := pick("part", in.Part, map[string]string{
			"": "fleet_inventory", "inventory": "fleet_inventory", "placements": "fleet_placements",
		})
		if err != nil {
			return viewCall{}, err
		}
		if view == "fleet_inventory" && in.Namespace != "" {
			return viewCall{}, errors.New("namespace applies to part=placements only")
		}
		return viewCall{cluster: in.Cluster, view: view, query: map[string]string{
			"namespace": in.Namespace, "limit": positive(int64(in.Limit)),
		}}, nil
	}))

	mcp.AddTool(s, readOnlyTool("list_backup_destinations",
		"Backup destinations (where backups are stored), or one destination by name. Credentials are never included."+perUser,
	), viewHandler(c, func(in destinationsInput) (viewCall, error) {
		q := map[string]string{"namespace": in.Namespace}
		if in.Name == "" {
			return viewCall{cluster: in.Cluster, view: "backup_destinations", query: q}, nil
		}
		return viewCall{cluster: in.Cluster, view: "backup_destination", pathArgs: map[string]string{"name": in.Name}, query: q}, nil
	}))

	mcp.AddTool(s, readOnlyTool("list_dns_zones",
		"DNS zones managed by the panel, one zone by name, or a zone's records."+perUser,
	), viewHandler(c, func(in dnsZonesInput) (viewCall, error) {
		zone := zoneObjectName(in.Zone)
		switch {
		case zone == "" && in.Records:
			return viewCall{}, errors.New("records needs zone")
		case zone == "":
			return viewCall{cluster: in.Cluster, view: "dns_zones"}, nil
		case in.Records:
			return viewCall{cluster: in.Cluster, view: "dns_records", pathArgs: map[string]string{"name": zone}}, nil
		}
		return viewCall{cluster: in.Cluster, view: "dns_zone", pathArgs: map[string]string{"name": zone}}, nil
	}))

	mcp.AddTool(s, readOnlyTool("list_audit_events",
		"Recent entries of the panel's audit log, newest first. Needs audit permission (administrators)."+perUser,
	), viewHandler(c, func(in auditInput) (viewCall, error) {
		return viewCall{view: "audit", query: map[string]string{
			"limit": positive(int64(in.Limit)), "before": positive(in.Before),
		}}, nil
	}))

	mcp.AddTool(s, readOnlyTool("verify_audit_chain",
		"Check the audit log's tamper-evident hash chain and report whether it is intact. Needs audit permission (administrators)."+perUser,
	), viewHandler(c, func(noInput) (viewCall, error) { return viewCall{view: "audit_verify"}, nil }))

	mcp.AddTool(s, readOnlyTool("list_roles",
		"Panel roles with their permissions, or the full permission catalog."+perUser,
	), viewHandler(c, func(in rolesInput) (viewCall, error) {
		if in.Permissions {
			return viewCall{view: "permissions"}, nil
		}
		return viewCall{view: "roles"}, nil
	}))

	mcp.AddTool(s, readOnlyTool("list_users",
		"Panel users, or one user's role bindings by user ID. Needs user management permission (administrators)."+perUser,
	), viewHandler(c, func(in usersInput) (viewCall, error) {
		if in.ID == "" {
			return viewCall{view: "users"}, nil
		}
		if _, err := strconv.ParseInt(in.ID, 10, 64); err != nil {
			return viewCall{}, fmt.Errorf("id must be a numeric user ID (got %q)", in.ID)
		}
		return viewCall{view: "user_bindings", pathArgs: map[string]string{"id": in.ID}}, nil
	}))

	mcp.AddTool(s, readOnlyTool("get_installation",
		"Panel installation details: version, standalone or local cluster, and instance name."+perUser,
	), viewHandler(c, func(noInput) (viewCall, error) { return viewCall{view: "installation"}, nil }))
}

// serverCall builds a view call for a /servers/{name}/... route.
func serverCall(cluster, view, name, namespace string, query map[string]string) viewCall {
	q := map[string]string{"namespace": namespace}
	for k, v := range query {
		q[k] = v
	}
	return viewCall{cluster: cluster, view: view, pathArgs: map[string]string{"name": name}, query: q}
}

// zoneObjectName turns a DNS zone into the DNSZone object name the API's
// /dns/zones/{name} routes take: lower case, no trailing dot, dots as dashes
// (example.com. becomes example-com). An object name passes through.
func zoneObjectName(zone string) string {
	z := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(zone)), ".")
	return strings.ReplaceAll(z, ".", "-")
}

// pick maps an enum argument onto a view name.
func pick(arg, value string, choices map[string]string) (string, error) {
	if v, ok := choices[value]; ok {
		return v, nil
	}
	names := make([]string, 0, len(choices))
	for k := range choices {
		if k != "" {
			names = append(names, k)
		}
	}
	sort.Strings(names)
	return "", fmt.Errorf("unsupported %s %q; use one of %s", arg, value, strings.Join(names, ", "))
}

// positive formats n for a query string, or returns "" when n is not set.
func positive(n int64) string {
	if n <= 0 {
		return ""
	}
	return strconv.FormatInt(n, 10)
}
