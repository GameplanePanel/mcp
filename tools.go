// Tool registration for the Gameplane MCP server. Every tool here is
// List/Get-shaped (or, for propose_fix, pure text generation) — see the
// package doc comment in main.go for why that's a hard invariant, not a
// convention: every handler below takes a reader.Reader (internal/reader),
// whose implementations (the break-glass *kube.Client and the per-user
// *panel.Client) expose only List/Get-shaped methods, so there is no mutating
// call these handlers could make even if they tried. readOnlyTool() below is the one place a
// tool gets built, so there's a single spot to audit.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/labels"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/GameplanePanel/gameplane/mcp-server/internal/reader"
)

// maxListEvents is the maximum number of events to include in list responses.
const maxListEvents = 100

// registeredToolNames lists every tool this server installs, in
// registration order. main_test.go uses it to assert the read-only
// invariant (no name/description implying a mutating verb) without needing
// a live server round-trip for that specific check.
var registeredToolNames = append([]string{
	"list_gameplane_resources",
	"get_gameplane_resource",
	"list_pods",
	"get_pod",
	"list_events",
	"get_pod_logs",
	"propose_fix",
}, panelToolNames...)

// readOnlyTool builds a *mcp.Tool with ReadOnlyHint set, so any MCP client
// sees the read-only guarantee in the tool's own advertised annotations, not
// just in this server's implementation.
func readOnlyTool(name, description string) *mcp.Tool {
	destructive := false
	openWorld := false
	return &mcp.Tool{
		Name:        name,
		Description: description,
		Annotations: &mcp.ToolAnnotations{
			ReadOnlyHint:    true,
			DestructiveHint: &destructive,
			IdempotentHint:  true,
			OpenWorldHint:   &openWorld,
		},
	}
}

// registerTools installs every tool on s, backed by c.
func registerTools(s *mcp.Server, c reader.Reader) {
	mcp.AddTool(s, readOnlyTool(
		"list_gameplane_resources",
		"List objects of one Gameplane CRD kind (GameServer, GameTemplate, Backup, "+
			"BackupSchedule, Restore, Module, or ModuleSource). Read-only: get/list/watch "+
			"only, never create/update/delete.",
	), listResourcesHandler(c))

	mcp.AddTool(s, readOnlyTool(
		"get_gameplane_resource",
		"Fetch a single Gameplane CRD object by kind, namespace, and name. Read-only.",
	), getResourceHandler(c))

	mcp.AddTool(s, readOnlyTool(
		"list_pods",
		"List core Pods in a namespace (or all namespaces), optionally filtered by a "+
			"label selector. Read-only.",
	), listPodsHandler(c))

	mcp.AddTool(s, readOnlyTool(
		"get_pod",
		"Fetch a single Pod's spec and status by namespace and name. Read-only.",
	), getPodHandler(c))

	mcp.AddTool(s, readOnlyTool(
		"list_events",
		"List core Events in a namespace (or all namespaces), optionally filtered by a "+
			"field selector (e.g. \"involvedObject.name=my-server\") or label selector. Read-only.",
	), listEventsHandler(c))

	mcp.AddTool(s, readOnlyTool(
		"get_pod_logs",
		"Fetch a bounded tail of a Pod's container logs. Read-only: this only streams "+
			"existing log output, it never execs into or modifies the pod.",
	), getPodLogsHandler(c))

	mcp.AddTool(s, readOnlyTool(
		"propose_fix",
		"Given a resource reference and a symptom description, return SUGGESTED YAML "+
			"and/or kubectl commands as plain text for a human operator to review. This "+
			"tool never applies anything itself — it only reads cluster state (best "+
			"effort) to ground its suggestion and returns text.",
	), proposeFixHandler(c))

	registerPanelTools(s, c)
}

// --- list_gameplane_resources ---

type listResourcesInput struct {
	Cluster       string `json:"cluster,omitempty" jsonschema:"Optional registered cluster ID. Per-user mode only. Empty: lists cover every cluster you may read (each item is annotated gameplane.local/cluster); gets use the local cluster."`
	Kind          string `json:"kind" jsonschema:"Gameplane CRD kind to list: GameServer, GameTemplate, Backup, BackupSchedule, Restore, Module, or ModuleSource."`
	Namespace     string `json:"namespace,omitempty" jsonschema:"Namespace to list within. Ignored for cluster-scoped kinds (GameTemplate, Module, ModuleSource). Empty lists across all namespaces for namespaced kinds."`
	LabelSelector string `json:"labelSelector,omitempty" jsonschema:"Optional Kubernetes label selector. Most Gameplane CRD objects carry no labels; Backups created by a BackupSchedule are the exception, e.g. 'gameplane.local/backup-schedule=nightly'."`
}

