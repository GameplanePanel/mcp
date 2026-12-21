package panel

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/GameplanePanel/gameplane/mcp-server/internal/reader"
)

// Event reads, including the conversion of /servers/{name}/events rows.

// serverEvent is one row of /servers/{name}/events.
type serverEvent struct {
	ID      string `json:"id"`
	Time    string `json:"time"`
	Type    string `json:"type"`
	Reason  string `json:"reason"`
	Message string `json:"message"`
	Source  string `json:"source"`
	Object  string `json:"object"`
	Count   int32  `json:"count"`
}

// kubeEvents is the /kube-events answer. The API returns only the newest
// events of a namespace: Truncated says it left some out, Total how many there
// were.
type kubeEvents struct {
	corev1.EventList
	Truncated bool `json:"truncated"`
	Total     int  `json:"total"`
}

// toEvent converts a server event row to a corev1.Event. A malformed time
// leaves LastTimestamp zero rather than failing the whole list.
func (e serverEvent) toEvent(ns string) corev1.Event {
	kind, name, ok := strings.Cut(e.Object, "/")
	if !ok {
		kind, name = "", e.Object
	}
	ev := corev1.Event{
		ObjectMeta:     metav1.ObjectMeta{Name: e.ID, Namespace: ns},
		Type:           e.Type,
		Reason:         e.Reason,
		Message:        e.Message,
		Source:         corev1.EventSource{Component: e.Source},
		Count:          e.Count,
		InvolvedObject: corev1.ObjectReference{Kind: kind, Name: name, Namespace: ns},
	}
	if t, err := time.Parse(time.RFC3339, e.Time); err == nil {
		ev.LastTimestamp = metav1.NewTime(t)
	}
	return ev
}

// errServerFieldSelector is returned when a field selector comes with a server
// target: /servers/{name}/events has no selector, and dropping it silently
// would return events the caller asked to leave out.
var errServerFieldSelector = errors.New("fieldSelector cannot be combined with server in per-user mode: the server's events are already limited to that server")

// ListEvents lists events. With no cluster in the context it fans out across
// every registered cluster. A field selector with a server target is refused
// before any request.
func (c *Client) ListEvents(ctx context.Context, namespace, fieldSelector string) (*corev1.EventList, error) {
	if fieldSelector != "" && reader.TargetFrom(ctx).Server != "" {
		return nil, errServerFieldSelector
	}
	if reader.TargetFrom(ctx).Cluster != "" {
		return c.listEventsLocal(ctx, namespace, fieldSelector)
	}
	return c.listEventsAcross(ctx, namespace, fieldSelector)
}

// listEventsLocal lists events in the selected cluster, with the same
// namespace rules as listPodsLocal.
func (c *Client) listEventsLocal(ctx context.Context, ns, fsel string) (*corev1.EventList, error) {
	if reader.TargetFrom(ctx).Server != "" || ns != "" {
		return c.eventsIn(ctx, ns, fsel)
	}
	nss, err := c.namespaces(ctx)
	if err != nil {
		return nil, err
	}
	items, rv, err := eachNamespace(nss, func(n string) (*corev1.EventList, error) {
		return c.eventsIn(ctx, n, fsel)
	}, func(l *corev1.EventList) []corev1.Event { return l.Items })
	if err != nil {
		return nil, err
	}
	list := &corev1.EventList{Items: items}
	list.ResourceVersion = rv
	return list, nil
}

func (c *Client) eventsIn(ctx context.Context, ns, fsel string) (*corev1.EventList, error) {
	q := url.Values{}
	if ns != "" {
		q.Set("namespace", ns)
	}
	if srv := reader.TargetFrom(ctx).Server; srv != "" {
		var rows []serverEvent
		if err := c.get(ctx, "/servers/"+url.PathEscape(srv)+"/events", q, &rows); err != nil {
			return nil, err
		}
		out := &corev1.EventList{Items: make([]corev1.Event, 0, len(rows))}
		for _, r := range rows {
			out.Items = append(out.Items, r.toEvent(ns))
		}
		return out, nil
	}
	if fsel != "" {
		q.Set("fieldSelector", fsel)
	}
	var out kubeEvents
	if err := c.get(ctx, "/kube-events", q, &out); err != nil {
		return nil, err
	}
	if out.Truncated {
		out.ResourceVersion = fmt.Sprintf("%s%s (%d of %d)", reader.CutEventsPrefix, ns, len(out.Items), out.Total)
	}
	return &out.EventList, nil
}
