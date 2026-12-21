package panel

import (
	"fmt"

	"k8s.io/apimachinery/pkg/labels"
)

// Label selection done by this client, for API routes that do not apply the
// labelSelector query themselves.

// parseSelector parses a label selector. An empty one matches everything.
func parseSelector(raw string) (labels.Selector, error) {
	sel, err := labels.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("parse label selector %q: %w", raw, err)
	}
	return sel, nil
}

// selectItems keeps the items whose labels match sel, in order. An empty
// selector returns items unchanged.
func selectItems[T any](items []T, sel labels.Selector, labelsOf func(*T) map[string]string) []T {
	if sel.Empty() {
		return items
	}
	kept := make([]T, 0, len(items))
	for i := range items {
		if sel.Matches(labels.Set(labelsOf(&items[i]))) {
			kept = append(kept, items[i])
		}
	}
	return kept
}
