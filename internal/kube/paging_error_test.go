package kube

import (
	"errors"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	k8sfake "k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

// A failure on a later page is an error, not a short list that looks complete.
func TestListPodsReturnsSecondPageError(t *testing.T) {
	errPage := errors.New("second page failed")
	cs := k8sfake.NewSimpleClientset()
	cs.PrependReactor("list", "pods", func(a k8stesting.Action) (bool, runtime.Object, error) {
		if a.(k8stesting.ListActionImpl).GetListOptions().Continue != "" {
			return true, nil, errPage
		}
		return true, &corev1.PodList{ListMeta: metav1.ListMeta{Continue: "c1"}, Items: make([]corev1.Pod, 2)}, nil
	})
	c := &Client{typed: cs, Scheme: NewScheme()}
	if list, err := c.ListPods(t.Context(), "games", ""); !errors.Is(err, errPage) {
		t.Fatalf("ListPods = %v, %v; want the second page's error", list, err)
	}
}
