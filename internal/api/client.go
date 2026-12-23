package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Errors returned by the client.
var (
	ErrUnauthorized = errors.New("api token rejected (401)")
	ErrForbidden    = errors.New("request not permitted for this account (403)")
	ErrNotFound     = errors.New("resource not found (404)")
)

// Error is a non-success response from the API.
type Error struct {
	Status  int
	Message string `json:"error"`
	Code    int    `json:"code"`
}

func (e *Error) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("wanikani: %s (%d)", e.Message, e.Status)
	}
	return fmt.Sprintf("wanikani: unexpected status %d", e.Status)
}

// Temporary reports whether the request may succeed if retried.
func (e *Error) Temporary() bool { return e.Status == 429 || e.Status >= 500 }

// Client talks to the WaniKani API. It is safe for concurrent use.
type Client struct {
	BaseURL   string
	Token     string
	UserAgent string
	HTTP      *http.Client
	// MaxRetries bounds retries for rate limiting, 5xx and network failures.
	MaxRetries int

	mu        sync.Mutex
	remaining int
	resetAt   time.Time
}

// New returns a client authenticated with token.
func New(token, userAgent string) *Client {
	return &Client{
		BaseURL:    DefaultBaseURL,
		Token:      token,
		UserAgent:  userAgent,
		HTTP:       &http.Client{Timeout: 45 * time.Second},
		MaxRetries: 4,
		remaining:  -1,
	}
}

// RateLimit reports the last observed rate-limit window.
func (c *Client) RateLimit() (remaining int, reset time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.remaining, c.resetAt
}

func (c *Client) waitForBudget(ctx context.Context) error {
	c.mu.Lock()
	rem, reset := c.remaining, c.resetAt
	c.mu.Unlock()
	if rem != 0 || reset.IsZero() {
		return nil
	}
	d := time.Until(reset) + 250*time.Millisecond
	if d <= 0 {
		return nil
	}
	select {
	case <-time.After(d):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *Client) observe(h http.Header) {
	rem, err1 := strconv.Atoi(h.Get("RateLimit-Remaining"))
	reset, err2 := strconv.ParseInt(h.Get("RateLimit-Reset"), 10, 64)
	if err1 != nil || err2 != nil {
		return
	}
	c.mu.Lock()
	c.remaining = rem
	c.resetAt = time.Unix(reset, 0)
	c.mu.Unlock()
}

func (c *Client) resolve(path string) string {
	if strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") {
		return path
	}
	return strings.TrimRight(c.BaseURL, "/") + "/" + strings.TrimLeft(path, "/")
}

// do performs a request with retries and decodes the JSON response into out.
func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	var payload []byte
	if body != nil {
		var err error
		if payload, err = json.Marshal(body); err != nil {
			return err
		}
	}
	var lastErr error
	for attempt := 0; attempt <= c.MaxRetries; attempt++ {
		if attempt > 0 {
			backoff := time.Duration(1<<uint(attempt-1)) * 500 * time.Millisecond
			backoff += time.Duration(rand.IntN(250)) * time.Millisecond
			select {
			case <-time.After(backoff):
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		if err := c.waitForBudget(ctx); err != nil {
			return err
		}
		retry, err := c.once(ctx, method, path, payload, out)
		if err == nil {
			return nil
		}
		lastErr = err
		// A write that failed in transit may still have been applied (a
		// review recorded, then the connection dropped). Retrying would be
		// rejected and misreported, so only retry one the server explicitly
		// refused to process. Callers queue the rest for the next sync,
		// where a duplicate is rejected and dropped harmlessly.
		if method != http.MethodGet && !isRateLimited(err) {
			return err
		}
		if !retry {
			return err
		}
	}
	return lastErr
}

func (c *Client) once(ctx context.Context, method, path string, payload []byte, out any) (retry bool, err error) {
	var rd io.Reader
	if payload != nil {
		rd = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.resolve(path), rd)
	if err != nil {
		return false, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Wanikani-Revision", Revision)
	req.Header.Set("Accept", "application/json")
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		return true, fmt.Errorf("network: %w", err)
	}
	defer resp.Body.Close()
	c.observe(resp.Header)
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return true, fmt.Errorf("reading response: %w", err)
	}
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return false, ErrUnauthorized
	case resp.StatusCode == http.StatusForbidden:
		return false, ErrForbidden
	case resp.StatusCode == http.StatusNotFound:
		return false, ErrNotFound
	case resp.StatusCode == http.StatusTooManyRequests:
		c.mu.Lock()
		c.remaining = 0
		c.mu.Unlock()
		return true, &Error{Status: resp.StatusCode, Message: "rate limited"}
	case resp.StatusCode >= 300:
		apiErr := &Error{Status: resp.StatusCode}
		_ = json.Unmarshal(data, apiErr)
		return apiErr.Temporary(), apiErr
	}
	if out == nil {
		return false, nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return false, fmt.Errorf("decoding %s: %w", req.URL.Path, err)
	}
	return false, nil
}

