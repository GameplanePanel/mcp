package reader

// Limits and notices shared by both readers, so break-glass and per-user mode
// bound and label their output the same way.

const (
	// DefaultTailLines is the pod log tail used when a call names none.
	DefaultTailLines = 200
	// MaxTailLines caps an explicit tail so a caller cannot ask for the
	// whole log history of a long-lived pod.
	MaxTailLines = 5000
	// MaxLogBytes bounds one pod log result; the newest bytes are kept.
	MaxLogBytes = 256 << 10
	// TruncatedLogNotice prefixes a pod log result cut to MaxLogBytes, so a
	// caller (and propose_fix's CrashLoop advice) knows which end was kept.
	TruncatedLogNotice = "[gameplane-mcp: log output truncated to the newest 256 KiB]\n"

	// UnavailableClustersPrefix starts the resource version the per-user
	// reader sets on a merged list when some clusters could not be read.
	UnavailableClustersPrefix = "unavailable clusters: "
	// SkippedNamespacesPrefix starts the resource version the break-glass
	// reader sets on a merged list when some allow-listed namespaces were
	// absent or forbidden.
	SkippedNamespacesPrefix = "skipped namespaces: "
)

// ClampTailLines applies DefaultTailLines to a tail of zero or less and caps
// one above MaxTailLines, so an overly broad ask degrades instead of failing.
func ClampTailLines(tail int64) int64 {
	switch {
	case tail <= 0:
		return DefaultTailLines
	case tail > MaxTailLines:
		return MaxTailLines
	}
	return tail
}