func listResourcesHandler(c reader.Reader) mcp.ToolHandlerFor[listResourcesInput, any] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in listResourcesInput) (*mcp.CallToolResult, any, error) {
		ctx = reader.WithTarget(ctx, reader.Target{Cluster: in.Cluster})
		list, err := c.ListCRD(ctx, in.Kind, in.Namespace, in.LabelSelector)
		if err != nil {
			return nil, nil, err
		}
		if n := len(list.Items); n > reader.MaxListItems {
			list.Items = list.Items[:reader.MaxListItems]
			list.SetResourceVersion(truncatedListNotice(n, list.GetResourceVersion()))
			// A paging token from a break-glass List is of no use to the caller.
			list.SetContinue("")
			list.SetRemainingItemCount(nil)
		}
		return renderJSON(in.Kind+" list", list)
	}
}

// truncatedListNotice is the resource version of a list cut to
// reader.MaxListItems. n is the number of items read (with break-glass paging
// the server may hold more); a reader's merged-list notice in rv is kept.
func truncatedListNotice(n int, rv string) string {
	notice := fmt.Sprintf("truncated (showing the first %d of %d items read; narrow with cluster, namespace or labelSelector)", reader.MaxListItems, n)
	if reader.IsListNotice(rv) {
		notice += reader.NoticeSeparator + rv
	}
	return notice
}

// --- get_gameplane_resource ---

type getResourceInput struct {
	Cluster   string `json:"cluster,omitempty" jsonschema:"Optional registered cluster ID. Per-user mode only. Empty: lists cover every cluster you may read (each item is annotated gameplane.local/cluster); gets use the local cluster."`
	Kind      string `json:"kind" jsonschema:"Gameplane CRD kind: GameServer, GameTemplate, Backup, BackupSchedule, Restore, Module, or ModuleSource."`
	Namespace string `json:"namespace,omitempty" jsonschema:"Namespace containing the object. Required for namespaced kinds (GameServer, Backup, BackupSchedule, Restore); ignored for cluster-scoped kinds."`
	Name      string `json:"name" jsonschema:"Object name."`
}

func getResourceHandler(c reader.Reader) mcp.ToolHandlerFor[getResourceInput, any] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in getResourceInput) (*mcp.CallToolResult, any, error) {
		ctx = reader.WithTarget(ctx, reader.Target{Cluster: in.Cluster})
		obj, err := c.GetCRD(ctx, in.Kind, in.Namespace, in.Name)
		if err != nil {
			return nil, nil, err
		}
		return renderJSON(fmt.Sprintf("%s %s/%s", in.Kind, in.Namespace, in.Name), obj)
	}
}

// --- list_pods ---

type listPodsInput struct {
	Cluster       string `json:"cluster,omitempty" jsonschema:"Optional registered cluster ID. Per-user mode only. Empty: lists cover every cluster you may read (each item is annotated gameplane.local/cluster); gets use the local cluster."`
	Server        string `json:"server,omitempty" jsonschema:"Optional GameServer name. Per-user mode uses it to read that server's pods, events and logs; required by get_pod_logs in per-user mode for game server pods."`
	Namespace     string `json:"namespace,omitempty" jsonschema:"Namespace to list within. Empty lists across all namespaces."`
	LabelSelector string `json:"labelSelector,omitempty" jsonschema:"Optional Kubernetes label selector, e.g. 'app.kubernetes.io/instance=my-server' to match a GameServer's pod."`
}

func listPodsHandler(c reader.Reader) mcp.ToolHandlerFor[listPodsInput, any] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in listPodsInput) (*mcp.CallToolResult, any, error) {
		ctx = reader.WithTarget(ctx, reader.Target{Cluster: in.Cluster, Server: in.Server})
		list, err := c.ListPods(ctx, in.Namespace, in.LabelSelector)
		if err != nil {
			return nil, nil, err
		}
		if n := len(list.Items); n > reader.MaxListItems {
			list.Items = list.Items[:reader.MaxListItems]
			list.ResourceVersion = truncatedListNotice(n, list.ResourceVersion)
			list.Continue = ""
			list.RemainingItemCount = nil
		}
		return renderJSON("pod list", list)
	}
}

// --- get_pod ---

type getPodInput struct {
	Cluster   string `json:"cluster,omitempty" jsonschema:"Optional registered cluster ID. Per-user mode only. Empty: lists cover every cluster you may read (each item is annotated gameplane.local/cluster); gets use the local cluster."`
	Namespace string `json:"namespace" jsonschema:"Namespace containing the pod."`
	Name      string `json:"name" jsonschema:"Pod name."`
}

