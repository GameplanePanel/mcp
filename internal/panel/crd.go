package panel

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/GameplanePanel/gameplane/mcp-server/internal/reader"
)

// CRD reads: the kind table, list (per namespace or across clusters) and get.

// kindInfo maps a CRD kind onto its panel API path.
type kindInfo struct {
	kind       string
	path       string
	namespaced bool
	listOnly   bool
}

var kinds = []kindInfo{
	{kind: "GameServer", path: "servers", namespaced: true},
	{kind: "GameTemplate", path: "templates"},
	{kind: "Backup", path: "backups", namespaced: true},
	{kind: "BackupSchedule", path: "schedules", namespaced: true},
	{kind: "Restore", path: "restores", namespaced: true},
	{kind: "Module", path: "modules"},
	{kind: "ModuleSource", path: "modules/sources", listOnly: true},
}

// lookupKind resolves a CRD kind name to its panel path.
func lookupKind(kind string) (kindInfo, error) {
	for _, k := range kinds {
		if k.kind == kind {
			return k, nil
		}
	}
	names := make([]string, 0, len(kinds))
	for _, k := range kinds {
		names = append(names, k.kind)
	}
	return kindInfo{}, fmt.Errorf("unknown kind %q; known kinds: %s", kind, strings.Join(names, ", "))
}

// unstructuredList wraps items as an UnstructuredList. The kind is set so the
// list marshals like the API's own list objects.
func unstructuredList(kind string, items []unstructured.Unstructured) *unstructured.UnstructuredList {
	list := &unstructured.UnstructuredList{Object: map[string]any{}, Items: items}
	if list.Items == nil {
		list.Items = []unstructured.Unstructured{}
	}
	list.SetKind(kind + "List")
	return list
}

// getItems fetches a {items:[...]} response as unstructured objects. Objects
// are wrapped from the raw maps, so the API response does not need a kind.
func (c *Client) getItems(ctx context.Context, path string, q url.Values) ([]unstructured.Unstructured, error) {
	var raw struct {
		Items []map[string]any `json:"items"`
	}
	if err := c.get(ctx, path, q, &raw); err != nil {
		return nil, err
	}
	items := make([]unstructured.Unstructured, 0, len(raw.Items))
	for _, m := range raw.Items {
		if m != nil {
			items = append(items, unstructured.Unstructured{Object: m})
		}
	}
	return items, nil
}

// namespaces lists the namespaces visible in the selected cluster.
func (c *Client) namespaces(ctx context.Context) ([]string, error) {
	var out struct {
		Namespaces []string `json:"namespaces"`
	}
	if err := c.get(ctx, "/namespaces", nil, &out); err != nil {
		return nil, err
	}
	return out.Namespaces, nil
}

// ListCRD lists objects of kind. With no cluster in the context it fans out
// across every registered cluster. The API's CRD list routes ignore
// labelSelector, so it is applied here to the items they return.
func (c *Client) ListCRD(ctx context.Context, kind, namespace, labelSelector string) (*unstructured.UnstructuredList, error) {
	k, err := lookupKind(kind)
	if err != nil {
		return nil, err
	}
	sel, err := parseSelector(labelSelector)
	if err != nil {
		return nil, err
	}
	list := c.listCRDAcross
	if reader.TargetFrom(ctx).Cluster != "" {
		list = c.listCRDLocal
	}
	out, err := list(ctx, k, namespace, labelSelector)
	if err != nil {
		return nil, err
	}
	out.Items = selectItems(out.Items, sel, func(it *unstructured.Unstructured) map[string]string { return it.GetLabels() })
	return out, nil
}

