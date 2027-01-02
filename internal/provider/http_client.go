package provider

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/bab3l/terraform-provider-netbox/internal/plugins"
)

const (
	defaultRequestTimeout = 60 * time.Second
	defaultMaxRetries     = 3
	maxRetryBackoff       = 30 * time.Second

	// Each attempt reaches some worker process of NetBox. Even if two of three
	// are outdated, this many attempts all fail only once in about 5000 times.
	maxOutdatedRetries = 20
	outdatedRetryWait  = 250 * time.Millisecond
)

// httpClientOptions configures the HTTP client the NetBox API client uses.
type httpClientOptions struct {
	insecure   bool
	timeout    time.Duration
	maxRetries int
}

// newHTTPClient returns an HTTP client with the configured TLS verification,
// per-request timeout and retry policy (see retryTransport).
func newHTTPClient(opts httpClientOptions) *http.Client {
	base := http.DefaultTransport.(*http.Transport).Clone()
	if opts.insecure {
		base.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // opt-in via the insecure setting
	}
	return &http.Client{
		Timeout:       opts.timeout,
		CheckRedirect: checkRedirect,
		Transport: &retryTransport{
			next:       base,
			maxRetries: opts.maxRetries,
			sleep:      sleepContext,
		},
	}
}

// checkRedirect follows redirects like Go does by default, except for two kinds
// that could reveal secrets: from https to http, which would send the API token
// unencrypted, and to another host if the request has a body. Go itself leaves
// out the token if the host changes, but not the body.
func checkRedirect(req *http.Request, via []*http.Request) error {
	first, last := via[0], via[len(via)-1]
	switch {
	case len(via) >= 10:
		return errors.New("stopped after 10 redirects")
	case last.URL.Scheme == "https" && req.URL.Scheme != "https":
		return fmt.Errorf("refused a redirect from https to %s://%s, which would send the API token unencrypted; check server_url and the proxy in front of NetBox", req.URL.Scheme, req.URL.Host)
	case req.Body != nil && !strings.EqualFold(req.URL.Hostname(), first.URL.Hostname()):
		return fmt.Errorf("refused to send the data of a %s request to another host, %s; if that is NetBox, use it as server_url", req.Method, req.URL.Host)
	}
	return nil
}

// retryTransport retries requests that NetBox did not process, or that are
// safe to repeat:
//
//   - 429 Too Many Requests, for every method (the request was rejected before
//     it was handled), honouring Retry-After;
//   - 502, 503 and 504, and transport errors such as connection resets, only for
//     idempotent methods (GET, HEAD, OPTIONS, PUT, PATCH, DELETE). POST is not
//     retried, because the first attempt may have been applied. PATCH isn't
//     idempotent in general, but the provider's requests only set fields to
//     fixed values, so repeating one has no further effect;
//   - 500 for an idempotent method, if PostgreSQL reported a deadlock. It has
//     then rolled back the transaction, which may work the next time;
//   - 500 for a DELETE, if one of NetBox's worker processes failed because of an
//     outdated state of a plugin (see plugins.OutdatedWorker). NetBox has rolled
//     it back, and another worker can do it. This has its own limit and a short,
//     fixed wait, unless retries are turned off.
//
// Backoff is exponential (1s, 2s, 4s, ... capped at 30s) unless Retry-After
// says otherwise. A request whose body cannot be replayed is not retried.
type retryTransport struct {
	next       http.RoundTripper
	maxRetries int
	sleep      func(context.Context, time.Duration) error
}

func (t *retryTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	outdated := 0
	for attempt := 0; ; attempt++ {
		resp, err := t.next.RoundTrip(req)
		for err == nil && t.maxRetries > 0 && outdated < maxOutdatedRetries && isOutdatedWorker(req, resp) {
			outdated++
			_ = resp.Body.Close()
			// A connection stays with its worker.
			if pool, ok := t.next.(interface{ CloseIdleConnections() }); ok {
				pool.CloseIdleConnections()
			}
			if serr := t.sleep(req.Context(), outdatedRetryWait); serr != nil {
				return nil, serr
			}
			resp, err = t.next.RoundTrip(req)
		}
		if attempt >= t.maxRetries || !t.shouldRetry(req, resp, err) {
			return resp, err
		}
		if req.Body != nil && req.GetBody == nil {
			return resp, err
		}
		wait := backoff(attempt, resp)
		if resp != nil {
			// Drain and close so the connection can be reused.
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
			_ = resp.Body.Close()
		}
		if serr := t.sleep(req.Context(), wait); serr != nil {
			return nil, serr
		}
		if req.GetBody != nil {
			body, berr := req.GetBody()
			if berr != nil {
				return nil, berr
			}
			req = req.Clone(req.Context())
			req.Body = body
		}
	}
}

// isOutdatedWorker reports whether another worker process can do a deletion.
func isOutdatedWorker(req *http.Request, resp *http.Response) bool {
	if req.Method != http.MethodDelete || resp.StatusCode != http.StatusInternalServerError || req.Body != nil && req.Body != http.NoBody {
		return false
	}
	return plugins.OutdatedWorker(peekBody(resp))
}

// isDeadlock reports whether PostgreSQL ended a request because it and another
// one were waiting for each other.
func isDeadlock(resp *http.Response) bool {
	return strings.Contains(peekBody(resp), "deadlock detected")
}

// peekBody reads the start of the body and puts it back.
func peekBody(resp *http.Response) string {
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	resp.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(body), resp.Body), resp.Body}
	if err != nil {
		return ""
	}
	return string(body)
}

func (t *retryTransport) shouldRetry(req *http.Request, resp *http.Response, err error) bool {
	if req.Context().Err() != nil {
		return false
	}
	if err != nil {
		return isIdempotent(req.Method)
	}
	switch resp.StatusCode {
	case http.StatusTooManyRequests:
		return true
	case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return isIdempotent(req.Method)
	case http.StatusInternalServerError:
		return isIdempotent(req.Method) && isDeadlock(resp)
	}
	return false
}

func isIdempotent(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	}
	return false
}

func backoff(attempt int, resp *http.Response) time.Duration {
	if resp != nil {
		if s := resp.Header.Get("Retry-After"); s != "" {
			if secs, err := strconv.Atoi(s); err == nil && secs >= 0 {
				return min(time.Duration(secs)*time.Second, maxRetryBackoff)
			}
			if when, err := http.ParseTime(s); err == nil {
				return min(max(time.Until(when), 0), maxRetryBackoff)
			}
		}
	}
	return min(time.Duration(math.Pow(2, float64(attempt)))*time.Second, maxRetryBackoff)
}

func sleepContext(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
