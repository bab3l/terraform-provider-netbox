package netboxlookup

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
)

// digitSlug is the slug of object 2; its leading digits are the ID of object 1.
const digitSlug = "1-switch"

// digitConfig knows object 1, and object 2 with the slug "1-switch".
func digitConfig() LookupConfig[fakeObject] {
	config := fakeConfig()
	config.ListBySlug = func(_ context.Context, slug string) ([]fakeObject, *http.Response, error) {
		ok := &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}
		if slug == digitSlug {
			return []fakeObject{2}, ok, nil
		}
		return nil, ok, nil
	}
	return config
}

// A slug that starts with digits is a slug, not the ID those digits spell.
func TestLookupSlugStartingWithDigits(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	id, diags := GenericLookup(ctx, digitSlug, digitConfig())
	checkLookup(t, id, diags.HasError(), 2)

	value, diags := GenericLookupID(ctx, digitSlug, digitConfig(), fakeObject.GetId)
	checkLookup(t, &value, diags.HasError(), 2)

	value, found, diags := ResolveID(ctx, digitSlug, digitConfig())
	checkLookup(t, &value, diags.HasError() || !found, 2)

	for objectID, want := range map[int64]bool{1: false, 2: true} {
		if got, diags := NamesID(ctx, digitSlug, objectID, digitConfig()); got != want || diags.HasError() {
			t.Errorf("NamesID(%q, %d) = %t, %v; want %t", digitSlug, objectID, got, diags, want)
		}
	}

	// Without an object of that slug the lookup fails; it must not settle for ID 1.
	for _, value := range []string{"1-router", "1 ", " 1", "+1", "1.0", "1_0"} {
		id, diags := GenericLookup(ctx, value, digitConfig())
		checkLookup(t, id, diags.HasError(), 0)
	}
}

// A number that no 32-bit ID can be is a slug or name, as it was in 0.1.x. The
// objects found may still have larger IDs.
func TestLookupLargeNumberIsNotAnID(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	const cid, uri = "9876543210", "/api/circuits/circuits/?cid=9876543210"
	const body = `{"count": 1, "results": [{"id": 3000000000, "cid": "9876543210"}]}`
	id, diags := LookupCircuit(ctx, lookupClient(t, uri, body), cid)
	checkLookup(t, id, diags.HasError(), 3000000000)

	config := CircuitLookupConfig(lookupClient(t, uri, body))
	value, found, diags := ResolveID(ctx, cid, config)
	checkLookup(t, &value, diags.HasError() || !found, 3000000000)
	if named, diags := NamesID(ctx, cid, 3000000000, config); !named || diags.HasError() {
		t.Errorf("NamesID = %t, %v; want true", named, diags)
	}

	account, diags := LookupProviderAccount(ctx, lookupClient(t, "/api/circuits/provider-accounts/?account=9876543210&provider_id=3",
		`{"count": 1, "results": [{"id": 7, "account": "9876543210"}]}`), 3, cid)
	checkLookup(t, account, diags.HasError(), 7)
}

func TestLookupProviderAccountStartingWithDigits(t *testing.T) {
	t.Parallel()
	client := lookupClient(t, "/api/circuits/provider-accounts/?account=1234-5678&provider_id=3",
		`{"count": 1, "results": [{"id": 7, "account": "1234-5678", "provider": {"id": 3, "name": "p", "slug": "p"}}]}`)
	id, diags := LookupProviderAccount(context.Background(), client, 3, "1234-5678")
	checkLookup(t, id, diags.HasError(), 7)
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
