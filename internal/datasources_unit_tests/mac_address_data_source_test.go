package datasources_unit_tests

import (
	"context"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/datasources"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion/netboxversiontest"
	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func TestMACAddressDataSourceSchema(t *testing.T) {
	t.Parallel()

	resp := &datasource.SchemaResponse{}
	datasources.NewMACAddressDataSource().Schema(context.Background(), datasource.SchemaRequest{}, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("Schema returned errors: %v", resp.Diagnostics)
	}
	testutil.ValidateDataSourceSchema(t, resp.Schema.Attributes, testutil.DataSourceValidation{
		LookupAttrs:   []string{"id", "mac_address", "assigned_object_type", "assigned_object_id"},
		ComputedAttrs: []string{"id", "mac_address", "assigned_object_type", "assigned_object_id", "display_name", "description", "comments", "tags", "custom_fields"},
	})
}

func TestMACAddressDataSourceMetadata(t *testing.T) {
	t.Parallel()
	testutil.ValidateDataSourceMetadata(t, datasources.NewMACAddressDataSource(), "netbox", "netbox_mac_address")
}

func TestMACAddressDataSourceConfigure(t *testing.T) {
	t.Parallel()
	testutil.ValidateDataSourceConfigure(t, datasources.NewMACAddressDataSource())
}

// Before NetBox 4.2 there are no MAC address objects to look up.
func TestMACAddressDataSourceRequiresNetBox42(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for attribute, value := range map[string]string{"id": "1", "mac_address": "00:11:22:33:44:55"} {
		t.Run(attribute, func(t *testing.T) {
			t.Parallel()
			d := datasources.NewMACAddressDataSource().(datasource.DataSourceWithConfigure)
			d.Configure(ctx, datasource.ConfigureRequest{ProviderData: netboxversiontest.NewClient(t, "4.1.11", nil)}, &datasource.ConfigureResponse{})
			sch := &datasource.SchemaResponse{}
			d.Schema(ctx, datasource.SchemaRequest{}, sch)
			objectType := sch.Schema.Type().TerraformType(ctx).(tftypes.Object)
			values := map[string]tftypes.Value{}
			for name, attributeType := range objectType.AttributeTypes {
				values[name] = tftypes.NewValue(attributeType, nil)
			}
			values[attribute] = tftypes.NewValue(tftypes.String, value)

			resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sch.Schema}}
			d.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: sch.Schema, Raw: tftypes.NewValue(objectType, values)}}, resp)
			if resp.Diagnostics.ErrorsCount() != 1 || resp.Diagnostics.Errors()[0].Summary() != "Requires NetBox 4.2 or later" {
				t.Errorf("diagnostics = %v, want only \"Requires NetBox 4.2 or later\"", resp.Diagnostics)
			}
		})
	}
}
