package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/GameplanePanel/gameplane/mcp-server/internal/reader"
)

// bigReader returns n pods and n GameServers, with rv as the lists'
// resource version.
type bigReader struct {
	n  int
	rv string
}

func (b bigReader) ListCRD(context.Context, string, string, string) (*unstructured.UnstructuredList, error) {
	list := &unstructured.UnstructuredList{Object: map[string]any{}}
	for i := range b.n {
		it := unstructured.Unstructured{Object: map[string]any{}}
		it.SetName(fmt.Sprintf("gs%d", i))
		list.Items = append(list.Items, it)
	}
	if b.rv != "" {
		list.SetResourceVersion(b.rv)
	}
	return list, nil
}

func (b bigReader) GetCRD(context.Context, string, string, string) (*unstructured.Unstructured, error) {
	return nil, nil
}

func (b bigReader) ListPods(context.Context, string, string) (*corev1.PodList, error) {
	list := &corev1.PodList{ListMeta: metav1.ListMeta{ResourceVersion: b.rv}}
	for i := range b.n {
		list.Items = append(list.Items, corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: fmt.Sprintf("p%d", i)}})
	}
	return list, nil
}

func (b bigReader) GetPod(context.Context, string, string) (*corev1.Pod, error) { return nil, nil }

func (b bigReader) ListEvents(context.Context, string, string) (*corev1.EventList, error) {
	return &corev1.EventList{}, nil
}

func (b bigReader) PodLogs(context.Context, string, string, string, int64, bool) (string, error) {
	return "", nil
}

// listResult decodes a list tool's text into its item count and resource version.
func listResult(t *testing.T, res *mcp.CallToolResult) (int, string) {
	t.Helper()
	var out struct {
		Metadata struct {
			ResourceVersion string `json:"resourceVersion"`
		} `json:"metadata"`
		Items []any `json:"items"`
	}
	if err := json.Unmarshal([]byte(res.Content[0].(*mcp.TextContent).Text), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return len(out.Items), out.Metadata.ResourceVersion
}

func TestListToolsCapItems(t *testing.T) {
	rd := bigReader{n: reader.MaxListItems + 7, rv: "skipped namespaces: locked"}
	podRes, _, err := listPodsHandler(rd)(context.Background(), nil, listPodsInput{})
	if err != nil {
		t.Fatalf("list_pods: %v", err)
	}
	crdRes, _, err := listResourcesHandler(rd)(context.Background(), nil, listResourcesInput{Kind: "GameServer"})
	if err != nil {
		t.Fatalf("list_gameplane_resources: %v", err)
	}
	for name, res := range map[string]*mcp.CallToolResult{"pods": podRes, "crds": crdRes} {
		n, rv := listResult(t, res)
		if n != reader.MaxListItems {
			t.Errorf("%s: %d items, want %d", name, n, reader.MaxListItems)
		}
		if !strings.HasPrefix(rv, "truncated (showing the first 500 of 507 items read; narrow with cluster") || !strings.HasSuffix(rv, "; skipped namespaces: locked") {
			t.Errorf("%s: resource version = %q", name, rv)
		}
	}
}

func TestListToolsUnderCapUnchanged(t *testing.T) {
	rd := bigReader{n: 3, rv: "123"}
	res, _, err := listPodsHandler(rd)(context.Background(), nil, listPodsInput{})
	if err != nil {
		t.Fatalf("list_pods: %v", err)
	}
	if n, rv := listResult(t, res); n != 3 || rv != "123" {
		t.Errorf("got %d items, resource version %q; want 3 and 123", n, rv)
	}
}

// A real resource version on an over-cap list is replaced, not appended.
func TestListToolsCapDropsRealResourceVersion(t *testing.T) {
	rd := bigReader{n: reader.MaxListItems + 1, rv: "123"}
	res, _, err := listPodsHandler(rd)(context.Background(), nil, listPodsInput{})
	if err != nil {
		t.Fatalf("list_pods: %v", err)
	}
	_, rv := listResult(t, res)
	if want := "truncated (showing the first 500 of 501 items read; narrow with cluster, namespace or labelSelector)"; rv != want {
		t.Errorf("resource version = %q, want %q", rv, want)
	}
}
