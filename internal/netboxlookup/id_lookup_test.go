package netboxlookup

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/bab3l/go-netbox"
)

// lookupClient returns a client for a server that answers one path (with its
// query) and reports 404 for everything else.
func lookupClient(t *testing.T, wantURI, body string) *netbox.APIClient {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.RequestURI() != wantURI {
			t.Errorf("request for %s, want %s", r.URL.RequestURI(), wantURI)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = fmt.Fprint(w, body)
	}))
	t.Cleanup(server.Close)
	cfg := netbox.NewConfiguration()
	cfg.Servers = netbox.ServerConfigurations{{URL: server.URL}}
	return netbox.NewAPIClient(cfg)
}

func TestLookupProviderNetwork(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		value, uri, body string
		want             int64 // 0 means an error
	}{
		"by ID":           {"2147483647", "/api/circuits/provider-networks/2147483647/", `{"id": 2147483647, "name": "n"}`, 2147483647},
		"large number":    {"3000000000", "/api/circuits/provider-networks/?name=3000000000", `{"count": 1, "results": [{"id": 7, "name": "3000000000"}]}`, 7},
		"by name":         {"net", "/api/circuits/provider-networks/?name=net", `{"count": 1, "results": [{"id": 7, "name": "net"}]}`, 7},
		"starts as an ID": {"1st-net", "/api/circuits/provider-networks/?name=1st-net", `{"count": 1, "results": [{"id": 8, "name": "1st-net"}]}`, 8},
		"no match":        {"net", "/api/circuits/provider-networks/?name=net", `{"count": 0, "results": []}`, 0},
		"ambiguous":       {"net", "/api/circuits/provider-networks/?name=net", `{"count": 2, "results": [{"id": 7, "name": "net"}, {"id": 8, "name": "net"}]}`, 0},
		"invalid reply":   {"net", "/api/circuits/provider-networks/?name=net", `[`, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			id, diags := LookupProviderNetwork(context.Background(), lookupClient(t, tt.uri, tt.body), tt.value)
			checkLookup(t, id, diags.HasError(), tt.want)
		})
	}
}

// Rear port template names are only unique within a device or module type.
func TestLookupRearPortTemplateByNameIsScoped(t *testing.T) {
	t.Parallel()

	parent := int64(5)
	body := `{"count": 1, "results": [{"id": 9, "name": "rear"}]}`
	const path = "/api/dcim/rear-port-templates/"

	id, diags := LookupRearPortTemplate(context.Background(), lookupClient(t, path+"?device_type_id=5&name=rear", body), "rear", &parent, nil)
	checkLookup(t, id, diags.HasError(), 9)
	id, diags = LookupRearPortTemplate(context.Background(), lookupClient(t, path+"?module_type_id=5&name=rear", body), "rear", nil, &parent)
	checkLookup(t, id, diags.HasError(), 9)
}

func checkLookup(t *testing.T, id *int64, failed bool, want int64) {
	t.Helper()
	switch {
	case want == 0:
		if !failed || id != nil {
			t.Errorf("got ID %v, want an error", id)
		}
	case failed || id == nil:
		t.Errorf("lookup failed, want ID %d", want)
	case *id != want:
		t.Errorf("ID = %d, want %d", *id, want)
	}
}