// listCRDLocal lists kind in the selected cluster. A namespaced kind with no
// namespace loops over the cluster's namespaces.
func (c *Client) listCRDLocal(ctx context.Context, k kindInfo, ns, sel string) (*unstructured.UnstructuredList, error) {
	if !k.namespaced || ns != "" {
		return c.listCRDIn(ctx, k, ns, sel)
	}
	nss, err := c.namespaces(ctx)
	if err != nil {
		if k.kind == "GameServer" && statusOf(err) == http.StatusForbidden {
			return c.ownServers(ctx, "", sel)
		}
		return nil, err
	}
	items, rv, err := eachNamespace(nss, func(n string) (*unstructured.UnstructuredList, error) {
		return c.listCRDIn(ctx, k, n, sel)
	}, func(l *unstructured.UnstructuredList) []unstructured.Unstructured { return l.Items })
	if err != nil {
		return nil, err
	}
	list := unstructuredList(k.kind, items)
	if rv != "" {
		list.SetResourceVersion(rv)
	}
	return list, nil
}

// listCRDIn lists kind in one namespace (or unscoped for cluster-scoped kinds).
// A GameServer list that the user may not make by namespace falls back to the
// user's own servers.
func (c *Client) listCRDIn(ctx context.Context, k kindInfo, ns, sel string) (*unstructured.UnstructuredList, error) {
	q := url.Values{}
	if k.namespaced && ns != "" {
		q.Set("namespace", ns)
	}
	if sel != "" {
		q.Set("labelSelector", sel)
	}
	items, err := c.getItems(ctx, "/"+k.path, q)
	if err != nil {
		if k.kind == "GameServer" && ns != "" && statusOf(err) == http.StatusForbidden {
			return c.ownServers(ctx, ns, sel)
		}
		return nil, err
	}
	return unstructuredList(k.kind, items), nil
}

// eachNamespace lists each namespace in order and concatenates the items.
// A namespace that answers 403 or 404 is skipped, as break-glass mode skips
// one it may not read. The returned resource version names the skipped ones
// and keeps any notice on the namespaces' own lists ("" when there is
// neither). Any other error stops the loop and is returned.
func eachNamespace[L versioned, I any](namespaces []string, list func(ns string) (L, error), items func(L) []I) ([]I, string, error) {
	var out []I
	var notices listNotices
	for _, n := range namespaces {
		l, err := list(n)
		if err != nil {
			if isSkippedStatus(err) {
				notices.skipped = append(notices.skipped, n)
				continue
			}
			return nil, "", err
		}
		out = append(out, items(l)...)
		notices.add(l.GetResourceVersion(), "")
	}
	return out, notices.resourceVersion(), nil
}

// ownServers reads /users/me/servers and keeps only the items in ns when ns
// is set.
func (c *Client) ownServers(ctx context.Context, ns, sel string) (*unstructured.UnstructuredList, error) {
	q := url.Values{}
	if sel != "" {
		q.Set("labelSelector", sel)
	}
	items, err := c.getItems(ctx, "/users/me/servers", q)
	if err != nil {
		return nil, err
	}
	if ns != "" {
		kept := make([]unstructured.Unstructured, 0, len(items))
		for _, it := range items {
			if it.GetNamespace() == ns {
				kept = append(kept, it)
			}
		}
		items = kept
	}
	return unstructuredList("GameServer", items), nil
}

// GetCRD reads one object. ModuleSource has no single-object endpoint, so it
// is listed and matched by name.
func (c *Client) GetCRD(ctx context.Context, kind, namespace, name string) (*unstructured.Unstructured, error) {
	k, err := lookupKind(kind)
	if err != nil {
		return nil, err
	}
	if k.listOnly {
		list, err := c.listCRDLocal(ctx, k, "", "")
		if err != nil {
			return nil, err
		}
		for i := range list.Items {
			if list.Items[i].GetName() == name {
				return &list.Items[i], nil
			}
		}
		return nil, &APIError{Status: http.StatusNotFound, Path: "/" + k.path, Message: fmt.Sprintf("%s %q not found", k.kind, name)}
	}
	q := url.Values{}
	if k.namespaced && namespace != "" {
		q.Set("namespace", namespace)
	}
	var raw map[string]any
	if err := c.get(ctx, "/"+k.path+"/"+url.PathEscape(name), q, &raw); err != nil {
		return nil, err
	}
	if raw == nil {
		return nil, &APIError{Status: http.StatusNotFound, Path: "/" + k.path, Message: fmt.Sprintf("%s %q not found", k.kind, name)}
	}
	return &unstructured.Unstructured{Object: raw}, nil
}
