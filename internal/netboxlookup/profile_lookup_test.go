package netboxlookup

import (
	"context"
	"testing"

	"github.com/bab3l/go-netbox"
	"github.com/hashicorp/terraform-plugin-framework/diag"
)

func TestLookupProfiles(t *testing.T) {
	t.Parallel()
	for path, lookup := range map[string]func(context.Context, *netbox.APIClient, string) (*int64, diag.Diagnostics){
		"/api/dcim/module-type-profiles/":      LookupModuleTypeProfile,
		"/api/extras/config-context-profiles/": LookupConfigContextProfile,
	} {
		for name, tt := range map[string]struct {
			value, query, body string
			want               int64 // 0 means an error
		}{
			"by ID":    {"7", "7/", `{"id": 7, "name": "CPU"}`, 7},
			"by name":  {"CPU", "?name=CPU", `{"count": 1, "results": [{"id": 7, "name": "CPU"}]}`, 7},
			"no match": {"CPU", "?name=CPU", `{"count": 0, "results": []}`, 0},
		} {
			t.Run(path+name, func(t *testing.T) {
				t.Parallel()
				id, diags := lookup(context.Background(), lookupClient(t, path+tt.query, tt.body), tt.value)
				checkLookup(t, id, diags.HasError(), tt.want)
			})
		}
	}

	// NetBox 4.4 returns the tags of config context profiles as slugs.
	id, diags := LookupConfigContextProfile(context.Background(),
		lookupClient(t, "/api/extras/config-context-profiles/?name=base", `{"count": 1, "results": [{"id": 7, "name": "base", "tags": ["a"]}]}`), "base")
	checkLookup(t, id, diags.HasError(), 7)
}
