package kube

import (
	"context"
	"fmt"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	k8sfake "k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"

	"github.com/GameplanePanel/gameplane/mcp-server/internal/reader"
)

// Pod lists ask the API server for at most one item past the tool cap;
// event lists do not (list_events keeps the newest, not the first).
func TestListLimitsPodsButNotEvents(t *testing.T) {
	cs := k8sfake.NewSimpleClientset()
	limits := map[string]int64{}
	cs.PrependReactor("list", "*", func(a k8stesting.Action) (bool, runtime.Object, error) {
		if la, ok := a.(k8stesting.ListActionImpl); ok {
			limits[a.GetResource().Resource] = la.GetListOptions().Limit
		}
		return false, nil, nil
	})
	c := &Client{typed: cs, Scheme: NewScheme()}
	if _, err := c.ListPods(context.Background(), "games", ""); err != nil {
		t.Fatalf("ListPods: %v", err)
	}
	if _, err := c.ListEvents(context.Background(), "games", ""); err != nil {
		t.Fatalf("ListEvents: %v", err)
	}
	if got, want := limits["pods"], int64(reader.MaxListItems+1); got != want {
		t.Errorf("pods limit = %d, want %d", got, want)
	}
	if got := limits["events"]; got != 0 {
		t.Errorf("events limit = %d, want 0", got)
	}
}

// CRD lists send the same limit through the dynamic client.
func TestListCRDSendsLimit(t *testing.T) {
	c := &Client{Scheme: NewScheme()}
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(c.Scheme, gvrToListKindMap())
	var limit int64
	dyn.PrependReactor("list", "gameservers", func(a k8stesting.Action) (bool, runtime.Object, error) {
		if la, ok := a.(k8stesting.ListActionImpl); ok {
			limit = la.GetListOptions().Limit
		}
		return false, nil, nil
	})
	c.dynamic = dyn
	if _, err := c.ListCRD(context.Background(), "GameServer", "games", ""); err != nil {
		t.Fatalf("ListCRD: %v", err)
	}
	if want := int64(reader.MaxListItems + 1); limit != want {
		t.Errorf("limit = %d, want %d", limit, want)
	}
}

// Break-glass list_events with an allow-list must read every namespace: the
// newest event may sit in a later namespace than 501 older ones.
func TestListEventsAcrossReadsEveryNamespace(t *testing.T) {
	old := time.Now().Add(-time.Hour)
	var objs []runtime.Object
	for i := range reader.MaxListItems + 1 {
		objs = append(objs, &corev1.Event{
			ObjectMeta:    metav1.ObjectMeta{Name: fmt.Sprintf("old%d", i), Namespace: "a"},
			LastTimestamp: metav1.NewTime(old),
		})
	}
	objs = append(objs, &corev1.Event{
		ObjectMeta:    metav1.ObjectMeta{Name: "newest", Namespace: "b"},
		LastTimestamp: metav1.NewTime(time.Now()),
	})
	c := (&Client{typed: k8sfake.NewSimpleClientset(objs...), Scheme: NewScheme()}).WithNamespaces([]string{"a", "b"})
	list, err := c.ListEvents(context.Background(), "", "")
	if err != nil {
		t.Fatalf("ListEvents: %v", err)
	}
	if got, want := len(list.Items), reader.MaxListItems+2; got != want {
		t.Fatalf("got %d events, want %d", got, want)
	}
	found := false
	for _, ev := range list.Items {
		found = found || ev.Name == "newest"
	}
	if !found {
		t.Error("the newest event, in namespace b, is missing")
	}
}
