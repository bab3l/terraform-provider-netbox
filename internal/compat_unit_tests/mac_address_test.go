package compat_unit_tests

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion/netboxversiontest"
	"github.com/bab3l/terraform-provider-netbox/internal/resources"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// NetBox 4.2 made MAC addresses objects. Interfaces and VM interfaces show
// their primary one as mac_address and primary_mac_address.
func TestRecordedMACAddresses(t *testing.T) {
	const mac = "00:1B:44:11:3A:B7"
	fixtures := map[string]struct {
		newResource func() resource.Resource
		// want maps string attributes to the response fields they show.
		want func(response map[string]any) map[string]any
	}{
		"mac_address": {resources.NewMACAddressResource, func(r map[string]any) map[string]any {
			return map[string]any{"id": r["id"], "mac_address": mac, "assigned_object_type": "dcim.interface"}
		}},
		"interface_mac": {resources.NewInterfaceResource, func(r map[string]any) map[string]any {
			return map[string]any{"id": r["id"], "mac_address": mac, "primary_mac_address": r["primary_mac_address"].(map[string]any)["id"]}
		}},
		"vm_interface_mac": {resources.NewVMInterfaceResource, func(r map[string]any) map[string]any {
			return map[string]any{"id": r["id"], "mac_address": mac, "primary_mac_address": r["primary_mac_address"].(map[string]any)["id"]}
		}},
	}
	recorded := 0
	for _, series := range seriesDirs(t) {
		for fixture, tc := range fixtures {
			if _, err := os.Stat(filepath.Join("testdata", series, fixture+".json")); errors.Is(err, fs.ErrNotExist) {
				continue
			}
			recorded++
			t.Run(series+"/"+fixture, func(t *testing.T) {
				body := load(t, series, fixture)
				var response map[string]any
				if err := json.Unmarshal(body, &response); err != nil {
					t.Fatal(err)
				}
				state := readRecordedResource(t, tc.newResource().(resource.ResourceWithConfigure), series, body)
				for name, want := range tc.want(response) {
					var got types.String
					if diags := state.GetAttribute(context.Background(), path.Root(name), &got); diags.HasError() {
						t.Fatal(diags)
					}
					if id, ok := want.(float64); ok {
						encoded, _ := json.Marshal(int64(id))
						want = string(encoded)
					}
					if got.ValueString() != want {
						t.Errorf("%s = %s, want %q", name, got, want)
					}
				}
			})
		}
	}
	if recorded == 0 {
		t.Fatal("no recorded responses with MAC addresses")
	}
}

// readRecordedResource returns the state after r.Read got body as the response.
func readRecordedResource(t *testing.T, r resource.ResourceWithConfigure, series string, body []byte) tfsdk.State {
	t.Helper()
	ctx := context.Background()
	client := netboxversiontest.NewClient(t, series, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}))
	var configured resource.ConfigureResponse
	r.Configure(ctx, resource.ConfigureRequest{ProviderData: client}, &configured)
	var sch resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &sch)

	objectType := sch.Schema.Type().TerraformType(ctx).(tftypes.Object)
	values := map[string]tftypes.Value{}
	for name, attributeType := range objectType.AttributeTypes {
		values[name] = tftypes.NewValue(attributeType, nil)
	}
	values["id"] = tftypes.NewValue(tftypes.String, "1")
	state := tfsdk.State{Schema: sch.Schema, Raw: tftypes.NewValue(objectType, values)}
	resp := &resource.ReadResponse{State: state}
	r.Read(ctx, resource.ReadRequest{State: state}, resp)
	if resp.Diagnostics.HasError() {
		t.Fatal(resp.Diagnostics)
	}
	return resp.State
}
