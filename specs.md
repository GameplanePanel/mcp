# mcp-server — Specification

> This repository is checked out as the `mcp-server/` submodule of [GameplanePanel/Gameplane](https://github.com/GameplanePanel/Gameplane). Paths such as `docs/`, `operator/`, `api/`, `charts/` and `web/` below refer to that repository.

**Status:** pre-v1 (v0.7.1)  
**Module / package:** `github.com/GameplanePanel/gameplane/mcp-server`

## Purpose

Optional, strictly **read-only** Model Context Protocol (MCP) server that exposes Gameplane state to an AI assistant. It reads 7 of Gameplane's 12 CRDs (not Cluster, NetworkCapture, BackupExport, DNSZone or DNSRecordSet), Pods, Events, and pod logs, in per-user mode also panel data that exists only behind the Gameplane API (agent status, players, mods, log history, cluster and fleet views, backup destinations, DNS zones, audit log, roles, users), and returns suggested fixes as plain text (YAML and/or `kubectl` commands) for a human operator to review and apply. It runs in one of two modes:

- **Per-user** (`GAMEPLANE_PANEL_URL` set): reads through the Gameplane API as the owner of an MCP token, across the clusters that user may read. The process holds no Kubernetes credentials.
- **Break-glass** (no panel URL): reads the local cluster directly with the process's Kubernetes credentials, optionally limited to a namespace allow-list. For administrators; works while the API is down.
- A `GAMEPLANE_MCP_TOKEN` without `GAMEPLANE_PANEL_URL` is a start-up error. `serve` refuses to start rather than fall back to break-glass mode with a token set.

It speaks MCP (JSON-RPC 2.0) over stdio, not a network port.

## Responsibilities

1. **Expose read-only MCP tools** — 28 tools listed below (7 core tools in both modes, 21 panel-only tools in per-user mode), all List/Get-shaped or text-generating.
2. **Guarantee read-only operation** — through layered enforcement (see Key Invariants).
3. **Index 7 of Gameplane's 12 CRDs** — GameServer, GameTemplate, Backup, BackupSchedule, Restore, Module, ModuleSource (not Cluster, NetworkCapture, BackupExport, DNSZone or DNSRecordSet), by name and optional label selector.
4. **Expose core Kubernetes resources** — Pods, Events, and pod logs, scoped to namespace (or all namespaces in the selected scope).
5. **Select the read scope per call** — an optional `cluster` argument (per-user mode) and `server` argument carried to the readers through `reader.Target` in the request context.
6. **Generate fix suggestions** — the `propose_fix` tool matches symptoms against heuristic keyword rules (keywords match anywhere in the text, short ones such as `oom` only as a whole word) and returns suggested diagnostics and remediation steps as plain text.
7. **Support two subcommands** — `idle` (the default, long-lived Deployment process) and `serve` (per-client MCP session over stdio, in either mode).

## Non-goals / boundaries

- **No mutations** — never creates, updates, patches, deletes, or applies anything. Guarded structurally, by RBAC (break-glass) and by the API's token guard (per-user).
- **No HTTP port** — stdio-only transport, no listening socket. The per-user client is an outbound HTTPS client only.
- **No LLM calls** — fix suggestions are deterministic, keyword-matched heuristic text.
- **No config management** — reads Kubernetes objects and API responses as-is; does not validate them, enforce schemas, or trigger reconciliation.
- **No cross-cluster writes or gets** — cross-cluster fan-out applies to lists only.
- For run instructions and Helm values, see `mcp-server/README.md`.

## Directory & package layout

```
mcp-server/
├── main.go                   # Entry point; idle/serve subcommands (serve flags, mode selection); newMCPServer
├── tools.go                  # Tool registration; 7 core handler functions taking reader.Reader; readOnlyTool helper
├── panel_tools.go            # 21 panel-only tools; each names a view and reads it through reader.ViewReader
├── fixadvice.go              # Heuristic advice text; buildFixSuggestion; matchFixRules
├── main_test.go              # Tool-set registration tests; kube client invariant tripwire
├── panel_invariants_test.go  # Panel client invariant tripwire; both clients satisfy reader.Reader
├── panel_tools_test.go       # Panel-only tools: route per tool, argument errors, break-glass refusal
├── deadline_test.go          # Tool-call deadline middleware; event truncation notices
├── list_cap_test.go          # 500-item cap of the two list tools
├── main_serve_test.go        # serve refuses a token without a panel URL
├── security_roundtrip_test.go # GameServer security fields returned unredacted
├── cut_events_test.go        # Cut-events notice kept by list_events
├── list_continue_test.go     # Cut list carries no continue token
├── redact_url_test.go        # Panel URL redaction for logs
├── serve_panel_url_test.go   # serve refuses a bad panel URL
├── fixadvice_test.go         # OOM whole-word match; image pull advice
├── internal/reader/
│   ├── reader.go             # Reader interface (six read methods); ViewReader (ReadView); Target and WithTarget/TargetFrom context helpers
│   └── limits.go             # Limits and notice prefixes shared by both readers; ClampTailLines
├── internal/kube/
│   ├── client.go             # Break-glass Client; namespace allow-list (WithNamespaces, ParseNamespaces); List/Get methods; CRDKinds registry
│   ├── log_tail.go           # Ring buffer that keeps the newest 256 KiB of a pod log
│   ├── allowlist_test.go     # Allow-list and cluster-rejection tests (fake clientsets)
│   ├── client_test.go        # Fake client tests
│   ├── list_limit_test.go    # List limit of 501 for pods and CRDs, none for events
│   ├── log_tail_test.go      # Newest bytes kept, bounded buffer, stream errors
│   ├── log_tail_rune_test.go # Cut log starts on a rune boundary
│   ├── paging_error_test.go  # Error on a later page returned
│   └── paging_test.go        # Continue tokens followed
├── internal/panel/
│   ├── client.go             # Per-user Client; New; single GET request helper (get); APIError
│   ├── crd.go                # Kind→path table; CRD list (per namespace, GameServer fallback) and get
│   ├── selector.go           # Label selector parsing and client-side filtering
│   ├── pods.go               # Pod list and get
│   ├── events.go             # Event list; /servers/{name}/events row conversion
│   ├── logs.go               # Pod logs (server route, system-logs routes); 256 KiB newest-bytes bound
│   ├── fanout.go             # Cross-cluster fan-out for list calls; cluster annotation
│   ├── notices.go            # Notices on merged lists: unavailable clusters, skipped namespaces, cut events
│   ├── views.go              # Fixed view table (name → GET route + allowed query keys); ReadView; argument validation
│   ├── client_test.go        # httptest-based path, header, error and conversion tests
│   ├── fanout_test.go        # Fan-out merge, unavailable and skipped-cluster tests
│   ├── skip_namespace_test.go # Forbidden namespaces skipped and named
│   ├── crd_selector_test.go  # labelSelector applied to CRD lists
│   ├── server_selector_test.go # Selectors with a server target
│   ├── cut_events_test.go    # Notice for events the API cut
│   ├── missing_source_test.go # Missing ModuleSource is a 404
│   ├── hardening_test.go     # Redirects not followed; log trimming
│   ├── deadline_test.go      # Cancelled fan-out error; previous logs refused for system pods
│   ├── views_test.go         # Pinned view table, excluded routes, ReadView path/query/validation
│   └── source_test.go        # Source tripwire: GET-only HTTP usage in the package
├── go.mod                    # Dependencies
├── go.sum
├── .testcoverage.yml         # Coverage gate (70%)
├── Dockerfile                # Image build, run from the Gameplane repository root
├── system-deps.toml          # Dev container dependencies read by Gameplane
├── AGENTS.md                 # AI assistant guide (CLAUDE.md is a symlink to it)
├── specs.md                  # This file
└── README.md                 # Run instructions; two modes; RBAC scope; transport details
```

## External interface / contracts

### Subcommands

- **`idle`** (default, no args) — blocks indefinitely until signaled (SIGTERM/SIGINT). Performs no cluster or API access. Used as the Helm Deployment's container process so a live pod exists for `kubectl exec` to attach to.
- **`serve [--panel-url URL] [--panel-ca FILE]`** — runs one MCP session over stdio until the client disconnects. Flags are parsed with `flag.NewFlagSet("serve", flag.ContinueOnError)`.
  - `--panel-url` (env `GAMEPLANE_PANEL_URL`): when set, per-user mode. The URL is parsed and must use `https`, or `http` for a `localhost` or loopback host. Userinfo and query are rejected or stripped. Logged with the query removed.
  - `--panel-ca` (env `GAMEPLANE_PANEL_CA`): PEM CA bundle appended to the system cert pool, TLS 1.2 minimum. Per-user mode only.
  - `GAMEPLANE_MCP_TOKEN` (environment only, no flag): required in per-user mode and must start with `gpmcp_`. Its absence is a start-up error. It never appears in logs or errors.
  - Break-glass (no panel URL): builds the Kubernetes client via `ctrl.GetConfig()` (in-cluster or kubeconfig) and applies the namespace allow-list from `GAMEPLANE_MCP_NAMESPACES` (comma-separated; unset means unrestricted).
  - Logging: `slog` writes to stderr, since stdout is the MCP stream. `main` sets the default handler first.
  - Usage example: `kubectl exec -i deploy/gameplane-mcp-server -n <ns> -- /mcp-server serve` (break-glass), or `GAMEPLANE_PANEL_URL=… GAMEPLANE_MCP_TOKEN=gpmcp_… mcp-server serve` (per-user).

### Registered tools (28 total)

From `tools.go` `registeredToolNames` (the 7 core tools below, then `panelToolNames` from `panel_tools.go`):

| Tool | Input | Output |
|---|---|---|
| `list_gameplane_resources` | `kind` (e.g., "GameServer"), optional `namespace`, optional `labelSelector`, optional `cluster` | Unstructured list of CRD objects as JSON (at most 500 items, see below) |
| `get_gameplane_resource` | `kind`, optional `namespace`, `name`, optional `cluster` | Single Gameplane CRD object as JSON |
| `list_pods` | Optional `namespace`, optional `labelSelector`, optional `cluster`, optional `server` | Core Pod list as JSON (at most 500 items, see below) |
| `get_pod` | `namespace`, `name`, optional `cluster` | Single Pod (spec+status) as JSON |
| `list_events` | Optional `namespace`, optional `fieldSelector`, optional `labelSelector`, optional `cluster`, optional `server` | Core Event list as JSON |
| `get_pod_logs` | `namespace`, `pod`, optional `container`, optional `tailLines` (capped 5000), optional `previous`, optional `cluster`, optional `server` | Log text (up to 256 KiB of the newest bytes; when truncated, prefixed with a notice) |
| `propose_fix` | Optional `kind`/`namespace`/`name`, optional `cluster`, required `symptom` (free text) | Suggested diagnostics + fix text (never applies anything) |

`list_pods` and `list_gameplane_resources` return at most 500 items (`reader.MaxListItems`). Past that the list is cut and its resource version reads `truncated (showing the first 500 of N items read; narrow with cluster, namespace or labelSelector)`, followed by `; ` and any merged-list notice. Break-glass mode asks the API server for at most 501 items per request (`Limit`) and follows the `continue` token until more than 500 items are read or none is left (the server may send a short page with a token, for example when a label selector filters items), so N is what was read, not the server's total; the cut list carries no `continue` token. With an allow-list it stops listing further namespaces once more than 500 pods or CRD objects are read; event lists always read every allowed namespace, since the newest event can be in any of them. `list_events` is not limited this way: it keeps the newest 100 (see Call deadline).

**Scope arguments** (all optional, carried to the reader as `reader.Target`):

- `cluster` — a registered cluster ID. Per-user mode only. Break-glass mode rejects any non-empty value with `errClusterNotAvailable`. Empty: list calls fan out across every cluster the user may read, each item annotated `gameplane.local/cluster`; get calls and log reads use the local cluster.
- `server` — a GameServer name. Accepted by `list_pods`, `list_events` and `get_pod_logs`. Per-user mode uses it to route pod, event and log reads through `/servers/{name}/…`. Break-glass mode ignores it. In per-user mode `get_pod_logs` requires it for game server pods. The per-server routes take no selectors: `list_pods` applies `labelSelector` to the returned pods in the client, and `list_events` with both `server` and `fieldSelector` returns `errServerFieldSelector` before any request.

Pod logs read the complete finite Kubernetes tail response while retaining only a 256 KiB rolling buffer. Long lines can make the requested tail exceed 4 MiB; the returned suffix still includes the actual final bytes. A cut log starts on a UTF-8 rune boundary, so it can be up to three bytes shorter. Request cancellation and stream read failures return errors instead of presenting partial output as the newest logs. In per-user mode, logs come from the API's server-log route (`/servers/{name}/logs/pod/tail`), or from `/admin/system-logs/{api|operator}` for the Gameplane API and operator pods. Those system-logs routes serve only the current container, so `previous=true` for an API or operator pod is refused in per-user mode (no request is sent) rather than answered with the current log. Tail length is clamped: 0 becomes 200, values above 5000 become 5000.

### Panel-only tools (21, per-user mode)

From `panel_tools.go` `panelToolNames`. Each handler checks that the reader implements `reader.ViewReader` (only `*panel.Client` does) and otherwise returns `errPerUserOnly` ("this tool is available in per-user mode only …") before reading its input. It then maps its input onto one view name from `internal/panel/views.go` and calls `ReadView`. Tools that read one cluster take an optional `cluster` (added as the `cluster` query, as for every panel read; empty means the local cluster, no fan-out; for `get_fleet` the API then answers for every cluster you may read); `whoami`, `list_clusters`, `list_audit_events`, `verify_audit_chain`, `list_roles`, `list_users` and `get_installation` take none. JSON bodies are re-indented with `json.Indent` (numbers kept exact); other bodies are returned as is. No view changes panel or cluster state: `/servers/{name}:captures` is audited by the API, and status and player reads may make the agent query the game over RCON.

| Tool | Input | View → route |
|---|---|---|
| `whoami` | — | `whoami` → `/users/me` |
| `list_clusters` | — | `clusters` → `/clusters` |
| `list_namespaces` | `cluster` | `namespaces` → `/namespaces` |
| `get_server_status` | `name`, `namespace` | `server_status` → `/servers/{name}/status` |
| `get_server_capabilities` | `name`, `namespace` | `server_capabilities` → `/servers/{name}/capabilities` |
| `get_server_access` | `name`, `namespace` | `server_access` → `/servers/{name}/access` |
| `get_effective_template` | `name`, `namespace` | `server_template` → `/servers/{name}/template` |
| `list_players` | `name`, `namespace`, `list` (`online` default, `banned`, `operators`, `whitelist`) | `players[_banned\|_operators\|_whitelist]` → `/servers/{name}/players[/banned\|/operators\|/whitelist]` |
| `list_mods` | `name`, `namespace` | `mods` → `/servers/{name}/mods` |
| `check_mod_versions` | `name`, `namespace` | `mod_versions` → `/servers/{name}/mods/updates` |
| `get_server_log_history` | `name`, `namespace`, `source` (`game` default, `pod`), `before` (paging cursor from the previous page) | `game_log_history` → `/servers/{name}/logs/history`; `pod_log_history` → `/servers/{name}/logs/pod/history` |
| `list_captures` | `name`, `namespace` | `captures` → `/servers/{name}:captures` |
| `get_cluster_overview` | `part` (`view` default, `info`, `stats`) | `cluster[_info\|_stats]` → `/cluster[/info\|/stats]` |
| `get_fleet` | `cluster` (empty: every cluster you may read), `part` (`inventory` default, `placements`), `limit`, `namespace` (placements only; refused with inventory, which the API rejects) | `fleet_inventory` → `/fleet/inventory`; `fleet_placements` → `/fleet/placements` |
| `list_backup_destinations` | optional `name`, `namespace` | `backup_destinations` → `/backup-destinations`; `backup_destination` → `/backup-destinations/{name}` |
| `list_dns_zones` | optional `zone` (lower-cased, trailing dot dropped, dots as dashes: `example.com` → `example-com`, the DNSZone object name), `records` (needs `zone`) | `dns_zones` → `/dns/zones`; `dns_zone` → `/dns/zones/{name}`; `dns_records` → `/dns/zones/{name}/records` |
| `list_audit_events` | `limit`, `before` | `audit` → `/admin/audit` |
| `verify_audit_chain` | — | `audit_verify` → `/admin/audit/verify` |
| `list_roles` | `permissions` | `roles` → `/roles`; `permissions` → `/roles/permissions` |
| `list_users` | optional numeric `id` (bindings cover every cluster) | `users` → `/users`; `user_bindings` → `/users/{id}/bindings` |
| `get_installation` | — | `installation` → `/admin/installation` |

View rules (`internal/panel/views.go`):

- The view table is the complete set of routes these tools reach; `TestViewTableIsTheExpectedRouteSet` pins it. An unknown view name is an error.
- Path arguments must match `^[A-Za-z0-9]([A-Za-z0-9._-]{0,252})?$` (one segment: no `/`, `:`, `?` or leading `.`/`-`) and are required when the route has the placeholder. A path argument the route does not use is refused.
- Only the query keys a view declares are forwarded; another non-empty key is refused, and empty values are dropped. Values are capped at 2048 bytes. Rejected arguments send no request.
- Deliberately absent (and guarded by `TestViewTableExcludesUnsafeRoutes`): `/servers/{name}/files/*` (a GET can start a file pod for a stopped server), `/servers/{name}/modpack` (a GET adopts a legacy server's modpack into its spec), websockets, the `/events` SSE stream, downloads (backup archives, capture files, log download, audit export) and credential routes (tunnel credentials, SFTP, MCP tokens, registry share, security settings, config).
- The API's MCP token guard (`MCPTokenRoutes` in `api/internal/auth/mcptokens.go`) must allow each route; the Gameplane release that pins this version carries the matching list.

**Artifact scope:**
- **7 of Gameplane's 12 CRDs** (not Cluster, NetworkCapture, BackupExport, DNSZone or DNSRecordSet): GameServer, GameTemplate, Backup, BackupSchedule, Restore, Module, ModuleSource (4 namespaced, 3 cluster-scoped; verified against `CRDKinds` in `internal/kube/client.go`).
- **Core resources**: `v1` Pods, Events, `pods/log` subresource.
- **No write verbs**: no Create/Update/Patch/Delete/Apply anywhere.

### Reader contract (`internal/reader`)

- `Reader` interface: `ListCRD`, `GetCRD`, `ListPods`, `GetPod`, `ListEvents`, `PodLogs`. Implemented by `*kube.Client` and `*panel.Client`. Both satisfy it, checked by `var _` assertions and `TestReadersImplementInterface`.
- `ViewReader` interface: `ReadView(ctx, view, pathArgs, query) (string, error)`. Implemented by `*panel.Client` only; the panel-only tools type-assert the `Reader` they hold to it.
- `Target{Cluster, Server}` travels in the context (`WithTarget` / `TargetFrom`, unexported context key). Each tool handler sets it from its input before calling the reader.
- `limits.go` holds what both readers share, so the two modes bound and label output the same way: the log tail default (200), cap (5000, `ClampTailLines`), the 256 KiB log bound and its truncation notice, the 500-item list cap, and the `unavailable clusters: `, `skipped namespaces: ` and `events cut by the API: ` resource-version prefixes (`IsListNotice`).

### Per-user API contract (`internal/panel`)

- Every request is a `GET` to the Gameplane API, with `Authorization: Bearer <token>`, an `X-Gameplane-MCP-Session` header (random per process), and `Accept: application/json`. `cluster=<id>` is added to the query whenever the target names one.
- Kind to path: GameServer `servers`, GameTemplate `templates`, Backup `backups`, BackupSchedule `schedules`, Restore `restores`, Module `modules`, ModuleSource `modules/sources` (list-only; `GetCRD` lists and matches by name). Unknown kinds return an error listing the known kinds.
- Namespaced kinds: GameServer, Backup, BackupSchedule, Restore. An empty namespace on a namespaced kind loops over `/namespaces` for the selected cluster. The same loop runs for pods and events with no namespace and no `server`. A namespace that answers 403 or 404 in that loop is skipped, like break-glass mode, and the list's resource version reads `skipped namespaces: <names>`; in a cross-cluster list these become `<cluster>/<namespace>` after any `unavailable clusters` notice, joined by `; `. For GameServer, a 403 on that namespace listing falls back to `/users/me/servers`, filtered to the namespace when one is given. A 403 on the GameServer list of one namespace, named or in the loop, falls back the same way, so that namespace is not reported as skipped.
- The API's CRD list routes ignore `labelSelector`. `ListCRD` still sends it, then keeps only the items whose labels match (`internal/panel/selector.go`). A selector that does not parse is an error before any request. An empty one filters nothing, and any notice on the list is kept.
- Pods and events: `/pods`, `/servers/{name}/pods`, `/pods/{name}`, `/kube-events`, and `/servers/{name}/events`. The last returns rows that are converted to `corev1.Event`. With a `server` argument and no namespace, the server routes are called once without a namespace, so the API uses its default games namespace; pass `namespace` for a server in another managed namespace.
- `/kube-events` returns at most the newest 100 events of a namespace, with `truncated` and `total`. When `truncated` is true the list's resource version reads `events cut by the API: <namespace> (<returned> of <total>)`, one entry per cut namespace, separated by `, `. In a cross-cluster list the entries become `<cluster>/<namespace> (…)`. This notice comes after `unavailable clusters` and `skipped namespaces`, joined by `; ` (`internal/panel/notices.go`).
- Non-2xx responses become `*APIError{Status, Path, Message}`. Message is the body trimmed to 300 bytes, with the token redacted if echoed. 401 reads "not authenticated: the MCP token is missing, expired or revoked"; 403 and 404 prefix the message with "permission denied" and "not found"; other statuses use the generic form.
- Responses are capped at 32 MiB.
- Redirects are not followed. The client's `CheckRedirect` returns `http.ErrUseLastResponse`, so a 3xx comes back as an `*APIError`. The API never redirects these GETs, and following one could resend the bearer token to another scheme or path.
- Per-user pod logs are capped client-side to the newest 256 KiB, with the same truncation notice as break-glass mode, even when the API returns more.

### Call deadline

Every `tools/call` request runs under a 2-minute deadline (`toolCallTimeout`, receiving middleware `toolCallDeadline` in `main.go`). Single requests have their own limits: 30 s per API request in per-user mode, 30 s per Kubernetes request in break-glass mode (`kubeRequestTimeout`, set on the rest config, log reads included), and 10 s per cluster in a fan-out. One call can still chain many requests (one per namespace), hence the overall deadline. When the deadline passes the call returns the context error as a tool error. Other MCP methods (`initialize`, `tools/list`, …) have no deadline.

`list_events` sorts events newest first and keeps at most 100. When it cuts the list, the resource version becomes `truncated (showing newest 100 of N events)`, followed by `; ` and any merged-list notice the reader set (`unavailable clusters: …`, `skipped namespaces: …` or `events cut by the API: …`), so that warning is not lost. A list that is not cut here keeps the reader's notice as it is.

### Transport

**MCP over stdio only**. The server uses `mcp.StdioTransport` and never opens a listening socket. The per-user client makes outbound HTTPS requests only. A client connects by spawning the process with stdin/stdout/stderr piped to the MCP JSON-RPC stream.

## Key invariants

The read-only guarantee rests on layered enforcement: the handler boundary (method sets), the authoritative backstop (RBAC in break-glass mode, the API's token guard in per-user mode), and test tripwires.

### 1. Handler boundary (`reader.Reader`)

**Source**: `mcp-server/internal/reader/reader.go`, `mcp-server/internal/kube/client.go`, `mcp-server/internal/panel/client.go`, `mcp-server/main.go` (package doc comment and `runServe`).

- Every tool handler (`tools.go`, `fixadvice.go`) takes a `reader.Reader`. Its method set is the six List/Get-shaped methods only.
- **Break-glass `kube.Client`** holds two unexported fields, `typed kubernetes.Interface` and `dynamic dynamic.Interface`, and its only exported methods are the six reader methods plus `New`, `NewFrom`, `WithNamespaces` and `ParseNamespaces`.
- **Per-user `panel.Client`** holds an HTTP client, base URL, token and session ID. Its only exported methods are the six reader methods, `ReadView` (fixed view table, GET only) and `New`. Every request is built in one unexported helper, `get`, which uses `http.NewRequestWithContext(ctx, http.MethodGet, …)`.
- **What the boundary enforces**: a caller that holds only a `reader.Reader` cannot reach the Kubernetes clientsets or the panel's request builder, so no tool handler can call a mutating method through it.
- **What it does not enforce**: the boundary is a method-set convention, not a compile-time guarantee. `runServe` loads the `*rest.Config` itself (`ctrl.GetConfig()`). Layer 2 is what stops mutation.

### 2. Backstop

**Break-glass — RBAC (authoritative)**: **Source**: `charts/gameplane-mcp-server/templates/mcp-server.yaml`.

- Namespaced Roles in the release namespace and in each managed game namespace grant pods, events and `pods/log` reads. In game namespaces they also grant GameServer, Backup, BackupSchedule and Restore reads. A ClusterRole covers only GameTemplate, Module and ModuleSource.
- Every verb is `get`/`list`/`watch`, except `get` on `pods/log`. No create/update/patch/delete verb appears anywhere.
- The ServiceAccount (`gameplane-mcp-server`) is bound to these grants. Any write is rejected by the API server with 403 Forbidden, whatever code issues it.
- A standalone run against a kubeconfig has that kubeconfig user's permissions instead.

**Per-user — Gameplane API (authoritative)**: the process holds no Kubernetes permissions. The API applies the token user's roles, namespace grants, per-server access and per-cluster grants. Its MCP-token guard accepts only `GET` and `HEAD` on a fixed route list. This server itself only sends `GET`. The panel client's own `GET`-only rule is a defence in depth on top of that.

### 3. Break-glass namespace allow-list

**Source**: `mcp-server/internal/kube/client.go`.

- `WithNamespaces` sets an allow-list (trimmed, empties and duplicates dropped). `ParseNamespaces` splits the comma-separated environment value. An empty list means unrestricted, which is today's behaviour.
- When the list is set, an explicit namespace outside it returns `ErrNamespaceNotInScope` (wrapped with `%w`) before any API call. That applies to namespaced `ListCRD`/`GetCRD`, `ListPods`, `GetPod`, `ListEvents` and `PodLogs`.
- An empty namespace on `ListPods`, `ListEvents` and namespaced `ListCRD` loops over the allow-list in order and merges the items. A namespace that returns NotFound or Forbidden is skipped. If any were skipped, the merged list's resource version reads `skipped namespaces: <names>`. Other errors are returned wrapped.
- With an allow-list set, `GetPod` and `PodLogs` need an explicit namespace (`namespace is required`), because a get has no namespace to loop over.
- Cluster-scoped kinds are unaffected.
- Break-glass rejects a non-empty `cluster` target with `errClusterNotAvailable` on every method. The `server` target is ignored.

### 4. Per-user read rules

**Source**: `mcp-server/internal/panel/` (`client.go`, `crd.go`, `pods.go`, `events.go`, `logs.go`, `fanout.go`).

- Cross-cluster fan-out (`ListCRD`, `ListPods`, `ListEvents` with no `cluster` target): `/clusters` lists the clusters, and the same list runs for each at most 4 at a time, with a 10-second timeout per cluster. Items are annotated `gameplane.local/cluster`. A cluster that returns 403 or 404 is skipped silently. Any other failure marks the cluster unavailable, and the merged list's resource version reads `unavailable clusters: <ids>`. An error from `/clusters` itself is returned, and so is the call's own context error when the call is cancelled or reaches its deadline before every cluster answers (not an empty list marking every cluster unavailable).
- Gets and logs never fan out. They use the selected cluster, or the local one when none is named.
- With an explicit `cluster`, a list is one request, with no `/clusters` call.

### 5. Test tripwires (visible guarantees)

- **`TestClientHasNoMutatingMethods`** (`main_test.go`): reflects over `kube.Client`'s method set and asserts no exported method name starts with Create, Update, Delete, Patch or Apply.
- **`TestPanelClientHasNoMutatingMethods`** (`panel_invariants_test.go`): the same check over `panel.Client`'s method set.
- **`TestReadersImplementInterface`** (`panel_invariants_test.go`): asserts both clients satisfy `reader.Reader`.
- **`internal/panel/source_test.go`**: reads the package's non-test `.go` files and fails if any contains an `http.Method` constant other than `http.MethodGet`, an `http.NewRequest(` call without `WithContext`, or a `.Post(`, `.PostForm(` or `.Do(` call outside the `get` helper.
- **`TestRegisteredToolsAreReadOnly`** (`main_test.go`): connects a real MCP client over in-memory transports; asserts:
  1. Every registered tool name does not contain a mutating verb (case-insensitive substring search).
  2. Every tool carries `Annotations.ReadOnlyHint = true`.
  3. No tool has `DestructiveHint = true`.
  4. The tool set matches `registeredToolNames` exactly (from `tools.go`).

These tests are **visible guarantees** (for auditing), not enforcement. The method sets keep handlers on read-only operations; RBAC (break-glass) and the API's token guard (per-user) are what stop mutation.

## Dependencies

From `go.mod`:

| Dependency | Purpose |
|---|---|
| `github.com/modelcontextprotocol/go-sdk` | MCP protocol implementation (Server, tools, stdio transport) |
| `k8s.io/api` | Kubernetes API types (corev1) |
| `k8s.io/apimachinery` | Kubernetes meta types, label/field selectors, unstructured objects |
| `k8s.io/client-go` | Kubernetes typed clientset, dynamic client, rest.Config |
| `sigs.k8s.io/controller-runtime` | `ctrl.GetConfig()` for kubeconfig loading |

Versions live in `go.mod`. Dependabot in this repository proposes updates.

The per-user client uses only the standard library for HTTP and TLS (`net/http`, `crypto/tls`, `crypto/x509`).

## Security considerations

1. **Break-glass blast radius**: bounded by the chart's namespaced Roles (release namespace and managed game namespaces) and the ClusterRole for cluster-scoped kinds only. Setting `GAMEPLANE_MCP_NAMESPACES` further narrows reads in the process. A standalone run with no allow-list uses the kubeconfig's own permissions. Pod logs in any namespace the process can read may contain application secrets (API keys, connection strings); this is an accepted tradeoff on an opt-in, admin-only component.
2. **Per-user exposure**: the process holds a bearer MCP token (`gpmcp_…`) that carries the user's read access. Anyone with the token can read what that user can. The token is read from the environment only, never logged, and never echoed in errors. Revoke or expire it in the dashboard if it leaks.
3. **Transport security**: the panel URL must be `https`, except for a loopback host. A private CA is supported with `--panel-ca`. TLS minimum is 1.2.
4. **No listening port**: No network surface to expose. Reachable only via `kubectl exec` (break-glass) or the MCP host's spawned process (per-user).
5. **Deployment model**: Opt-in: installed with the add-on chart `gameplane-mcp-server` (break-glass). Per-user mode runs wherever the operator chooses, with a token. Admin responsibility to decide if each is acceptable for their cluster.
6. **See [`docs/security.md`](https://github.com/GameplanePanel/Gameplane/blob/master/docs/security.md)** for the full threat model and per-cluster decisions (especially if cohabiting with unrelated sensitive workloads).
7. **GameServer security fields**: the generic get and list tools return `spec.security` and `status.security` unredacted, because the only transform is `metadata.managedFields` stripping; `security_roundtrip_test.go` asserts this.

## Testing & coverage

### Coverage gate

- **Threshold**: 70% (from `.testcoverage.yml`).
- **Measured against**: package-level aggregate (not per-file).
- **What's covered**: tool registration, read-only invariant tripwires, CRD/Pod/Event/log helpers against fake clientsets (break-glass), namespace allow-list behaviour, the per-user HTTP client, its fixed views and cross-cluster fan-out against `httptest` servers, propose_fix heuristic advice text.
- **Uncovered**: `main()` and most of `runServe` (signal handling, stdio transport), which is process wiring.

### Test files

- `main_test.go` — tool registration, registry, read-only tripwires, `idle` cancellation, managedFields stripping, event sorting and truncation, propose_fix.
- `main_serve_test.go` — `serve` refuses to start with a token and no panel URL.
- `serve_panel_url_test.go` — `serve` returns an error without the token for a panel URL it refuses.
- `redact_url_test.go` — the logged panel URL has no credentials, query or fragment.
- `list_continue_test.go` — a break-glass list cut to 500 items carries no `continue` token.
- `security_roundtrip_test.go` — the get and list tools return `spec.security` and `status.security` unredacted.
- `fixadvice_test.go` — `oom` matches only as a whole word; the image pull advice does not mention netguard.
- `cut_events_test.go` — `list_events` keeps the `events cut by the API` notice, whether or not it cuts the list itself.
- `panel_invariants_test.go` — panel method-set tripwire and interface assertions.
- `internal/kube/allowlist_test.go` — out-of-scope namespace per method returns `ErrNamespaceNotInScope`; empty namespace merges only allowed namespaces; `Target.Cluster` set returns `errClusterNotAvailable`; `ParseNamespaces` normalises input; no allow-list lists across all namespaces.
- `internal/kube/client_test.go` — break-glass client against fake clientsets.
- `internal/kube/log_tail_test.go` — the newest 256 KiB are kept whatever the size or chunking, the buffer stays bounded, and a broken stream is an error.
- `internal/kube/log_tail_rune_test.go` — a cut log starts on a rune boundary; output that is not UTF-8 loses at most three bytes.
- `internal/panel/client_test.go` — each reader method's path and query; bearer and session headers; GET only; 401/403/404 messages; token absent from errors; server event conversion; GameServer 403 fallback to `/users/me/servers`; `New` URL and token validation; log tail clamp and system-logs routing; server-required error.
- `internal/panel/fanout_test.go` — two clusters merged and annotated; a 500 cluster listed as unavailable; a 403 cluster skipped silently; explicit `cluster` gives a single request with no `/clusters` call.
- `internal/panel/deadline_test.go` — a cancelled fan-out returns the context error; `previous=true` on a system pod is refused with no request; on a game pod without `server` it still gets the server-required error.
- `list_cap_test.go` — `list_pods` and `list_gameplane_resources` cut at 500 items with the notice (a merged-list notice kept, a real resource version replaced); smaller lists unchanged.
- `internal/panel/skip_namespace_test.go` — a forbidden namespace is skipped and named, per cluster in a fan-out.
- `internal/panel/crd_selector_test.go` — `labelSelector` filters CRD lists (one namespace, namespace loop, every cluster); notices kept; a malformed selector sends no request.
- `internal/panel/server_selector_test.go` — with `server`, pods are filtered by `labelSelector` and `fieldSelector` on events is refused with no request.
- `internal/panel/cut_events_test.go` — events the API cut are reported with counts, next to skipped namespaces and unavailable clusters.
- `internal/panel/missing_source_test.go` — getting a ModuleSource that does not exist returns a 404 `APIError`.
- `internal/panel/hardening_test.go` — a redirect is returned as an API error and not followed; `keepNewestLog` keeps the newest bytes on a rune boundary.
- `internal/kube/paging_test.go` — a short page with a `continue` token is followed, in one namespace and across the allow-list.
- `internal/kube/paging_error_test.go` — an error on the second page is returned, not a short list.
- `internal/kube/list_limit_test.go` — pod and CRD lists send `Limit` 501; event lists send none and, with an allow-list, read every namespace (501 older events in one namespace, the newest in the next).
- `deadline_test.go` — the call deadline applies to `tools/call` only; event truncation keeps a `skipped namespaces` notice.
- `internal/panel/source_test.go` — source-level GET-only tripwire.
- `internal/panel/views_test.go` — pinned view table; excluded route fragments; `ReadView` path, query, cluster, pretty JSON, raw text, API errors; argument validation sends no request.
- `panel_tools_test.go` — every panel-only tool against a fake API (GET, path, query); argument errors as tool errors with no request; every panel-only tool refuses in break-glass mode.

### Test commands

CI runs this from the repository's root through Gameplane's shared `go-component.yaml` workflow; do not run it locally (see [`AGENTS.md`](AGENTS.md)):

```sh
go test -race ./...
```

### Key test cases

- `TestClientHasNoMutatingMethods` / `TestPanelClientHasNoMutatingMethods` — lint tripwires on both clients' exported method sets.
- `TestRegisteredToolsAreReadOnly` — over-the-wire check: tool names, ReadOnlyHint, exact registry.
- `TestToolsListAndGetHappyPath` — happy-path tests for list/get tools using fake clientsets.
- `TestProposeFixTool` — propose_fix heuristic matching and fallback advice.
- `TestRunIdleReturnsOnCancel` — idle subcommand cancellation.

## References

- **[`README.md`](README.md)** — run instructions, two modes, RBAC scope, transport details, tool descriptions.
- **`charts/gameplane-mcp-server/templates/mcp-server.yaml`** — Helm template (ServiceAccount, namespaced Roles, ClusterRole, Deployment).
- **[`docs/security.md`](https://github.com/GameplanePanel/Gameplane/blob/master/docs/security.md)** — threat model, mcp-server section, admin decision guidance.
- **Model Context Protocol spec** — https://modelcontextprotocol.io/
