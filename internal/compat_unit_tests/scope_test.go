package compat_unit_tests

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/datasources"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion/netboxversiontest"
	"github.com/bab3l/terraform-provider-netbox/internal/provider"
	"github.com/bab3l/terraform-provider-netbox/internal/resources"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// NetBox 4.2 replaced the site of prefixes and clusters with a scope. The
// resources and data sources report a site scope as site too, and any other
// scope only as scope_type and scope_id.
func TestRecordedScopes(t *testing.T) {
	const resourceID = "1"
	recorded := 0
	for _, series := range seriesDirs(t) {
		for _, object := range []string{"prefix", "cluster"} {
			for scope, scopeType := range map[string]string{"site": "dcim.site", "region": "dcim.region"} {
				fixture := object + "_scope_" + scope
				if _, err := os.Stat(filepath.Join("testdata", series, fixture+".json")); errors.Is(err, fs.ErrNotExist) {
					continue
				}
				recorded++
				t.Run(series+"/"+fixture, func(t *testing.T) {
					body := load(t, series, fixture)
					client := netboxversiontest.NewClient(t, series, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						if !strings.HasSuffix(r.URL.Path, "/"+resourceID+"/") {
							t.Errorf("unexpected request: %s", r.URL)
						}
						w.Header().Set("Content-Type", "application/json")
						_, _ = w.Write(body)
					}))

					var res resource.ResourceWithConfigure = resources.NewPrefixResource().(*resources.PrefixResource)
					var ds datasource.DataSourceWithConfigure = datasources.NewPrefixDataSource().(*datasources.PrefixDataSource)
					if object == "cluster" {
						res = resources.NewClusterResource().(*resources.ClusterResource)
						ds = datasources.NewClusterDataSource().(*datasources.ClusterDataSource)
					}
					state := readResourceByID(t, res, client, resourceID)
					data := readDataSourceByID(t, ds, client, resourceID)

					for name, s := range map[string]tfsdk.State{"resource": state, "data source": data} {
						if got := attribute(t, s, "scope_type"); got.ValueString() != scopeType {
							t.Errorf("%s scope_type = %s, want %s", name, got, scopeType)
						}
						var id types.Int64
						if diags := s.GetAttribute(context.Background(), path.Root("scope_id"), &id); diags.HasError() {
							t.Fatal(diags)
						}
						if id.ValueInt64() == 0 {
							t.Errorf("%s scope_id = %s, want an ID", name, id)
						}
						site := attribute(t, s, "site")
						if site.IsNull() != (scope != "site") {
							t.Errorf("%s site = %s with a %s scope", name, site, scopeType)
						}
						if name == "resource" && scope == "site" && site.ValueString() != id.String() {
							t.Errorf("resource site = %s, want the ID %s", site, id)
						}
					}
				})
			}
		}
	}
	if recorded == 0 {
		t.Fatal("no recorded responses with a scope")
	}
}

func attribute(t *testing.T, s tfsdk.State, name string) types.String {
	t.Helper()
	var v types.String
	if diags := s.GetAttribute(context.Background(), path.Root(name), &v); diags.HasError() {
		t.Fatal(diags)
	}
	return v
}

func readResourceByID(t *testing.T, r resource.ResourceWithConfigure, client any, id string) tfsdk.State {
	t.Helper()
	ctx := context.Background()
	var sch resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &sch)
	var conf resource.ConfigureResponse
	r.Configure(ctx, resource.ConfigureRequest{ProviderData: client}, &conf)

	state := tfsdk.State{Schema: sch.Schema, Raw: onlyID(sch.Schema.Type().TerraformType(ctx), id)}
	resp := &resource.ReadResponse{State: state}
	r.Read(ctx, resource.ReadRequest{State: state}, resp)
	if resp.Diagnostics.HasError() {
		t.Fatal(resp.Diagnostics)
	}
	return resp.State
}

func readDataSourceByID(t *testing.T, d datasource.DataSourceWithConfigure, client any, id string) tfsdk.State {
	t.Helper()
	ctx := context.Background()
	var sch datasource.SchemaResponse
	d.Schema(ctx, datasource.SchemaRequest{}, &sch)
	var conf datasource.ConfigureResponse
	d.Configure(ctx, datasource.ConfigureRequest{ProviderData: client}, &conf)

	raw := onlyID(sch.Schema.Type().TerraformType(ctx), id)
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sch.Schema, Raw: raw}}
	d.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: sch.Schema, Raw: raw}}, resp)
	if resp.Diagnostics.HasError() {
		t.Fatal(resp.Diagnostics)
	}
	return resp.State
}

// onlyID returns an object of the given type whose attributes are all null
// except id.
func onlyID(typ tftypes.Type, id string) tftypes.Value {
	values := map[string]tftypes.Value{}
	for name, attributeType := range typ.(tftypes.Object).AttributeTypes {
		values[name] = tftypes.NewValue(attributeType, nil)
	}
	values["id"] = tftypes.NewValue(tftypes.String, id)
	return tftypes.NewValue(typ, values)
}

