package crloot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// MaxAwardsPerRequest is the most awards one POST /api/loot/awards takes.
const MaxAwardsPerRequest = 200

const maxResponseBytes = 16 << 20

var (
	// ErrUnauthorized is a 401: the token was revoked or is unknown.
	ErrUnauthorized = errors.New("cr loot: token rejected")
	// ErrForbidden is a 403: the token's owner is no longer an officer.
	ErrForbidden = errors.New("cr loot: not an officer")
	// errBadResponse is a 2xx answer Sidekick cannot read.
	errBadResponse = errors.New("cr loot: unreadable answer")
)

// HTTPError is any other unexpected status.
type HTTPError struct {
	Status  int
	Code    string
	Message string
}

func (e *HTTPError) Error() string {
	detail := e.Code
	if e.Message != "" {
		detail = strings.TrimSpace(e.Code + " " + e.Message)
	}
	if detail == "" {
		return fmt.Sprintf("cr loot: HTTP %d", e.Status)
	}
	return fmt.Sprintf("cr loot: HTTP %d: %s", e.Status, detail)
}

// Me is GET /api/sidekick/me.
type Me struct {
	Name    string `json:"name"`
	Officer bool   `json:"officer"`
	Guild   string `json:"guild"`
}

// Result is the site's answer for one uploaded award.
type Result struct {
	UID    string `json:"uid"`
	Status string `json:"status"`
	Raid   int64  `json:"raid"`
	Error  string `json:"error"`
}

// Final reports whether the site has answered for this version of the award:
// accepted in any way, or rejected for good.
func (r Result) Final() bool {
	switch r.Status {
	case "added", "updated", "exists", "deleted", "rejected":
		return true
	}
	return false
}

type api struct {
	base      string
	token     string
	userAgent string
	http      *http.Client
}

func (c *api) do(ctx context.Context, method, path string, body []byte, header http.Header) (*http.Response, []byte, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, reader)
	if err != nil {
		return nil, nil, err
	}
	for k, v := range header {
		req.Header[k] = v
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	if c.userAgent != "" {
		req.Header.Set("User-Agent", c.userAgent)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, nil, err
	}
	return resp, data, nil
}

func statusError(resp *http.Response, body []byte) error {
	switch resp.StatusCode {
	case http.StatusUnauthorized:
		return ErrUnauthorized
	case http.StatusForbidden:
		return ErrForbidden
	}
	var e struct {
		Error   string `json:"error"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(body, &e)
	return &HTTPError{Status: resp.StatusCode, Code: e.Error, Message: e.Message}
}

func (c *api) me(ctx context.Context) (Me, error) {
	resp, body, err := c.do(ctx, http.MethodGet, "/api/sidekick/me", nil, nil)
	if err != nil {
		return Me{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return Me{}, statusError(resp, body)
	}
	var out Me
	if err := json.Unmarshal(body, &out); err != nil {
		return Me{}, fmt.Errorf("%w: %v", errBadResponse, err)
	}
	return out, nil
}

// revoke succeeds when the token is gone, including a 401 for one the site
// had already forgotten.
func (c *api) revoke(ctx context.Context) error {
	resp, body, err := c.do(ctx, http.MethodPost, "/api/sidekick/revoke", nil, nil)
	if err != nil {
		return err
	}
	switch resp.StatusCode {
	case http.StatusOK, http.StatusNoContent, http.StatusUnauthorized:
		return nil
	}
	return statusError(resp, body)
}

// sync fetches the reserves. With an etag, a 304 returns notModified.
func (c *api) sync(ctx context.Context, etag string) (out *SyncResponse, newETag string, notModified bool, err error) {
	header := http.Header{}
	if etag != "" {
		header.Set("If-None-Match", etag)
	}
	resp, body, err := c.do(ctx, http.MethodGet, "/api/loot/sync", nil, header)
	if err != nil {
		return nil, "", false, err
	}
	switch resp.StatusCode {
	case http.StatusNotModified:
		return nil, etag, true, nil
	case http.StatusOK:
	default:
		return nil, "", false, statusError(resp, body)
	}
	out = &SyncResponse{}
	if err := json.Unmarshal(body, out); err != nil {
		return nil, "", false, fmt.Errorf("%w: %v", errBadResponse, err)
	}
	if out.Version != 1 {
		return nil, "", false, fmt.Errorf("%w: sync version %d", errBadResponse, out.Version)
	}
	return out, resp.Header.Get("ETag"), false, nil
}

func (c *api) postAwards(ctx context.Context, awards []Award) ([]Result, error) {
	if len(awards) > MaxAwardsPerRequest {
		return nil, fmt.Errorf("cr loot: %d awards in one request", len(awards))
	}
	body, err := json.Marshal(struct {
		Awards []Award `json:"awards"`
	}{awards})
	if err != nil {
		return nil, err
	}
	header := http.Header{}
	header.Set("Content-Type", "application/json")
	resp, data, err := c.do(ctx, http.MethodPost, "/api/loot/awards", body, header)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, statusError(resp, data)
	}
	var out struct {
		Results []Result `json:"results"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("%w: %v", errBadResponse, err)
	}
	return out.Results, nil
}
