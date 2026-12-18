package pinecone

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"math/rand"
	"net/http"
	"strconv"
	"time"

	"google.golang.org/grpc"
)

// RetryPolicy configures retries with exponential backoff and full jitter for rate-limited (HTTP 429 /
// gRPC RESOURCE_EXHAUSTED) and transient (5xx / gRPC UNAVAILABLE) responses. Other 4xx errors are
// never retried. Set it on [NewClientParams] or [NewClientBaseParams] to enable retries on both the
// REST (control plane, inference, REST data plane) and gRPC (data plane) clients; a nil policy
// disables retries. [AdminClient] has no RetryPolicy field; pass [NewRetryHTTPClient] as
// [NewAdminClientParams].RestClient instead.
//
// For REST, 429 is retried unless its reason is [ReasonMonthlyLimitExceeded]; 5xx and transport
// errors are retried only for idempotent methods (GET, PUT, DELETE), to avoid duplicating
// non-idempotent operations. 501 is never retried. Calls that use POST, which
// includes document and record operations, imports, Embed, Rerank, and index creation, are
// therefore retried only on 429. A Retry-After header on a retryable REST response replaces the
// computed backoff, capped at MaxDelay. A REST data-plane 2xx response that carries an error in its
// grpc-status header is never retried, even when the SDK reports it as a 503 or 429.
//
// gRPC data-plane calls (upsert, query, fetch, update, delete, stats, namespaces, and namespace
// aliases) are retried on RESOURCE_EXHAUSTED and UNAVAILABLE regardless of method, so a retried
// write may be applied twice.
// gRPC retries don't consult Retry-After or the error's reason.
type RetryPolicy struct {
	// MaxRetries is the number of retries after the initial attempt. 0 disables retries.
	MaxRetries int
	// BaseDelay is the upper bound of the first retry's delay. Each retry waits a random duration
	// between 0 and min(BaseDelay*BackoffMultiplier^n, MaxDelay), so a retry can happen
	// immediately. Required when MaxRetries > 0, and must be <= MaxDelay.
	BaseDelay time.Duration
	// MaxDelay is the upper bound on any single backoff. Required when MaxRetries > 0.
	MaxDelay time.Duration
	// BackoffMultiplier is the growth factor applied to the delay bound each attempt. Must be finite and >= 1
	// when MaxRetries > 0 (2 is typical).
	BackoffMultiplier float64
}

// DefaultRetryPolicy returns a sensible default: 3 retries, 500ms base delay,
// 30s cap, doubling each attempt.
func DefaultRetryPolicy() *RetryPolicy {
	return &RetryPolicy{
		MaxRetries:        3,
		BaseDelay:         500 * time.Millisecond,
		MaxDelay:          30 * time.Second,
		BackoffMultiplier: 2,
	}
}

func (p *RetryPolicy) validate() error {
	if p == nil {
		return nil
	}
	if p.MaxRetries < 0 {
		return fmt.Errorf("RetryPolicy.MaxRetries must be >= 0, got %d", p.MaxRetries)
	}
	if p.MaxRetries == 0 {
		return nil
	}
	if p.BaseDelay <= 0 {
		return fmt.Errorf("RetryPolicy.BaseDelay must be > 0 when MaxRetries > 0")
	}
	if p.MaxDelay <= 0 {
		return fmt.Errorf("RetryPolicy.MaxDelay must be > 0 when MaxRetries > 0")
	}
	if p.BaseDelay > p.MaxDelay {
		return fmt.Errorf("RetryPolicy.BaseDelay (%s) must be <= MaxDelay (%s)", p.BaseDelay, p.MaxDelay)
	}
	if math.IsNaN(p.BackoffMultiplier) || math.IsInf(p.BackoffMultiplier, 0) || p.BackoffMultiplier < 1 {
		return fmt.Errorf("RetryPolicy.BackoffMultiplier must be finite and >= 1, got %v", p.BackoffMultiplier)
	}
	return nil
}

// NewRetryHTTPClient returns an *http.Client that retries per policy. If base is
// provided its settings are preserved and its transport is wrapped; otherwise a new
// client is created. A nil policy uses [DefaultRetryPolicy].
//
// Retries and backoff waits happen inside the transport, so base.Timeout covers all attempts
// combined. Request bodies are buffered in memory so they can be replayed.
func NewRetryHTTPClient(policy *RetryPolicy, base *http.Client) *http.Client {
	if policy == nil {
		policy = DefaultRetryPolicy()
	}
	client := &http.Client{}
	if base != nil {
		*client = *base
	}
	client.Transport = &retryTransport{policy: policy, base: client.Transport}
	return client
}

// retryTransport wraps an http.RoundTripper, retrying rate-limit and transient responses.
type retryTransport struct {
	policy *RetryPolicy
	base   http.RoundTripper
}

// RoundTrip implements http.RoundTripper.
func (t *retryTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}

	// Buffer the body once so it can be replayed on each attempt.
	var body []byte
	if req.Body != nil {
		var err error
		if body, err = io.ReadAll(req.Body); err != nil {
			return nil, err
		}
		_ = req.Body.Close()
	}

	var resp *http.Response
	var err error
	for attempt := 0; ; attempt++ {
		attemptReq := req.Clone(req.Context())
		if body != nil {
			attemptReq.Body = io.NopCloser(bytes.NewReader(body))
			attemptReq.ContentLength = int64(len(body))
		}

		resp, err = base.RoundTrip(attemptReq)

		// Stop on cancellation regardless of the error.
		if req.Context().Err() != nil {
			return resp, err
		}
		if !t.shouldRetry(attempt, req.Method, resp, err) {
			return resp, err
		}

		delay := t.backoff(attempt, retryAfterDelay(resp))
		drainResponse(resp)
		if !wait(req.Context(), delay) {
			return nil, req.Context().Err()
		}
	}
}