// A 0.1 configuration that sets site plans no change on the state provider
// 0.1.1 wrote, which has no scope attributes, with and without a refresh.
func TestUpgradeSiteFrom01(t *testing.T) {
	ctx := context.Background()
	for _, object := range []string{"prefix", "cluster"} {
		t.Run(object, func(t *testing.T) {
			const series = "4.7"
			fixture := load(t, series, object+"_scope_site")
			var recorded struct {
				ID     int64  `json:"id"`
				Name   string `json:"name"`
				Prefix string `json:"prefix"`
				Type   struct {
					ID int64 `json:"id"`
				} `json:"type"`
				Scope struct {
					Slug string `json:"slug"`
				} `json:"scope"`
			}
			if err := json.Unmarshal(fixture, &recorded); err != nil {
				t.Fatal(err)
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.URL.Path == "/api/status/" {
					_, _ = w.Write([]byte(`{"netbox-version":"` + series + `.8"}`))
					return
				}
				_, _ = w.Write(fixture)
			}))
			defer srv.Close()

			server := providerserver.NewProtocol6(provider.New("test")())()
			schemas, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
			if err != nil {
				t.Fatal(err)
			}
			dynamic := func(typ tftypes.Type, values map[string]tftypes.Value) *tfprotov6.DynamicValue {
				all := map[string]tftypes.Value{}
				for name, attributeType := range typ.(tftypes.Object).AttributeTypes {
					all[name] = tftypes.NewValue(attributeType, nil)
				}
				for name, v := range values {
					all[name] = v
				}
				dv, err := tfprotov6.NewDynamicValue(typ, tftypes.NewValue(typ, all))
				if err != nil {
					t.Fatal(err)
				}
				return &dv
			}
			str := func(s string) tftypes.Value { return tftypes.NewValue(tftypes.String, s) }

			configured, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{
				Config: dynamic(schemas.Provider.ValueType(), map[string]tftypes.Value{"server_url": str(srv.URL), "api_token": str("test")}),
			})
			if err != nil || hasError(configured.Diagnostics) {
				t.Fatal(err, configured)
			}

			// What 0.1.1 stored for a configuration with only these attributes.
			id := strconv.FormatInt(recorded.ID, 10)
			state := map[string]any{"id": id, "site": recorded.Scope.Slug, "status": "active"}
			if object == "prefix" {
				state["prefix"], state["is_pool"], state["mark_utilized"] = recorded.Prefix, false, false
			} else {
				state["name"], state["type"] = recorded.Name, strconv.FormatInt(recorded.Type.ID, 10)
			}
			stateJSON, err := json.Marshal(state)
			if err != nil {
				t.Fatal(err)
			}
			typeName := "netbox_" + object
			upgraded, err := server.UpgradeResourceState(ctx, &tfprotov6.UpgradeResourceStateRequest{
				TypeName: typeName, RawState: &tfprotov6.RawState{JSON: stateJSON},
			})
			if err != nil || hasError(upgraded.Diagnostics) {
				t.Fatal(err, upgraded)
			}
			refreshed, err := server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: typeName, CurrentState: upgraded.UpgradedState})
			if err != nil || hasError(refreshed.Diagnostics) {
				t.Fatal(err, refreshed)
			}

			typ := schemas.ResourceSchemas[typeName].ValueType()
			configValues := map[string]tftypes.Value{"site": str(recorded.Scope.Slug)}
			if object == "prefix" {
				configValues["prefix"] = str(recorded.Prefix)
			} else {
				configValues["name"], configValues["type"] = str(recorded.Name), str(state["type"].(string))
			}
			config := dynamic(typ, configValues)
			for name, prior := range map[string]*tfprotov6.DynamicValue{"refreshed": refreshed.NewState, "not refreshed": upgraded.UpgradedState} {
				// Terraform proposes the prior state, as the configuration sets
				// nothing that differs from it.
				planned, err := server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{
					TypeName: typeName, PriorState: prior, ProposedNewState: prior, Config: config,
				})
				if err != nil || hasError(planned.Diagnostics) {
					t.Fatal(err, planned)
				}
				before, err := prior.Unmarshal(typ)
				if err != nil {
					t.Fatal(err)
				}
				after, err := planned.PlannedState.Unmarshal(typ)
				if err != nil {
					t.Fatal(err)
				}
				if diff, err := before.Diff(after); err != nil || len(diff) != 0 {
					t.Errorf("%s: planned changes %v (%v), want none", name, diff, err)
				}
			}
		})
	}
}

func hasError(diags []*tfprotov6.Diagnostic) bool {
	for _, d := range diags {
		if d.Severity == tfprotov6.DiagnosticSeverityError {
			return true
		}
	}
	return false
}
