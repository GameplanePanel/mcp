package main

import (
	"encoding/json"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	k8sfake "k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"

	"github.com/GameplanePanel/gameplane/mcp-server/internal/kube"
	"github.com/GameplanePanel/gameplane/mcp-server/internal/reader"
)

// A break-glass list cut to the item cap must not hand out the API server's
// paging token: no tool accepts one.
func TestCutBreakGlassListClearsContinue(t *testing.T) {
	remaining := int64(200)
	cs := k8sfake.NewSimpleClientset()
	cs.PrependReactor("list", "pods", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, &corev1.PodList{
			ListMeta: metav1.ListMeta{Continue: "next-page", RemainingItemCount: &remaining},
			Items:    make([]corev1.Pod, reader.MaxListItems+1),
		}, nil
	})
	scheme := kube.NewScheme()
	c := kube.NewFrom(cs, dynamicfake.NewSimpleDynamicClientWithCustomListKinds(scheme, gvrToListKindMap()), scheme)

	res, _, err := listPodsHandler(c)(t.Context(), nil, listPodsInput{Namespace: "games"})
	if err != nil {
		t.Fatalf("list_pods: %v", err)
	}
	var out struct {
		Metadata map[string]any    `json:"metadata"`
		Items    []json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal([]byte(res.Content[0].(*mcp.TextContent).Text), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(out.Items) != reader.MaxListItems {
		t.Errorf("got %d items, want %d", len(out.Items), reader.MaxListItems)
	}
	for _, key := range []string{"continue", "remainingItemCount"} {
		if v, ok := out.Metadata[key]; ok {
			t.Errorf("metadata.%s = %v, want it cleared", key, v)
		}
	}
}
