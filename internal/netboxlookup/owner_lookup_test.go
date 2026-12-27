package netboxlookup

import (
	"context"
	"testing"
)

func TestLookupOwnerGroup(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		value, uri, body string
		want             int64 // 0 means an error
	}{
		"by ID":           {"7", "/api/users/owner-groups/7/", `{"id": 7, "name": "n", "url": "", "display": "", "member_count": 0}`, 7},
		"by name":         {"ops", "/api/users/owner-groups/?name=ops", `{"count": 1, "results": [{"id": 7, "name": "ops", "url": "", "display": "", "member_count": 0}]}`, 7},
		"starts as an ID": {"1st", "/api/users/owner-groups/?name=1st", `{"count": 1, "results": [{"id": 8, "name": "1st", "url": "", "display": "", "member_count": 0}]}`, 8},
		"no match":        {"ops", "/api/users/owner-groups/?name=ops", `{"count": 0, "results": []}`, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			id, diags := LookupOwnerGroup(context.Background(), lookupClient(t, tt.uri, tt.body), tt.value)
			checkLookup(t, id, diags.HasError(), tt.want)
		})
	}
}

func TestLookupOwner(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		value, uri, body string
		want             int64 // 0 means an error
	}{
		"by ID":           {"7", "/api/users/owners/7/", `{"id": 7, "name": "n", "url": "", "display": ""}`, 7},
		"by name":         {"ops", "/api/users/owners/?name=ops", `{"count": 1, "results": [{"id": 7, "name": "ops", "url": "", "display": ""}]}`, 7},
		"starts as an ID": {"1st", "/api/users/owners/?name=1st", `{"count": 1, "results": [{"id": 8, "name": "1st", "url": "", "display": ""}]}`, 8},
		"no match":        {"ops", "/api/users/owners/?name=ops", `{"count": 0, "results": []}`, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			id, diags := LookupOwner(context.Background(), lookupClient(t, tt.uri, tt.body), tt.value)
			checkLookup(t, id, diags.HasError(), tt.want)
		})
	}
}
