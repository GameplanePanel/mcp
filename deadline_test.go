package main

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestToolCallDeadlineAppliesToToolCallsOnly(t *testing.T) {
	var gotDeadline bool
	next := func(ctx context.Context, _ string, _ mcp.Request) (mcp.Result, error) {
		_, gotDeadline = ctx.Deadline()
		return nil, nil
	}
	h := toolCallDeadline(time.Minute)(next)

	for method, want := range map[string]bool{"tools/call": true, "tools/list": false, "initialize": false} {
		gotDeadline = false
		if _, err := h(context.Background(), method, nil); err != nil {
			t.Fatalf("%s: %v", method, err)
		}
		if gotDeadline != want {
			t.Errorf("%s: deadline set = %v, want %v", method, gotDeadline, want)
		}
	}
}

func TestBoundAndSortEventsKeepsSkippedNamespacesNotice(t *testing.T) {
	now := time.Now()
	list := &corev1.EventList{ListMeta: metav1.ListMeta{ResourceVersion: "skipped namespaces: locked"}}
	for i := range maxListEvents + 5 {
		list.Items = append(list.Items, corev1.Event{
			ObjectMeta:    metav1.ObjectMeta{Name: fmt.Sprintf("ev%d", i), Namespace: "games"},
			LastTimestamp: metav1.NewTime(now.Add(time.Duration(-i) * time.Second)),
		})
	}
	bounded := boundAndSortEvents(list)
	want := fmt.Sprintf("truncated (showing newest %d of %d events); skipped namespaces: locked", maxListEvents, maxListEvents+5)
	if bounded.ResourceVersion != want {
		t.Errorf("resource version = %q, want %q", bounded.ResourceVersion, want)
	}
}
