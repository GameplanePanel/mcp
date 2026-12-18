package kube

import (
	"context"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	k8sfake "k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"

	"github.com/GameplanePanel/gameplane/mcp-server/internal/reader"
)

// pagedPods answers pod lists in pages: page "" holds pods a and b with
// continue "c1", page "c1" holds pod c and no continue (a short page with a
// token, as the API server may send when a selector filters items).
func pagedPods(t *testing.T) *k8sfake.Clientset {
	t.Helper()
	cs := k8sfake.NewSimpleClientset()
	cs.PrependReactor("list", "pods", func(a k8stesting.Action) (bool, runtime.Object, error) {
		opts := a.(k8stesting.ListActionImpl).GetListOptions()
		if opts.Limit != reader.MaxListItems+1 {
			t.Errorf("limit = %d, want %d", opts.Limit, reader.MaxListItems+1)
		}
		pod := func(name string) corev1.Pod {
			return corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: a.GetNamespace()}}
		}
		switch opts.Continue {
		case "":
			return true, &corev1.PodList{ListMeta: metav1.ListMeta{Continue: "c1"}, Items: []corev1.Pod{pod("a"), pod("b")}}, nil
		case "c1":
			return true, &corev1.PodList{Items: []corev1.Pod{pod("c")}}, nil
		}
		t.Errorf("unexpected continue %q", opts.Continue)
		return true, &corev1.PodList{}, nil
	})
	return cs
}

func TestListPodsFollowsContinueToken(t *testing.T) {
	c := &Client{typed: pagedPods(t), Scheme: NewScheme()}
	list, err := c.ListPods(context.Background(), "games", "")
	if err != nil {
		t.Fatalf("ListPods: %v", err)
	}
	if len(list.Items) != 3 {
		t.Errorf("got %d pods, want 3 (both pages)", len(list.Items))
	}
	if list.Continue != "" {
		t.Errorf("continue = %q, want empty once every page was read", list.Continue)
	}
}

func TestListPodsAcrossFollowsContinueToken(t *testing.T) {
	c := (&Client{typed: pagedPods(t), Scheme: NewScheme()}).WithNamespaces([]string{"games", "ops"})
	list, err := c.ListPods(context.Background(), "", "")
	if err != nil {
		t.Fatalf("ListPods: %v", err)
	}
	if len(list.Items) != 6 {
		t.Errorf("got %d pods, want 6 (both pages of both namespaces)", len(list.Items))
	}
}
