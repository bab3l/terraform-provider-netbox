package compat_unit_tests

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/datasources"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion/netboxversiontest"
	"github.com/bab3l/terraform-provider-netbox/internal/resources"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// clientAnswering returns a client whose every request gets body.
func clientAnswering(t *testing.T, body map[string]any) *netbox.APIClient {
	t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	return netboxversiontest.NewClient(t, "", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(data)
	}))
}

// withID returns an object of the schema type that is null except for id, which is 1.
func withID(t *testing.T, typ tftypes.Type) tftypes.Value {
	t.Helper()
	object, ok := typ.(tftypes.Object)
	if !ok {
		t.Fatalf("schema type is %s, not an object", typ)
	}
	values := make(map[string]tftypes.Value, len(object.AttributeTypes))
	for name, attributeType := range object.AttributeTypes {
		values[name] = tftypes.NewValue(attributeType, nil)
	}
	if object.AttributeTypes["id"].Is(tftypes.Number) {
		values["id"] = tftypes.NewValue(tftypes.Number, 1)
	} else {
		values["id"] = tftypes.NewValue(tftypes.String, "1")
	}
	return tftypes.NewValue(object, values)
}

// readResource refreshes a resource that NetBox answers with body.
func readResource(t *testing.T, r resource.Resource, body map[string]any) tfsdk.State {
	t.Helper()
	ctx := context.Background()
	r.(resource.ResourceWithConfigure).Configure(ctx, resource.ConfigureRequest{ProviderData: clientAnswering(t, body)}, &resource.ConfigureResponse{})
	var schema resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schema)
	state := tfsdk.State{Schema: schema.Schema, Raw: withID(t, schema.Schema.Type().TerraformType(ctx))}
	resp := resource.ReadResponse{State: state}
	r.Read(ctx, resource.ReadRequest{State: state}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatal(resp.Diagnostics)
	}
	return resp.State
}

// readDataSource looks up by ID an object that NetBox answers with body.
func readDataSource(t *testing.T, d datasource.DataSource, body map[string]any) tfsdk.State {
	t.Helper()
	ctx := context.Background()
	d.(datasource.DataSourceWithConfigure).Configure(ctx, datasource.ConfigureRequest{ProviderData: clientAnswering(t, body)}, &datasource.ConfigureResponse{})
	var schema datasource.SchemaResponse
	d.Schema(ctx, datasource.SchemaRequest{}, &schema)
	raw := withID(t, schema.Schema.Type().TerraformType(ctx))
	resp := datasource.ReadResponse{State: tfsdk.State{Schema: schema.Schema}}
	d.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: schema.Schema, Raw: raw}}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatal(resp.Diagnostics)
	}
	return resp.State
}

func object(t *testing.T, data []byte) map[string]any {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// NetBox 4.2 made many optional choice fields nullable: it returns null where
// earlier releases returned "". Both mean "not set", so both must be null in
// the state, or a configuration that leaves the attribute out gets a diff.
func TestUnsetChoiceFieldsAreNull(t *testing.T) {
	fhrpGroup := []byte(`{"id": 1, "url": "", "display": "", "protocol": "vrrp2", "group_id": 1, "ip_addresses": []}`)
	deviceType := []byte(`{"id": 1, "url": "", "display": "m", "model": "m", "slug": "m",
		"manufacturer": {"id": 1, "url": "", "display": "m", "name": "m", "slug": "m"}}`)
	cable := load(t, "4.2", "cable")

	tests := map[string]struct {
		body       []byte
		attributes []string
		resource   func() resource.Resource
		dataSource func() datasource.DataSource
	}{
		"cable":       {cable, []string{"type", "length_unit"}, resources.NewCableResource, datasources.NewCableDataSource},
		"fhrp_group":  {fhrpGroup, []string{"auth_type"}, resources.NewFHRPGroupResource, datasources.NewFHRPGroupDataSource},
		"device_type": {deviceType, []string{"subdevice_role", "airflow", "weight_unit"}, resources.NewDeviceTypeResource, datasources.NewDeviceTypeDataSource},
	}
	// Fields that NetBox returns as {"value": ..., "label": ...}, not as a string.
	labelled := map[string]bool{"length_unit": true, "subdevice_role": true, "airflow": true, "weight_unit": true}

	for name, tt := range tests {
		for _, unset := range []string{"null", "empty"} {
			t.Run(name+"/"+unset, func(t *testing.T) {
				body := object(t, tt.body)
				for _, attribute := range tt.attributes {
					switch {
					case unset == "null":
						body[attribute] = nil
					case labelled[attribute]:
						body[attribute] = map[string]any{"value": "", "label": ""}
					default:
						body[attribute] = ""
					}
				}
				for kind, state := range map[string]tfsdk.State{
					"resource":    readResource(t, tt.resource(), body),
					"data source": readDataSource(t, tt.dataSource(), body),
				} {
					for _, attribute := range tt.attributes {
						var got types.String
						if diags := state.GetAttribute(context.Background(), path.Root(attribute), &got); diags.HasError() {
							t.Fatal(diags)
						}
						if !got.IsNull() {
							t.Errorf("%s %s = %s, want null", kind, attribute, got)
						}
					}
				}
			})
		}
	}
}
