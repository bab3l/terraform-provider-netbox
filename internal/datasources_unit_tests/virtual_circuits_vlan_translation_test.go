package datasources_unit_tests

import (
	"context"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/datasources"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion/netboxversiontest"
	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func TestVirtualCircuitAndVLANTranslationDataSources(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for typeName, tc := range map[string]struct {
		newDataSource    func() datasource.DataSource
		lookup, computed []string
	}{
		"netbox_virtual_circuit_type": {datasources.NewVirtualCircuitTypeDataSource,
			[]string{"id", "name", "slug"}, []string{"color", "description"}},
		"netbox_virtual_circuit": {datasources.NewVirtualCircuitDataSource,
			[]string{"id", "cid", "provider_network"}, []string{"provider_account", "type", "status", "tenant", "description", "comments"}},
		"netbox_virtual_circuit_termination": {datasources.NewVirtualCircuitTerminationDataSource,
			[]string{"id", "interface"}, []string{"virtual_circuit", "role", "description"}},
		"netbox_vlan_translation_policy": {datasources.NewVLANTranslationPolicyDataSource,
			[]string{"id", "name"}, []string{"rules", "description", "comments"}},
		"netbox_vlan_translation_rule": {datasources.NewVLANTranslationRuleDataSource,
			[]string{"id", "policy", "local_vid", "remote_vid"}, []string{"description"}},
	} {
		t.Run(typeName, func(t *testing.T) {
			t.Parallel()
			sch := &datasource.SchemaResponse{}
			tc.newDataSource().Schema(ctx, datasource.SchemaRequest{}, sch)
			testutil.ValidateDataSourceSchema(t, sch.Schema.Attributes, testutil.DataSourceValidation{
				LookupAttrs:   tc.lookup,
				ComputedAttrs: append(tc.computed, "display_name", "tags", "custom_fields"),
			})
			testutil.ValidateDataSourceMetadata(t, tc.newDataSource(), "netbox", typeName)
			testutil.ValidateDataSourceConfigure(t, tc.newDataSource())

			// NetBox 4.1 doesn't have these objects: no request is sent.
			d := tc.newDataSource().(datasource.DataSourceWithConfigure)
			d.Configure(ctx, datasource.ConfigureRequest{ProviderData: netboxversiontest.NewClient(t, "4.1.11", nil)}, &datasource.ConfigureResponse{})
			objectType := sch.Schema.Type().TerraformType(ctx).(tftypes.Object)
			for _, attribute := range tc.lookup[:2] {
				values := map[string]tftypes.Value{}
				for name, attributeType := range objectType.AttributeTypes {
					values[name] = tftypes.NewValue(attributeType, nil)
				}
				values[attribute] = tftypes.NewValue(tftypes.String, "1")
				resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sch.Schema}}
				d.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: sch.Schema, Raw: tftypes.NewValue(objectType, values)}}, resp)
				if resp.Diagnostics.ErrorsCount() != 1 || resp.Diagnostics.Errors()[0].Summary() != "Requires NetBox 4.2 or later" {
					t.Errorf("by %s: diagnostics = %v, want only \"Requires NetBox 4.2 or later\"", attribute, resp.Diagnostics)
					continue
				}
				if at, ok := resp.Diagnostics.Errors()[0].(interface{ Path() path.Path }); !ok || !at.Path().Equal(path.Root(attribute)) {
					t.Errorf("by %s: the error isn't at the attribute", attribute)
				}
			}
		})
	}
}
