package panel

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/GameplanePanel/gameplane/mcp-server/internal/reader"
)

// Pod log reads and their size bound.

// Package-local names for the limits shared with the break-glass reader
// (internal/reader/limits.go).
const (
	maxLogBytes        = reader.MaxLogBytes
	truncatedLogNotice = reader.TruncatedLogNotice
)

// keepNewestLog enforces the same 256 KiB newest-bytes bound as break-glass
// mode, so a misbehaving API cannot flood the transcript.
func keepNewestLog(s string) string {
	if len(s) <= maxLogBytes {
		return s
	}
	cut := len(s) - maxLogBytes
	for cut < len(s) && !utf8.RuneStart(s[cut]) {
		cut++
	}
	return truncatedLogNotice + s[cut:]
}

// errSystemPreviousLogs is returned for previous=true on an operator or API
// pod: the API's system-logs routes serve only the current container.
var errSystemPreviousLogs = errors.New("previous logs of the Gameplane API and operator pods are not available in per-user mode; use break-glass mode or kubectl logs --previous")

// PodLogs reads pod logs. A server target reads that server's pod through the
// API. Without one, the operator and API system pods are readable by name;
// any other pod needs a server.
func (c *Client) PodLogs(ctx context.Context, namespace, pod, container string, tailLines int64, previous bool) (string, error) {
	tailStr := strconv.FormatInt(reader.ClampTailLines(tailLines), 10)

	var logs string
	if srv := reader.TargetFrom(ctx).Server; srv != "" {
		q := url.Values{}
		if namespace != "" {
			q.Set("namespace", namespace)
		}
		q.Set("pod", pod)
		if container != "" {
			q.Set("container", container)
		}
		q.Set("tailLines", tailStr)
		q.Set("previous", strconv.FormatBool(previous))
		if err := c.get(ctx, "/servers/"+url.PathEscape(srv)+"/logs/pod/tail", q, &logs); err != nil {
			return "", err
		}
		return keepNewestLog(logs), nil
	}

	var path string
	switch {
	case strings.HasPrefix(pod, "gameplane-api"):
		path = "/admin/system-logs/api"
	case strings.HasPrefix(pod, "gameplane-operator"):
		path = "/admin/system-logs/operator"
	default:
		return "", errors.New("server is required to read game server logs in per-user mode")
	}
	// The system-logs routes read only the current container, so a request
	// for the previous (crashed) instance is refused instead of answered
	// with the current log as if it were the crashed one.
	if previous {
		return "", errSystemPreviousLogs
	}
	q := url.Values{}
	q.Set("pod", pod)
	q.Set("tailLines", tailStr)
	if err := c.get(ctx, path, q, &logs); err != nil {
		return "", err
	}
	return keepNewestLog(logs), nil
}
