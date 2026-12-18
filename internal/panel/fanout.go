package panel

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/GameplanePanel/gameplane/mcp-server/internal/reader"
)

// clusterResult is one cluster's successful list result, in /clusters order.
type clusterResult[T any] struct {
	id  string
	val T
}

// fanOut runs fn once per registered cluster, at most defaultFanout at a time, each
// under its own defaultPerCluster timeout. It returns the successful results and the
// IDs of clusters that failed for any reason other than 403 or 404; those two
// are skipped silently. An error from /clusters itself is returned, and so is
// the parent context's error when it ends before every cluster answers.
func fanOut[T any](ctx context.Context, c *Client, fn func(context.Context) (T, error)) ([]clusterResult[T], []string, error) {
	var reg struct {
		Items []struct {
			Name string `json:"name"`
		} `json:"items"`
	}
	if err := c.get(ctx, "/clusters", nil, &reg); err != nil {
		return nil, nil, err
	}

	parent := reader.TargetFrom(ctx)
	ids := make([]string, 0, len(reg.Items))
	seen := make(map[string]bool, len(reg.Items))
	for _, it := range reg.Items {
		id := strings.TrimSpace(it.Name)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}

	results := make([]clusterResult[T], len(ids))
	errs := make([]error, len(ids))
	sem := make(chan struct{}, defaultFanout)
	var wg sync.WaitGroup
	for i, id := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				errs[i] = ctx.Err()
				return
			}

			cctx, cancel := context.WithTimeout(ctx, defaultPerCluster)
			defer cancel()
			cctx = reader.WithTarget(cctx, reader.Target{Cluster: id, Server: parent.Server})
			val, err := fn(cctx)
			results[i] = clusterResult[T]{id: id, val: val}
			errs[i] = err
		}()
	}
	wg.Wait()
	// A cancelled or expired call is not a set of unavailable clusters: every
	// cluster would fail and the caller would get an empty list that looks
	// complete apart from the notice.
	if err := ctx.Err(); err != nil {
		return nil, nil, fmt.Errorf("read across clusters: %w", err)
	}

	var ok []clusterResult[T]
	var unavailable []string
	for i := range ids {
		switch {
		case errs[i] == nil:
			ok = append(ok, results[i])
		case isSkippedStatus(errs[i]):
		default:
			unavailable = append(unavailable, ids[i])
		}
	}
	return ok, unavailable, nil
}

// isSkippedStatus reports whether err is a 403 or 404 from the API.
func isSkippedStatus(err error) bool {
	status := statusOf(err)
	return status == http.StatusForbidden || status == http.StatusNotFound
}

// annotateCluster sets the cluster annotation on an object's annotation map.
func annotateCluster(anns map[string]string, id string) map[string]string {
	if anns == nil {
		anns = map[string]string{}
	}
	anns[clusterAnnotation] = id
	return anns
}

// unavailableNotice is the resource version that reports clusters whose
// results are missing from a merged list.
func unavailableNotice(ids []string) string {
	return reader.UnavailableClustersPrefix + strings.Join(ids, ", ")
}

// mergeAcross runs list against every cluster through fanOut and merges the
// items in /clusters order, tagging each with its cluster through annotate.
// It returns the merged items and the resource version that names any
// unavailable clusters and any namespace a cluster skipped, as
// cluster/namespace ("" when there is neither).
func mergeAcross[L any, I any](ctx context.Context, c *Client, list func(context.Context) (L, error), items func(L) []I, rvOf func(L) string, annotate func(*I, string)) ([]I, string, error) {
	results, unavailable, err := fanOut(ctx, c, list)
	if err != nil {
		return nil, "", err
	}
	var merged []I
	var skipped []string
	for _, r := range results {
		for _, it := range items(r.val) {
			annotate(&it, r.id)
			merged = append(merged, it)
		}
		if rest, ok := strings.CutPrefix(rvOf(r.val), reader.SkippedNamespacesPrefix); ok {
			for _, ns := range strings.Split(rest, ", ") {
				skipped = append(skipped, r.id+"/"+ns)
			}
		}
	}
	var notices []string
	if len(unavailable) > 0 {
		notices = append(notices, unavailableNotice(unavailable))
	}
	if len(skipped) > 0 {
		notices = append(notices, reader.SkippedNamespacesPrefix+strings.Join(skipped, ", "))
	}
	return merged, strings.Join(notices, "; "), nil
}

// listCRDAcross merges kind across every cluster, annotating each item.
func (c *Client) listCRDAcross(ctx context.Context, k kindInfo, ns, sel string) (*unstructured.UnstructuredList, error) {
	items, rv, err := mergeAcross(ctx, c, func(ctx context.Context) (*unstructured.UnstructuredList, error) {
		return c.listCRDLocal(ctx, k, ns, sel)
	}, func(l *unstructured.UnstructuredList) []unstructured.Unstructured { return l.Items },
		func(l *unstructured.UnstructuredList) string { return l.GetResourceVersion() },
		func(it *unstructured.Unstructured, id string) {
			it.SetAnnotations(annotateCluster(it.GetAnnotations(), id))
		})
	if err != nil {
		return nil, err
	}
	merged := unstructuredList(k.kind, items)
	if rv != "" {
		merged.SetResourceVersion(rv)
	}
	return merged, nil
}

// listPodsAcross merges pods across every cluster, annotating each pod.
func (c *Client) listPodsAcross(ctx context.Context, ns, sel string) (*corev1.PodList, error) {
	items, rv, err := mergeAcross(ctx, c, func(ctx context.Context) (*corev1.PodList, error) {
		return c.listPodsLocal(ctx, ns, sel)
	}, func(l *corev1.PodList) []corev1.Pod { return l.Items },
		func(l *corev1.PodList) string { return l.ResourceVersion },
		func(p *corev1.Pod, id string) { p.Annotations = annotateCluster(p.Annotations, id) })
	if err != nil {
		return nil, err
	}
	merged := &corev1.PodList{Items: items}
	merged.ResourceVersion = rv
	return merged, nil
}

// listEventsAcross merges events across every cluster, annotating each event.
func (c *Client) listEventsAcross(ctx context.Context, ns, fsel string) (*corev1.EventList, error) {
	items, rv, err := mergeAcross(ctx, c, func(ctx context.Context) (*corev1.EventList, error) {
		return c.listEventsLocal(ctx, ns, fsel)
	}, func(l *corev1.EventList) []corev1.Event { return l.Items },
		func(l *corev1.EventList) string { return l.ResourceVersion },
		func(e *corev1.Event, id string) { e.Annotations = annotateCluster(e.Annotations, id) })
	if err != nil {
		return nil, err
	}
	merged := &corev1.EventList{Items: items}
	merged.ResourceVersion = rv
	return merged, nil
}
