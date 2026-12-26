// Package netboxversiontest builds API clients for unit tests of
// version-dependent code.
package netboxversiontest

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
)

// NewClient returns a client that the provider treats as connected to the given
// NetBox release, e.g. "4.2" or "4.2.9". An empty version means unknown.
//
// Requests go to handler, which can check them and answer with a recorded
// response. With a nil handler, any request fails the test.
func NewClient(t testing.TB, version string, handler http.Handler) *netbox.APIClient {
	t.Helper()
	if handler == nil {
		handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusNotImplemented)
		})
	}
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	cfg := netbox.NewConfiguration()
	cfg.Servers = netbox.ServerConfigurations{{URL: srv.URL}}
	client := netbox.NewAPIClient(cfg)
	if version != "" {
		v, err := netboxversion.Parse(version)
		if err != nil {
			t.Fatal(err)
		}
		netboxversion.Register(client, v)
	}
	return client
}
