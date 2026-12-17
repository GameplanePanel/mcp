// Package panel is the per-user reader: it reads through the Gameplane API as
// the MCP token's user. Every request is built and sent by get, the only
// place in the package that talks to the network, and get issues GET requests
// only. The source tripwire in source_test.go enforces that.
package panel

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/GameplanePanel/gameplane/mcp-server/internal/reader"
)

const (
	requestTimeout    = 30 * time.Second
	defaultFanout     = 4
	defaultPerCluster = 10 * time.Second
	maxResponseBytes  = 32 << 20
	maxMessageBytes   = 300
	tokenPrefix       = "gpmcp_"
	sessionHeader     = "X-Gameplane-MCP-Session"
	clusterAnnotation = "gameplane.local/cluster"
)

// Client is the per-user reader. It holds the panel base URL, the MCP token
// and a per-process session ID.
type Client struct {
	base    *url.URL
	token   string
	session string
	hc      *http.Client
}

// New builds a per-user Client. baseURL must be https, or http for a loopback
// host. token must be a Gameplane MCP token. caFile, when set, is a PEM bundle
// added to the system roots for a private certificate authority.
func New(baseURL, token, caFile string) (*Client, error) {
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil {
		return nil, fmt.Errorf("parse panel URL: %w", err)
	}
	if u.Host == "" {
		return nil, errors.New("panel URL must include a host")
	}
	if u.User != nil {
		return nil, errors.New("panel URL must not contain credentials")
	}
	switch u.Scheme {
	case "https":
	case "http":
		if !isLoopbackHost(u.Hostname()) {
			return nil, errors.New("panel URL must use https (http is allowed only for localhost or a loopback address)")
		}
	default:
		return nil, errors.New("panel URL must use https (http is allowed only for localhost or a loopback address)")
	}
	u.RawQuery = ""
	u.RawFragment = ""
	u.Fragment = ""

	if !strings.HasPrefix(token, tokenPrefix) {
		return nil, errors.New("GAMEPLANE_MCP_TOKEN must be a Gameplane MCP token (gpmcp_…)")
	}

	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if caFile != "" {
		pool, err := certPool(caFile)
		if err != nil {
			return nil, err
		}
		tlsCfg.RootCAs = pool
	}
	tr, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		tr = &http.Transport{Proxy: http.ProxyFromEnvironment}
	}
	tr = tr.Clone()
	tr.TLSClientConfig = tlsCfg

	// The API never redirects these GETs; following one could resend the
	// bearer token to another scheme or path.
	httpClient := &http.Client{
		Timeout:   requestTimeout,
		Transport: tr,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return nil, fmt.Errorf("generate session ID: %w", err)
	}

	return &Client{
		base:    u,
		token:   token,
		session: base64.RawURLEncoding.EncodeToString(raw),
		hc:      httpClient,
	}, nil
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func certPool(caFile string) (*x509.CertPool, error) {
	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}
	// caFile comes from the operator's own --panel-ca flag or environment.
	pemBytes, err := os.ReadFile(filepath.Clean(caFile))
	if err != nil {
		return nil, fmt.Errorf("read panel CA file: %w", err)
	}
	if !pool.AppendCertsFromPEM(pemBytes) {
		return nil, errors.New("panel CA file contains no PEM certificates")
	}
	return pool, nil
}

// APIError is a non-2xx response from the Gameplane API.
type APIError struct {
	Status  int
	Path    string
	Message string
}

func (e *APIError) Error() string {
	switch e.Status {
	case http.StatusUnauthorized:
		return "not authenticated: the MCP token is missing, expired or revoked"
	case http.StatusForbidden:
		return "permission denied: " + e.Message
	case http.StatusNotFound:
		return "not found: " + e.Message
	}
	return fmt.Sprintf("gameplane api %s: %s: %s", e.Path, http.StatusText(e.Status), e.Message)
}

// statusOf returns the HTTP status carried by err, or 0 when err is not an APIError.
func statusOf(err error) int {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.Status
	}
	return 0
}

// trimMessage bounds an error body to maxMessageBytes and removes the token
// if the server ever echoes it.
func (c *Client) trimMessage(body []byte) string {
	s := strings.TrimSpace(string(body))
	s = strings.ReplaceAll(s, c.token, "[redacted]")
	if len(s) > maxMessageBytes {
		cut := maxMessageBytes
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		s = s[:cut]
	}
	return s
}

// endpoint joins path and q onto the panel base URL.
func (c *Client) endpoint(path string, q url.Values) (string, error) {
	full := strings.TrimSuffix(c.base.String(), "/") + path
	u, err := url.Parse(full)
	if err != nil {
		return "", fmt.Errorf("gameplane api %s: build URL: %w", path, err)
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// get is the only request builder in the package. It sends a GET with the
// bearer token and session header, adds the cluster selection when the
// context names one, and decodes the body into out. A *string out receives
// the raw body.
func (c *Client) get(ctx context.Context, path string, q url.Values, out any) error {
	if q == nil {
		q = url.Values{}
	}
	if cl := reader.TargetFrom(ctx).Cluster; cl != "" {
		q.Set("cluster", cl)
	}
	target, err := c.endpoint(path, q)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return fmt.Errorf("gameplane api %s: build request: %w", path, err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set(sessionHeader, c.session)
	req.Header.Set("Accept", "application/json")

	resp, err := c.hc.Do(req)
	if err != nil {
		return fmt.Errorf("gameplane api %s: %w", path, err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return fmt.Errorf("gameplane api %s: read response: %w", path, err)
	}
	if len(body) > maxResponseBytes {
		return fmt.Errorf("gameplane api %s: response exceeds %d bytes", path, maxResponseBytes)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return &APIError{Status: resp.StatusCode, Path: path, Message: c.trimMessage(body)}
	}
	if s, ok := out.(*string); ok {
		*s = string(body)
		return nil
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("gameplane api %s: decode response: %w", path, err)
	}
	return nil
}

var _ reader.Reader = (*Client)(nil)