func isRateLimited(err error) bool {
	var apiErr *Error
	return errors.As(err, &apiErr) && apiErr.Status == http.StatusTooManyRequests
}

// Query builds query strings for collection endpoints.
type Query struct {
	UpdatedAfter *time.Time
	Extra        url.Values
}

func (q Query) encode() string {
	v := url.Values{}
	for k, vals := range q.Extra {
		for _, val := range vals {
			v.Add(k, val)
		}
	}
	if q.UpdatedAfter != nil {
		v.Set("updated_after", q.UpdatedAfter.UTC().Format(time.RFC3339Nano))
	}
	if len(v) == 0 {
		return ""
	}
	return "?" + v.Encode()
}

// ListAll walks every page of a collection, calling fn for each page.
// It returns the collection's data_updated_at from the first page.
func ListAll[T any](ctx context.Context, c *Client, path string, q Query, fn func(page []Resource[T], total int) error) (*time.Time, error) {
	next := path + q.encode()
	var stamp *time.Time
	first := true
	for next != "" {
		var col Collection[T]
		if err := c.do(ctx, http.MethodGet, next, nil, &col); err != nil {
			return stamp, err
		}
		if first {
			stamp = col.DataUpdatedAt
			first = false
		}
		if err := fn(col.Data, col.TotalCount); err != nil {
			return stamp, err
		}
		next = col.Pages.NextURL
	}
	return stamp, nil
}

// User fetches the authenticated user.
func (c *Client) User(ctx context.Context) (*Resource[User], error) {
	var r Resource[User]
	if err := c.do(ctx, http.MethodGet, "user", nil, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// CreateReview submits a completed review.
func (c *Client) CreateReview(ctx context.Context, in ReviewInput) (*ReviewResult, error) {
	var r ReviewResult
	body := map[string]any{"review": in}
	if err := c.do(ctx, http.MethodPost, "reviews", body, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// StartAssignment marks a lesson as completed, moving it into the SRS.
func (c *Client) StartAssignment(ctx context.Context, assignmentID int, startedAt *time.Time) (*Resource[Assignment], error) {
	var r Resource[Assignment]
	inner := map[string]any{}
	if startedAt != nil {
		inner["started_at"] = startedAt.UTC().Format(time.RFC3339Nano)
	}
	body := map[string]any{"assignment": inner}
	path := fmt.Sprintf("assignments/%d/start", assignmentID)
	if err := c.do(ctx, http.MethodPut, path, body, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// StudyMaterialFor fetches the notes and synonyms for a subject, or nil if
// the user has none.
func (c *Client) StudyMaterialFor(ctx context.Context, subjectID int) (*Resource[StudyMaterial], error) {
	var col Collection[StudyMaterial]
	if err := c.do(ctx, http.MethodGet, fmt.Sprintf("study_materials?subject_ids=%d", subjectID), nil, &col); err != nil {
		return nil, err
	}
	for i := range col.Data {
		if col.Data[i].Data.SubjectID == subjectID {
			return &col.Data[i], nil
		}
	}
	return nil, nil
}

// CreateStudyMaterial creates notes/synonyms for a subject.
func (c *Client) CreateStudyMaterial(ctx context.Context, in StudyMaterialInput) (*Resource[StudyMaterial], error) {
	var r Resource[StudyMaterial]
	if err := c.do(ctx, http.MethodPost, "study_materials", map[string]any{"study_material": in}, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// UpdateStudyMaterial updates an existing study material.
func (c *Client) UpdateStudyMaterial(ctx context.Context, id int, in StudyMaterialInput) (*Resource[StudyMaterial], error) {
	var r Resource[StudyMaterial]
	in.SubjectID = 0
	path := fmt.Sprintf("study_materials/%d", id)
	if err := c.do(ctx, http.MethodPut, path, map[string]any{"study_material": in}, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// Download fetches an arbitrary asset URL (images, audio) without auth headers.
func (c *Client) Download(ctx context.Context, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download %s: status %d", rawURL, resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 16<<20))
}
