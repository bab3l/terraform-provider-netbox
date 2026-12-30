package provider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	"github.com/hashicorp/terraform-plugin-framework/diag"
)

// testClient returns a client whose retry waits are recorded instead of slept.
func testClient(maxRetries int, waits *[]time.Duration) *http.Client {
	c := newHTTPClient(httpClientOptions{timeout: 5 * time.Second, maxRetries: maxRetries})
	rt := c.Transport.(*retryTransport)
	rt.sleep = func(_ context.Context, d time.Duration) error {
		*waits = append(*waits, d)
		return nil
	}
	return c
}

// statusSequence serves the given status codes in order, then 200, and
// records each request body.
func statusSequence(t *testing.T, codes []int, headers map[string]string) (*httptest.Server, *int32, *[]string) {
	t.Helper()
	var calls int32
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(b))
		n := atomic.AddInt32(&calls, 1)
		for k, v := range headers {
			w.Header().Set(k, v)
		}
		if int(n) <= len(codes) {
			w.WriteHeader(codes[n-1])
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)
	return srv, &calls, &bodies
}

func do(t *testing.T, c *http.Client, method, url, body string) int {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatalf("%s: %v", method, err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

func TestRetryTooManyRequestsForEveryMethodWithRetryAfter(t *testing.T) {
	srv, calls, bodies := statusSequence(t, []int{429, 429}, map[string]string{"Retry-After": "7"})
	var waits []time.Duration
	if got := do(t, testClient(3, &waits), http.MethodPost, srv.URL, `{"name":"x"}`); got != 200 {
		t.Fatalf("status %d, want 200", got)
	}
	if *calls != 3 {
		t.Fatalf("%d calls, want 3", *calls)
	}
	for i, b := range *bodies {
		if b != `{"name":"x"}` {
			t.Fatalf("attempt %d sent body %q; the body must be replayed", i+1, b)
		}
	}
	if len(waits) != 2 || waits[0] != 7*time.Second {
		t.Fatalf("waits %v, want two waits of 7s (Retry-After)", waits)
	}
}

func TestRetryServerErrorsOnlyForIdempotentMethods(t *testing.T) {
	for _, tc := range []struct {
		method    string
		wantCalls int32
		wantCode  int
	}{
		{http.MethodGet, 3, 200},
		{http.MethodPut, 3, 200},
		{http.MethodDelete, 3, 200},
		{http.MethodPost, 1, 503},
		{http.MethodPatch, 3, 200},
	} {
		t.Run(tc.method, func(t *testing.T) {
			srv, calls, _ := statusSequence(t, []int{503, 502}, nil)
			var waits []time.Duration
			if got := do(t, testClient(3, &waits), tc.method, srv.URL, "{}"); got != tc.wantCode {
				t.Fatalf("status %d, want %d", got, tc.wantCode)
			}
			if *calls != tc.wantCalls {
				t.Fatalf("%d calls, want %d", *calls, tc.wantCalls)
			}
		})
	}
}

func TestRetryGivesUpAfterMaxRetriesWithExponentialBackoff(t *testing.T) {
	srv, calls, _ := statusSequence(t, []int{503, 503, 503, 503, 503}, nil)
	var waits []time.Duration
	if got := do(t, testClient(2, &waits), http.MethodGet, srv.URL, ""); got != 503 {
		t.Fatalf("status %d, want the last 503", got)
	}
	if *calls != 3 {
		t.Fatalf("%d calls, want 3 (1 + 2 retries)", *calls)
	}
	if len(waits) != 2 || waits[0] != time.Second || waits[1] != 2*time.Second {
		t.Fatalf("waits %v, want [1s 2s]", waits)
	}
}

func TestNoRetryForClientErrors(t *testing.T) {
	srv, calls, _ := statusSequence(t, []int{400, 404}, nil)
	var waits []time.Duration
	if got := do(t, testClient(3, &waits), http.MethodGet, srv.URL, ""); got != 400 || *calls != 1 {
		t.Fatalf("status %d after %d calls, want 400 after 1", got, *calls)
	}
}

func TestRetryDisabledWithZeroRetries(t *testing.T) {
	srv, calls, _ := statusSequence(t, []int{429}, nil)
	var waits []time.Duration
	if got := do(t, testClient(0, &waits), http.MethodGet, srv.URL, ""); got != 429 || *calls != 1 {
		t.Fatalf("status %d after %d calls, want 429 after 1", got, *calls)
	}
}

func TestInsecureSkipsCertificateVerification(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	defer srv.Close()

	verifying := newHTTPClient(httpClientOptions{timeout: 5 * time.Second})
	if resp, err := verifying.Get(srv.URL); err == nil {
		_ = resp.Body.Close()
		t.Fatal("self-signed certificate accepted without insecure")
	}
	insecure := newHTTPClient(httpClientOptions{insecure: true, timeout: 5 * time.Second})
	resp, err := insecure.Get(srv.URL)
	if err != nil {
		t.Fatalf("insecure client rejected self-signed certificate: %v", err)
	}
	_ = resp.Body.Close()
}

func statusServer(t *testing.T, version string) *netbox.APIClient {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/status/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"netbox-version": version})
	}))
	t.Cleanup(srv.Close)
	cfg := netbox.NewConfiguration()
	cfg.Servers = netbox.ServerConfigurations{{URL: srv.URL}}
	return netbox.NewAPIClient(cfg)
}

