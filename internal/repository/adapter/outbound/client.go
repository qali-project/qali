// Package outbound sends signed events and talks to the Jira Cloud v3 API.
package outbound

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"time"

	"github.com/google/uuid"

	"github.com/qali-project/qali/internal/repository/app"
	"github.com/qali-project/qali/internal/repository/domain"
)

var errUnavailable = errors.New("integration unavailable")

type Client struct{ http *http.Client }

func public(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Zone() != "" {
		return false
	}
	if ip.Is6() && !netip.MustParsePrefix("2000::/3").Contains(ip) {
		return false
	}
	for _, block := range []string{"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4", "2001::/23", "2001:db8::/32", "2002::/16", "3fff::/20", "168.63.129.16/32"} {
		if netip.MustParsePrefix(block).Contains(ip) {
			return false
		}
	}
	return true
}

type resolver func(context.Context, string, string) ([]netip.Addr, error)
type dialer func(context.Context, string, string) (net.Conn, error)

func checked(resolve resolver, dial dialer) dialer {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil || port != "443" {
			return nil, errUnavailable
		}
		ips, err := resolve(ctx, "ip", host+".")
		if err != nil || len(ips) == 0 {
			return nil, errUnavailable
		}
		for _, ip := range ips {
			if !public(ip) {
				return nil, errUnavailable
			}
		}
		for _, ip := range ips {
			conn, e := dial(ctx, network, net.JoinHostPort(ip.String(), port))
			if e == nil {
				return conn, nil
			}
		}
		return nil, errUnavailable
	}
}

func New() *Client {
	d := &net.Dialer{Timeout: 4 * time.Second}
	return &Client{http: &http.Client{Timeout: 8 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport:     &http.Transport{DialContext: checked(net.DefaultResolver.LookupNetIP, d.DialContext), TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}, DisableKeepAlives: true, DisableCompression: true, MaxResponseHeaderBytes: 16384},
	}}
}

func (c *Client) Send(ctx context.Context, cfg app.Connection, stamp string, body []byte) int {
	if !domain.HookURL(cfg.Destination) {
		return 400
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.Destination, bytes.NewReader(body))
	if err != nil {
		return 400
	}
	key := cfg.Secret.Expose()
	defer clear(key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Qali-Timestamp", stamp)
	req.Header.Set("X-Qali-Signature", "sha256="+domain.Signature(key, stamp, body))
	res, err := c.http.Do(req) //nolint:gosec // HTTPS only, validated and pinned public IP, no redirects
	if err != nil {
		return 0
	}
	_ = res.Body.Close()
	return res.StatusCode
}

func (c *Client) jira(ctx context.Context, cfg app.Connection, path string, payload []byte, out any) error {
	cloud, err := uuid.Parse(cfg.Destination)
	if err != nil || cloud == uuid.Nil {
		return errUnavailable
	}
	method := http.MethodGet
	if payload != nil {
		method = http.MethodPost
	}
	req, err := http.NewRequestWithContext(ctx, method, "https://api.atlassian.com/ex/jira/"+cloud.String()+"/rest/api/3/issue"+path, bytes.NewReader(payload))
	if err != nil {
		return errUnavailable
	}
	token := cfg.Secret.Expose()
	defer clear(token)
	req.Header.Set("Authorization", "Bearer "+string(token))
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	res, err := c.http.Do(req) //nolint:gosec // fixed Atlassian host and constrained path, checked dialer
	if err != nil {
		return errUnavailable
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK && res.StatusCode != http.StatusCreated {
		return errUnavailable
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 65537))
	if err != nil || len(b) > 65536 || json.Unmarshal(b, out) != nil {
		return errUnavailable
	}
	return nil
}

func (c *Client) Lookup(ctx context.Context, cfg app.Connection, key string) (app.Issue, error) {
	var result struct {
		Key    string
		Fields struct {
			Project struct{ Key string }
			Status  struct{ StatusCategory struct{ Key string } }
			Updated string
		}
	}
	if !domain.AllowedIssue(cfg.ProjectKey, key) || c.jira(ctx, cfg, "/"+key+"?fields=project,status,updated", nil, &result) != nil || result.Key != key || result.Fields.Project.Key != cfg.ProjectKey {
		return app.Issue{}, errUnavailable
	}
	status := domain.RemoteState(result.Fields.Status.StatusCategory.Key)
	updated, err := time.Parse("2006-01-02T15:04:05.999Z0700", result.Fields.Updated)
	if err != nil {
		updated, err = time.Parse(time.RFC3339Nano, result.Fields.Updated)
	}
	if err != nil || status == "" || updated.IsZero() {
		return app.Issue{}, errUnavailable
	}
	return app.Issue{Key: key, State: status, Updated: updated.UTC()}, nil
}

func (c *Client) Create(ctx context.Context, cfg app.Connection, title string) (string, error) {
	if !domain.Mapping(cfg.ProjectKey, cfg.IssueType) {
		return "", errUnavailable
	}
	data, err := json.Marshal(map[string]any{"fields": map[string]any{"project": map[string]string{"key": cfg.ProjectKey}, "issuetype": map[string]string{"id": cfg.IssueType}, "summary": title}})
	var created struct{ Key string }
	if err != nil || c.jira(ctx, cfg, "", data, &created) != nil || !domain.AllowedIssue(cfg.ProjectKey, created.Key) {
		return "", errUnavailable
	}
	return created.Key, nil
}