func getPodHandler(c reader.Reader) mcp.ToolHandlerFor[getPodInput, any] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in getPodInput) (*mcp.CallToolResult, any, error) {
		ctx = reader.WithTarget(ctx, reader.Target{Cluster: in.Cluster})
		pod, err := c.GetPod(ctx, in.Namespace, in.Name)
		if err != nil {
			return nil, nil, err
		}
		return renderJSON(fmt.Sprintf("pod %s/%s", in.Namespace, in.Name), pod)
	}
}

// --- list_events ---

type listEventsInput struct {
	Cluster       string `json:"cluster,omitempty" jsonschema:"Optional registered cluster ID. Per-user mode only. Empty: lists cover every cluster you may read (each item is annotated gameplane.local/cluster); gets use the local cluster."`
	Server        string `json:"server,omitempty" jsonschema:"Optional GameServer name. Per-user mode uses it to read that server's pods, events and logs; required by get_pod_logs in per-user mode for game server pods."`
	Namespace     string `json:"namespace,omitempty" jsonschema:"Namespace to list within. Empty lists across all namespaces."`
	FieldSelector string `json:"fieldSelector,omitempty" jsonschema:"Optional field selector, e.g. 'involvedObject.name=my-server,involvedObject.kind=GameServer'. Per-user mode refuses it together with server."`
	LabelSelector string `json:"labelSelector,omitempty" jsonschema:"Optional label selector."`
}

func listEventsHandler(c reader.Reader) mcp.ToolHandlerFor[listEventsInput, any] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in listEventsInput) (*mcp.CallToolResult, any, error) {
		ctx = reader.WithTarget(ctx, reader.Target{Cluster: in.Cluster, Server: in.Server})
		list, err := c.ListEvents(ctx, in.Namespace, in.FieldSelector)
		if err != nil {
			return nil, nil, err
		}
		if in.LabelSelector != "" {
			list, err = filterEventsByLabel(list, in.LabelSelector)
			if err != nil {
				return nil, nil, err
			}
		}

		// Sort events by lastTimestamp (newest first) and bound to 100 events
		truncated := boundAndSortEvents(list)

		return renderJSON("event list", truncated)
	}
}

// filterEventsByLabel is a client-side fallback: corev1.Event doesn't carry
// its involved object's labels, and the API server's LabelSelector on
// /events only matches the Event object's own (rarely-set) labels. Filtering
// here on the Event's own labels keeps the behavior honest about what
// labelSelector actually matches, without pretending to filter by the
// involved object's labels.
func filterEventsByLabel(list *corev1.EventList, selector string) (*corev1.EventList, error) {
	sel, err := labels.Parse(selector)
	if err != nil {
		return nil, fmt.Errorf("parse label selector %q: %w", selector, err)
	}
	filtered := make([]corev1.Event, 0, len(list.Items))
	for _, ev := range list.Items {
		if sel.Matches(labels.Set(ev.Labels)) {
			filtered = append(filtered, ev)
		}
	}
	out := list.DeepCopy()
	out.Items = filtered
	return out, nil
}

// boundAndSortEvents sorts events by lastTimestamp (newest first) and
// bounds the list to maxListEvents. If the list is truncated, it mutates
// the list metadata to include a truncation notice in the resourceVersion
// field, since MCP text responses don't have a structured place for metadata.
// An existing reader notice (reader.IsListNotice) is kept after the truncation
// notice, and stays as it is on a list that is not truncated here.
// Returns a DeepCopy to avoid mutating the input.
func boundAndSortEvents(list *corev1.EventList) *corev1.EventList {
	out := list.DeepCopy()

	// Sort newest first by lastTimestamp, falling back to eventTime, then
	// creationTimestamp, for events that never set lastTimestamp.
	sort.SliceStable(out.Items, func(i, j int) bool {
		return eventTime(&out.Items[i]).After(eventTime(&out.Items[j]))
	})

	// Bound to maxListEvents and set truncation notice if needed
	if len(out.Items) > maxListEvents {
		out.Items = out.Items[:maxListEvents]
		notice := fmt.Sprintf("truncated (showing newest %d of %d events)", maxListEvents, len(list.Items))
		if reader.IsListNotice(list.ResourceVersion) {
			notice += reader.NoticeSeparator + list.ResourceVersion
		}
		out.ResourceVersion = notice
	}

	return out
}

// eventTime returns the most meaningful timestamp for an event.
func eventTime(e *corev1.Event) time.Time {
	if !e.LastTimestamp.IsZero() {
		return e.LastTimestamp.Time
	}
	if !e.EventTime.IsZero() {
		return e.EventTime.Time
	}
	return e.CreationTimestamp.Time
}