func TestCheckNetBoxVersionRecordsVersionAndWarnsOutsideSupportedRange(t *testing.T) {
	supported := netboxversion.Supported
	before := netboxversion.Version{Major: supported.Min.Major, Minor: supported.Min.Minor - 1}
	after := netboxversion.Version{Major: supported.Max.Major, Minor: supported.Max.Minor + 1}
	for _, tc := range []struct {
		reported string
		want     netboxversion.Version
		warn     bool
	}{
		{supported.Min.String() + ".0", supported.Min, false},
		{supported.Max.String() + ".9-Docker-5.1.2", supported.Max, false},
		{"v" + supported.Max.String() + ".2-beta1", supported.Max, false},
		{before.String() + ".3", before, true},
		{after.String() + ".0", after, true},
		{"3.7.8", netboxversion.Version{Major: 3, Minor: 7}, true},
	} {
		t.Run(tc.reported, func(t *testing.T) {
			var diags diag.Diagnostics
			client := statusServer(t, tc.reported)
			checkNetBoxVersion(context.Background(), client, &diags)
			if got, known := netboxversion.Of(client); !known || got != tc.want {
				t.Errorf("recorded version %s, %v; want %s", got, known, tc.want)
			}
			if !tc.warn {
				if len(diags) != 0 {
					t.Fatalf("supported version produced diagnostics: %v", diags)
				}
				return
			}
			if diags.WarningsCount() != 1 || diags.HasError() {
				t.Fatalf("diagnostics %v, want exactly one warning", diags)
			}
			detail := diags.Warnings()[0].Detail()
			if !strings.Contains(detail, tc.reported) || !strings.Contains(detail, supported.String()) {
				t.Fatalf("warning should name the server's and the supported version: %s", detail)
			}
		})
	}
}

func TestCheckNetBoxVersionWarnsAboutUnrecognisedVersion(t *testing.T) {
	var diags diag.Diagnostics
	client := statusServer(t, "development")
	checkNetBoxVersion(context.Background(), client, &diags)
	if diags.WarningsCount() != 1 || diags.HasError() {
		t.Fatalf("diagnostics %v, want exactly one warning", diags)
	}
	if _, known := netboxversion.Of(client); known {
		t.Fatal("an unrecognised version must stay unknown")
	}

	diags = nil
	checkNetBoxVersion(context.Background(), statusServer(t, ""), &diags)
	if len(diags) != 0 {
		t.Fatalf("a missing version produced diagnostics: %v", diags)
	}
}

func TestCheckNetBoxVersionNeverFailsWhenStatusUnavailable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()
	cfg := netbox.NewConfiguration()
	cfg.Servers = netbox.ServerConfigurations{{URL: srv.URL}}

	var diags diag.Diagnostics
	client := netbox.NewAPIClient(cfg)
	checkNetBoxVersion(context.Background(), client, &diags)
	if _, known := netboxversion.Of(client); known {
		t.Fatal("the version must stay unknown")
	}
	if len(diags) != 0 {
		t.Fatalf("unavailable status endpoint produced diagnostics: %v", diags)
	}
}

// NetBox answers a deletion with an error 500 if a worker process has an outdated
// state of a plugin. Another worker, on another connection, can do it.
func TestRetryOutdatedWorker(t *testing.T) {
	const outdated = `{"error": "relation \"custom_objects_54\" does not exist\nLINE 1: ...", "exception": "ProgrammingError"}`
	for name, tt := range map[string]struct {
		method, body          string
		failures, retries     int
		wantStatus, wantCalls int
		wantWait              time.Duration
		wantBodyIn            bool
	}{
		"deletion":        {method: http.MethodDelete, body: outdated, failures: 5, retries: 1, wantStatus: 204, wantCalls: 6, wantWait: outdatedRetryWait},
		"never succeeds":  {method: http.MethodDelete, body: outdated, failures: 99, retries: 1, wantStatus: 500, wantCalls: maxOutdatedRetries + 1, wantWait: outdatedRetryWait, wantBodyIn: true},
		"retries are off": {method: http.MethodDelete, body: outdated, failures: 99, retries: 0, wantStatus: 500, wantCalls: 1, wantBodyIn: true},
		"another error":   {method: http.MethodDelete, body: `{"error": "x"}`, failures: 99, retries: 1, wantStatus: 500, wantCalls: 1, wantBodyIn: true},
		"another method":  {method: http.MethodPost, body: outdated, failures: 99, retries: 1, wantStatus: 500, wantCalls: 1, wantBodyIn: true},
	} {
		t.Run(name, func(t *testing.T) {
			connections, calls := map[string]bool{}, 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				connections[r.RemoteAddr] = true
				if calls++; calls > tt.failures {
					w.WriteHeader(http.StatusNoContent)
					return
				}
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = io.WriteString(w, tt.body)
			}))
			t.Cleanup(srv.Close)
			var waits []time.Duration
			req, err := http.NewRequest(tt.method, srv.URL, nil)
			if err != nil {
				t.Fatal(err)
			}
			resp, err := testClient(tt.retries, &waits).Do(req)
			if err != nil {
				t.Fatal(err)
			}
			body, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode != tt.wantStatus || calls != tt.wantCalls || len(connections) != tt.wantCalls {
				t.Errorf("status %d after %d calls on %d connections, want %d after %d", resp.StatusCode, calls, len(connections), tt.wantStatus, tt.wantCalls)
			}
			if tt.wantBodyIn && string(body) != tt.body {
				t.Errorf("body %q, want %q", body, tt.body)
			}
			for _, wait := range waits {
				if wait != tt.wantWait {
					t.Errorf("waited %s, want %s", wait, tt.wantWait)
				}
			}
		})
	}
}
