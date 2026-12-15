// Package publisher submits bounded reports through the public automation API.
package publisher

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/qali-project/qali/internal/platform/crypto"
	"github.com/qali-project/qali/internal/platform/httpserver/openapi"
	"github.com/qali-project/qali/internal/platform/secret"
	"github.com/qali-project/qali/internal/publisher/junit"
	"github.com/qali-project/qali/internal/repository/domain"
)

type Config struct {
	URL, Name, Key, Format string
	Token                  secret.Value
}

type Summary struct {
	Version   int    `json:"version"`
	TestExit  *int   `json:"testExit"`
	Uploaded  bool   `json:"uploaded"`
	RunURL    string `json:"runUrl"`
	Total     int    `json:"total"`
	Accepted  int    `json:"accepted"`
	Rejected  int    `json:"rejected"`
	Unmatched int    `json:"unmatched"`
	Error     string `json:"error"`
}

var runPath = regexp.MustCompile(`^/w/[a-f0-9-]{36}/projects/[a-f0-9-]{36}\?automationRun=([a-f0-9-]{36})$`)

func origin(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery || u.Path != "" && u.Path != "/" {
		return "", false
	}
	localHTTP := u.Scheme == "http" && net.ParseIP(u.Hostname()).IsLoopback()
	if u.Scheme != "https" && !localHTTP {
		return "", false
	}
	return u.Scheme + "://" + u.Host, true
}

func native(r io.Reader) ([]domain.AutomationInput, error) {
	limited := &io.LimitedReader{R: r, N: junit.MaxBytes + 1}
	dec := json.NewDecoder(limited)
	dec.DisallowUnknownFields()
	invalid := errors.New("invalid native report")
	take := func(want any) bool { v, err := dec.Token(); return err == nil && v == want }
	if !take(json.Delim('{')) || !take("results") || !take(json.Delim('[')) {
		return nil, invalid
	}
	var rows []domain.AutomationInput
	for dec.More() {
		var v openapi.AutomationInput
		if len(rows) >= 10000 || dec.Decode(&v) != nil || v.DurationMs == nil {
			return nil, invalid
		}
		row := domain.AutomationInput{Name: v.Name, CaseID: v.CaseId, Status: v.Status, DurationMs: *v.DurationMs}
		if _, _, ok := row.Normalize(); !ok {
			return nil, invalid
		}
		rows = append(rows, row)
	}
	if len(rows) == 0 || !take(json.Delim(']')) || !take(json.Delim('}')) {
		return nil, invalid
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) || limited.N == 0 {
		return nil, invalid
	}
	return rows, nil
}

type client struct {
	http  *http.Client
	base  string
	token secret.Value
	key   string
}

func (c client) post(ctx context.Context, path, suffix string, body, out any) string {
	var data []byte
	if body != nil {
		var err error
		data, err = json.Marshal(body)
		if err != nil {
			return "invalid_report"
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/api/v1/automation/runs"+path, bytes.NewReader(data))
	if err != nil {
		return "invalid_config"
	}
	raw := c.token.Expose()
	defer clear(raw)
	req.Header.Set("Authorization", "Bearer "+string(raw))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", c.key+"-"+suffix)
	res, err := c.http.Do(req) //nolint:gosec // explicit operator origin, HTTPS or loopback only, redirects disabled
	if err != nil {
		return "transport"
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK && res.StatusCode != http.StatusCreated {
		return fmt.Sprintf("http_%d", res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 65537))
	if err != nil || len(b) > 65536 || json.Unmarshal(b, out) != nil {
		return "invalid_response"
	}
	return ""
}

func Publish(ctx context.Context, cfg Config, r io.Reader) Summary {
	s := Summary{Version: 1}
	base, ok := origin(cfg.URL)
	_, tokenErr := crypto.LookupID(crypto.TokenCI, cfg.Token)
	if !ok || tokenErr != nil || !domain.CIName(cfg.Name) || len(cfg.Key) > 255 {
		s.Error = "invalid_config"
		return s
	}
	var rows []domain.AutomationInput
	var err error
	switch cfg.Format {
	case "junit":
		rows, err = junit.Parse(r)
	case "json":
		rows, err = native(r)
	default:
		s.Error = "invalid_format"
		return s
	}
	if err != nil {
		s.Error = "invalid_report"
		return s
	}
	s.Total = len(rows)
	if cfg.Key == "" {
		key, e := uuid.NewRandom()
		if e != nil {
			s.Error = "random_source"
			return s
		}
		cfg.Key = key.String()
	}
	hash := sha256.Sum256([]byte(cfg.Key))
	c := client{http: &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, base: base, token: cfg.Token, key: hex.EncodeToString(hash[:])}
	var run openapi.AutomationRun
	s.Error = c.post(ctx, "", "start", openapi.AutomationStart{Name: cfg.Name}, &run)
	if s.Error != "" {
		return s
	}
	if run.Id == uuid.Nil || run.RunUrl == nil || !runPath.MatchString(*run.RunUrl) || !strings.HasSuffix(*run.RunUrl, run.Id.String()) {
		s.Error = "invalid_response"
		return s
	}
	s.RunURL = base + *run.RunUrl
	path := "/" + run.Id.String()
	for i := 0; i < len(rows); i += 100 {
		batch := rows[i:min(i+100, len(rows))]
		var receipt openapi.AutomationSummary
		s.Error = c.post(ctx, path+"/results", fmt.Sprintf("batch-%d", i/100), struct {
			Results []domain.AutomationInput `json:"results"`
		}{batch}, &receipt)
		if s.Error != "" {
			return s
		}
		if len(receipt.Accepted)+len(receipt.Rejected) != len(batch) {
			s.Error = "invalid_response"
			return s
		}
		s.Accepted += len(receipt.Accepted)
		s.Rejected += len(receipt.Rejected)
		for _, v := range receipt.Accepted {
			if !v.Matched {
				s.Unmatched++
			}
		}
	}
	var completed openapi.AutomationRun
	s.Error = c.post(ctx, path+"/complete", "complete", nil, &completed)
	if s.Error == "" && (completed.Id != run.Id || completed.CompletedAt == nil) {
		s.Error = "invalid_response"
	}
	if s.Error == "" && s.Rejected > 0 {
		s.Error = "partial_rejection"
	}
	s.Uploaded = s.Error == ""
	return s
}
