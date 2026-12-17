package panel

import (
	"context"
	"net/url"

	corev1 "k8s.io/api/core/v1"

	"github.com/GameplanePanel/gameplane/mcp-server/internal/reader"
)

// Pod reads.

// ListPods lists pods. With no cluster in the context it fans out across every
// registered cluster.
func (c *Client) ListPods(ctx context.Context, namespace, labelSelector string) (*corev1.PodList, error) {
	if reader.TargetFrom(ctx).Cluster != "" {
		return c.listPodsLocal(ctx, namespace, labelSelector)
	}
	return c.listPodsAcross(ctx, namespace, labelSelector)
}

// listPodsLocal lists pods in the selected cluster. A server target or a
// named namespace is one request; otherwise it loops over the namespaces.
func (c *Client) listPodsLocal(ctx context.Context, ns, sel string) (*corev1.PodList, error) {
	if reader.TargetFrom(ctx).Server != "" || ns != "" {
		return c.podsIn(ctx, ns, sel)
	}
	nss, err := c.namespaces(ctx)
	if err != nil {
		return nil, err
	}
	items, rv, err := eachNamespace(nss, func(n string) (*corev1.PodList, error) {
		return c.podsIn(ctx, n, sel)
	}, func(l *corev1.PodList) []corev1.Pod { return l.Items })
	if err != nil {
		return nil, err
	}
	list := &corev1.PodList{Items: items}
	list.ResourceVersion = rv
	return list, nil
}

func (c *Client) podsIn(ctx context.Context, ns, sel string) (*corev1.PodList, error) {
	q := url.Values{}
	if ns != "" {
		q.Set("namespace", ns)
	}
	path := "/pods"
	if srv := reader.TargetFrom(ctx).Server; srv != "" {
		path = "/servers/" + url.PathEscape(srv) + "/pods"
	} else if sel != "" {
		q.Set("labelSelector", sel)
	}
	out := &corev1.PodList{}
	if err := c.get(ctx, path, q, out); err != nil {
		return nil, err
	}
	return out, nil
}

// GetPod reads one pod from the selected cluster.
func (c *Client) GetPod(ctx context.Context, namespace, name string) (*corev1.Pod, error) {
	q := url.Values{}
	if namespace != "" {
		q.Set("namespace", namespace)
	}
	pod := &corev1.Pod{}
	if err := c.get(ctx, "/pods/"+url.PathEscape(name), q, pod); err != nil {
		return nil, err
	}
	return pod, nil
}
