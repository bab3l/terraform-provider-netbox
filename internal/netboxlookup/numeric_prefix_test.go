package netboxlookup

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bab3l/go-netbox"
	"github.com/hashicorp/terraform-plugin-framework/diag"
)

type fakeObject int32

func (o fakeObject) GetId() int32 { return int32(o) }

type fakeBrief struct{ ID int32 }

// digitSlug is the slug of object 2; its leading digits are the ID of object 1.
const digitSlug = "1-switch"

// digitConfig knows object 1, and object 2 with the slug "1-switch". ID 500
// fails the way an unavailable server does.
func digitConfig() LookupConfig[fakeObject, fakeBrief] {
	return LookupConfig[fakeObject, fakeBrief]{
		ResourceName: "Thing",
		RetrieveByID: func(_ context.Context, id int32) (fakeObject, *http.Response, error) {
			switch id {
			case 1, 2:
				return fakeObject(id), &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
			case 500:
				return 0, nil, errors.New("connection refused")
			default:
				return 0, &http.Response{StatusCode: http.StatusNotFound, Body: http.NoBody}, errors.New("404 Not Found")
			}
		},
		ListBySlug: func(_ context.Context, slug string) ([]fakeObject, *http.Response, error) {
			ok := &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}
			if slug == digitSlug {
				return []fakeObject{2}, ok, nil
			}
			return nil, ok, nil
		},
		ToBriefRequest: func(o fakeObject) fakeBrief { return fakeBrief{ID: o.GetId()} },
	}
}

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

// A slug that starts with digits is a slug, not the ID those digits spell.
func TestLookupSlugStartingWithDigits(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	brief, diags := GenericLookup(ctx, digitSlug, digitConfig())
	if diags.HasError() || brief.ID != 2 {
		t.Errorf("GenericLookup = %v, %v; want ID 2", brief, diags)
	}
	id, diags := GenericLookupID(ctx, digitSlug, digitConfig(), fakeObject.GetId)
	if diags.HasError() || id != 2 {
		t.Errorf("GenericLookupID = %d, %v; want ID 2", id, diags)
	}

	// Without an object of that slug the lookup fails; it must not settle for ID 1.
	for _, value := range []string{"1-router", "1 ", " 1", "+1", "1.0", "1_0"} {
		if brief, diags := GenericLookup(ctx, value, digitConfig()); !diags.HasError() {
			t.Errorf("GenericLookup(%q) = %v, want an error", value, brief)
		}
	}
}

func TestLookupProviderAccountStartingWithDigits(t *testing.T) {
	t.Parallel()
	client := lookupClient(t, "/api/circuits/provider-accounts/?account=1234-5678&provider_id=3",
		`{"count": 1, "results": [{"id": 7, "url": "", "display": "", "account": "1234-5678", "provider": {"id": 3, "url": "", "display": "", "name": "p", "slug": "p"}}]}`)
	account, diags := LookupProviderAccount(context.Background(), client, 3, "1234-5678")
	if diags.HasError() || account.GetAccount() != "1234-5678" {
		t.Errorf("LookupProviderAccount = %v, %v; want account 1234-5678", account, diags)
	}
}

func TestLookupCircuitGroupStartingWithDigits(t *testing.T) {
	t.Parallel()
	client := lookupClient(t, "/api/circuits/circuit-groups/?slug=10g-links",
		`{"count": 1, "results": [{"id": 7, "name": "10G", "slug": "10g-links"}]}`)
	group, diags := LookupCircuitGroup(context.Background(), client, "10g-links")
	if diags.HasError() || group.GetId() != 7 {
		t.Errorf("LookupCircuitGroup = %v, %v; want ID 7", group, diags)
	}
}

// A value of digits only is an ID. When no object has that ID, the error says
// so, and nothing is looked up by name instead.
func TestLookupAllDigitsIsAnID(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	config := digitConfig()
	config.ListBySlug = func(context.Context, string) ([]fakeObject, *http.Response, error) {
		t.Error("a value of digits only was looked up as a slug")
		return nil, nil, nil
	}
	_, lookupDiags := GenericLookup(ctx, "42", config)
	_, lookupIDDiags := GenericLookupID(ctx, "42", config, fakeObject.GetId)
	for name, diags := range map[string]diag.Diagnostics{"GenericLookup": lookupDiags, "GenericLookupID": lookupIDDiags} {
		if !diags.HasError() || !containsHint(diags) {
			t.Errorf("%s: %v; want an error that explains that 42 is an ID", name, diags)
		}
	}

	// Another failure says nothing about how the value was read.
	if _, diags := GenericLookup(ctx, "500", config); !diags.HasError() || containsHint(diags) {
		t.Errorf("server failure: %v; want an error without the hint", diags)
	}
}

func containsHint(diags diag.Diagnostics) bool {
	return strings.Contains(diags[0].Detail(), "only digits")
}
