package netboxlookup

import (
	"context"
	"testing"
)

func TestLookupRackGroup(t *testing.T) {
	t.Parallel()

	const object = `{"id": 7, "name": "Row 1", "slug": "row-1", "url": "", "display": "", "rack_count": 0}`
	for name, tt := range map[string]struct {
		value, uri, body string
		want             int64 // 0 means an error
	}{
		"by ID":     {"7", "/api/dcim/rack-groups/7/", object, 7},
		"by slug":   {"row-1", "/api/dcim/rack-groups/?slug=row-1", `{"count": 1, "results": [` + object + `]}`, 7},
		"ambiguous": {"row-1", "/api/dcim/rack-groups/?slug=row-1", `{"count": 2, "results": [` + object + `, ` + object + `]}`, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			id, diags := LookupRackGroup(context.Background(), lookupClient(t, tt.uri, tt.body), tt.value)
			checkLookup(t, id, diags.HasError(), tt.want)
		})
	}
}

func TestLookupVirtualMachineType(t *testing.T) {
	t.Parallel()

	const object = `{"id": 7, "name": "Small", "slug": "small", "url": "", "display": "", "virtual_machine_count": 0}`
	for name, tt := range map[string]struct {
		value, uri, body string
		want             int64
	}{
		"by ID":   {"7", "/api/virtualization/virtual-machine-types/7/", object, 7},
		"by slug": {"small", "/api/virtualization/virtual-machine-types/?slug=small", `{"count": 1, "results": [` + object + `]}`, 7},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			id, diags := LookupVirtualMachineType(context.Background(), lookupClient(t, tt.uri, tt.body), tt.value)
			checkLookup(t, id, diags.HasError(), tt.want)
		})
	}
}

func TestLookupCableBundle(t *testing.T) {
	t.Parallel()

	const object = `{"id": 7, "name": "conduit", "url": "", "display": "", "cable_count": 0}`
	for name, tt := range map[string]struct {
		value, uri, body string
		want             int64 // 0 means an error
	}{
		"by ID":    {"7", "/api/dcim/cable-bundles/7/", object, 7},
		"by name":  {"conduit", "/api/dcim/cable-bundles/?name=conduit", `{"count": 1, "results": [` + object + `]}`, 7},
		"no match": {"conduit", "/api/dcim/cable-bundles/?name=conduit", `{"count": 0, "results": []}`, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			id, diags := LookupCableBundle(context.Background(), lookupClient(t, tt.uri, tt.body), tt.value)
			checkLookup(t, id, diags.HasError(), tt.want)
		})
	}
}
