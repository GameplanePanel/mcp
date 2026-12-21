package panel

import (
	"strings"

	"github.com/GameplanePanel/gameplane/mcp-server/internal/reader"
)

// listNotices collects what is missing from a merged list, for its resource
// version. Entries are namespaces, or cluster/namespace after a fan-out.
type listNotices struct {
	unavailable []string // clusters that could not be read
	skipped     []string // namespaces that answered 403 or 404
	cutEvents   []string // namespaces whose events the API cut, with counts
}

// add takes over the namespace notices in the resource version of a list being
// merged, putting scope before each entry. A real resource version adds
// nothing.
func (n *listNotices) add(rv, scope string) {
	for _, part := range strings.Split(rv, reader.NoticeSeparator) {
		if rest, ok := strings.CutPrefix(part, reader.SkippedNamespacesPrefix); ok {
			n.skipped = appendScoped(n.skipped, scope, rest)
		} else if rest, ok := strings.CutPrefix(part, reader.CutEventsPrefix); ok {
			n.cutEvents = appendScoped(n.cutEvents, scope, rest)
		}
	}
}

// appendScoped appends each entry of a comma-separated list to dst, with scope
// before it.
func appendScoped(dst []string, scope, entries string) []string {
	for _, e := range strings.Split(entries, ", ") {
		dst = append(dst, scope+e)
	}
	return dst
}

// resourceVersion renders the notices ("" when nothing is missing).
func (n *listNotices) resourceVersion() string {
	var parts []string
	for _, k := range []struct {
		prefix  string
		entries []string
	}{
		{reader.UnavailableClustersPrefix, n.unavailable},
		{reader.SkippedNamespacesPrefix, n.skipped},
		{reader.CutEventsPrefix, n.cutEvents},
	} {
		if len(k.entries) > 0 {
			parts = append(parts, k.prefix+strings.Join(k.entries, ", "))
		}
	}
	return strings.Join(parts, reader.NoticeSeparator)
}

// versioned is a list that carries a resource version, where readers put
// their notices.
type versioned interface {
	GetResourceVersion() string
}