// --- get_pod_logs ---

type getPodLogsInput struct {
	Cluster   string `json:"cluster,omitempty" jsonschema:"Optional registered cluster ID. Per-user mode only. Empty: lists cover every cluster you may read (each item is annotated gameplane.local/cluster); gets use the local cluster."`
	Server    string `json:"server,omitempty" jsonschema:"Optional GameServer name. Per-user mode uses it to read that server's pods, events and logs; required by get_pod_logs in per-user mode for game server pods."`
	Namespace string `json:"namespace" jsonschema:"Namespace containing the pod."`
	Pod       string `json:"pod" jsonschema:"Pod name."`
	Container string `json:"container,omitempty" jsonschema:"Container name. Required if the pod has more than one container."`
	TailLines int64  `json:"tailLines,omitempty" jsonschema:"Number of lines to return from the end of the log, capped at 5000. Defaults to 200."`
	Previous  bool   `json:"previous,omitempty" jsonschema:"If true, fetch logs from the previous (crashed) instance of the container instead of the current one."`
}

func getPodLogsHandler(c reader.Reader) mcp.ToolHandlerFor[getPodLogsInput, any] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in getPodLogsInput) (*mcp.CallToolResult, any, error) {
		ctx = reader.WithTarget(ctx, reader.Target{Cluster: in.Cluster, Server: in.Server})
		logs, err := c.PodLogs(ctx, in.Namespace, in.Pod, in.Container, in.TailLines, in.Previous)
		if err != nil {
			return nil, nil, err
		}
		return textResult(logs), nil, nil
	}
}

// --- propose_fix ---

type proposeFixInput struct {
	Cluster   string `json:"cluster,omitempty" jsonschema:"Optional registered cluster ID. Per-user mode only. Empty: lists cover every cluster you may read (each item is annotated gameplane.local/cluster); gets use the local cluster."`
	Kind      string `json:"kind,omitempty" jsonschema:"Optional: the Gameplane CRD kind the symptom concerns (GameServer, Backup, BackupSchedule, Restore, GameTemplate, Module, ModuleSource), or 'Pod'."`
	Namespace string `json:"namespace,omitempty" jsonschema:"Optional: namespace of the resource the symptom concerns."`
	Name      string `json:"name,omitempty" jsonschema:"Optional: name of the resource the symptom concerns."`
	Symptom   string `json:"symptom" jsonschema:"Required. Free-text description of the observed problem, e.g. 'GameServer stuck in Pending for 10 minutes' or 'CrashLoopBackOff on the agent container'."`
}

func proposeFixHandler(c reader.Reader) mcp.ToolHandlerFor[proposeFixInput, any] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in proposeFixInput) (*mcp.CallToolResult, any, error) {
		ctx = reader.WithTarget(ctx, reader.Target{Cluster: in.Cluster})
		text := buildFixSuggestion(ctx, c, in)
		return textResult(text), nil, nil
	}
}

// --- shared helpers ---

// renderJSON drops managedFields from v and returns it as indented JSON text.
// what names the object in error messages.
func renderJSON(what string, v any) (*mcp.CallToolResult, any, error) {
	stripped, err := stripManagedFields(v)
	if err != nil {
		return nil, nil, fmt.Errorf("strip managedFields from %s: %w", what, err)
	}
	text, err := marshalIndent(stripped)
	if err != nil {
		return nil, nil, fmt.Errorf("marshal %s: %w", what, err)
	}
	return textResult(text), nil, nil
}

func textResult(text string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}
}

func marshalIndent(v any) (string, error) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// stripManagedFields removes metadata.managedFields from an object to reduce
// payload size. It works on any JSON-serializable value by round-tripping
// through map[string]any.
func stripManagedFields(v any) (any, error) {
	// Marshal to JSON, unmarshal to map, strip, return the map
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var m any
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	// Recursively strip managedFields from this object and any nested lists/items
	return stripManagedFieldsRecursive(m), nil
}

// stripManagedFieldsRecursive recursively strips metadata.managedFields from
// any map or slice.
func stripManagedFieldsRecursive(v any) any {
	switch vv := v.(type) {
	case map[string]any:
		// Delete managedFields from metadata
		if meta, ok := vv["metadata"].(map[string]any); ok {
			delete(meta, "managedFields")
		}
		// Recurse into nested items
		if items, ok := vv["items"].([]any); ok {
			for i, item := range items {
				items[i] = stripManagedFieldsRecursive(item)
			}
		}
		return vv
	case []any:
		for i, item := range vv {
			vv[i] = stripManagedFieldsRecursive(item)
		}
		return vv
	default:
		return v
	}
}