func (t *retryTransport) shouldRetry(attempt int, method string, resp *http.Response, err error) bool {
	if attempt >= t.policy.MaxRetries {
		return false
	}
	if err != nil {
		return isIdempotent(method) // transport error: only safe to replay idempotent requests
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		// A monthly limit won't reset before the retries run out.
		return !isMonthlyLimitResponse(resp)
	}
	if resp.StatusCode == http.StatusNotImplemented {
		return false // the server will answer every attempt the same way
	}
	if resp.StatusCode >= 500 {
		return isIdempotent(method) // transient server error
	}
	return false
}

const maxRetryPeekBytes = 64 << 10

// isMonthlyLimitResponse puts the bytes it reads back, so the caller still reads the whole body.
func isMonthlyLimitResponse(resp *http.Response) bool {
	if resp.Body == nil || resp.Body == http.NoBody {
		return false
	}
	peek, err := io.ReadAll(io.LimitReader(resp.Body, maxRetryPeekBytes))
	resp.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(peek), resp.Body), resp.Body}
	if err != nil {
		return false
	}
	return errorBodyReason(peek) == ReasonMonthlyLimitExceeded
}

func errorBodyReason(body []byte) string {
	var errorResponse struct {
		Error struct {
			Reason string `json:"reason"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &errorResponse) == nil && errorResponse.Error.Reason != "" {
		return errorResponse.Error.Reason
	}
	if status, ok := decodeRpcStatus(body); ok {
		var details []any
		if json.Unmarshal(status.Details, &details) == nil {
			reason, _, _ := rpcStatusErrorInfo(details)
			return reason
		}
	}
	return ""
}

// isIdempotent reports whether an HTTP method is safe to retry after the server may
// have processed the request.
func isIdempotent(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodPut, http.MethodDelete, http.MethodTrace:
		return true
	}
	return false
}

// backoff returns the wait before the next attempt: the Retry-After hint if present, else
// exponential growth with full jitter. Either way the wait is capped at MaxDelay.
func (t *retryTransport) backoff(attempt int, retryAfter time.Duration) time.Duration {
	if retryAfter > 0 {
		return min(retryAfter, t.policy.MaxDelay)
	}
	d := float64(t.policy.BaseDelay) * math.Pow(t.policy.BackoffMultiplier, float64(attempt))
	if d > float64(t.policy.MaxDelay) {
		d = float64(t.policy.MaxDelay)
	}
	if d <= 0 {
		return 0
	}
	return time.Duration(rand.Int63n(int64(d) + 1))
}

// retryAfterDelay parses a Retry-After header in either delta-seconds or HTTP-date
// form; 0 if absent, unparseable, or in the past.
func retryAfterDelay(resp *http.Response) time.Duration {
	if resp == nil {
		return 0
	}
	v := resp.Header.Get("Retry-After")
	if v == "" {
		return 0
	}
	if secs, err := strconv.Atoi(v); err == nil {
		if secs < 0 {
			return 0
		}
		return time.Duration(secs) * time.Second
	}
	if when, err := http.ParseTime(v); err == nil {
		if d := time.Until(when); d > 0 {
			return d
		}
	}
	return 0
}

func drainResponse(resp *http.Response) {
	if resp == nil || resp.Body == nil {
		return
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
}

// wait sleeps for d or until ctx is cancelled; returns false if cancelled.
func wait(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// RetryDialOptions returns gRPC dial options enabling built-in retries for the data
// plane per policy, keyed on RESOURCE_EXHAUSTED and UNAVAILABLE. A nil policy uses
// [DefaultRetryPolicy]. Returns nil when the policy disables retries. The per-call
// attempt limit is set to MaxRetries+1 (gRPC otherwise caps attempts at 5).
func RetryDialOptions(policy *RetryPolicy) []grpc.DialOption {
	if policy == nil {
		policy = DefaultRetryPolicy()
	}
	cfg := buildRetryServiceConfig(policy)
	if cfg == "" {
		return nil
	}
	return []grpc.DialOption{
		grpc.WithDefaultServiceConfig(cfg),
		grpc.WithMaxCallAttempts(policy.MaxRetries + 1),
	}
}

// buildRetryServiceConfig renders a gRPC service config for the VectorService and
// NamespaceAliasService, or "" if the policy allows fewer than 2 attempts (retries disabled).
func buildRetryServiceConfig(policy *RetryPolicy) string {
	attempts := policy.MaxRetries + 1
	if attempts < 2 {
		return ""
	}
	return fmt.Sprintf(`{
  "methodConfig": [{
    "name": [{"service": "VectorService"}, {"service": "NamespaceAliasService"}],
    "retryPolicy": {
      "MaxAttempts": %d,
      "InitialBackoff": "%s",
      "MaxBackoff": "%s",
      "BackoffMultiplier": %v,
      "RetryableStatusCodes": ["RESOURCE_EXHAUSTED", "UNAVAILABLE"]
    }
  }]
}`, attempts, grpcDuration(policy.BaseDelay), grpcDuration(policy.MaxDelay), policy.BackoffMultiplier)
}

// grpcDuration formats a duration as protobuf JSON seconds (e.g. "0.5s", "30s").
func grpcDuration(d time.Duration) string {
	return strconv.FormatFloat(d.Seconds(), 'f', -1, 64) + "s"
}
