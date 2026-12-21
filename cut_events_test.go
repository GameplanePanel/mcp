package main

import (
	"testing"

	corev1 "k8s.io/api/core/v1"
)

// The reader's notice about events the API cut must reach the caller whether
// or not the list is cut again here.
func TestBoundAndSortEventsKeepsCutEventsNotice(t *testing.T) {
	const notice = "events cut by the API: games (100 of 342)"
	for name, tt := range map[string]struct {
		events int
		want   string
	}{
		"not cut here": {events: maxListEvents, want: notice},
		"cut twice":    {events: maxListEvents + 5, want: "truncated (showing newest 100 of 105 events); " + notice},
	} {
		t.Run(name, func(t *testing.T) {
			list := &corev1.EventList{Items: make([]corev1.Event, tt.events)}
			list.ResourceVersion = notice
			got := boundAndSortEvents(list)
			if got.ResourceVersion != tt.want {
				t.Errorf("resource version = %q, want %q", got.ResourceVersion, tt.want)
			}
			if len(got.Items) != maxListEvents {
				t.Errorf("got %d events, want %d", len(got.Items), maxListEvents)
			}
		})
	}
}
