package resources

import (
	"context"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Quantities that NetBox doesn't accept below 0, some of them with a server
// error, are checked before apply. 0 itself is left to NetBox.
func TestNegativeQuantitiesAreInvalid(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, tc := range map[string]struct {
		resource   resource.Resource
		attributes []string
	}{
		"cable":                 {NewCableResource(), []string{"length"}},
		"circuit":               {NewCircuitResource(), []string{"commit_rate"}},
		"circuit_termination":   {NewCircuitTerminationResource(), []string{"port_speed", "upstream_speed"}},
		"console_port":          {NewConsolePortResource(), []string{"speed"}},
		"console_server_port":   {NewConsoleServerPortResource(), []string{"speed"}},
		"cooling_feed":          {NewCoolingFeedResource(), []string{"cooling_capacity"}},
		"cooling_source":        {NewCoolingSourceResource(), []string{"cooling_capacity"}},
		"custom_field":          {NewCustomFieldResource(), []string{"search_weight", "weight"}},
		"device_type":           {NewDeviceTypeResource(), []string{"u_height", "weight"}},
		"fhrp_group_assignment": {NewFHRPGroupAssignmentResource(), []string{"priority"}},
		"ike_proposal":          {NewIKEProposalResource(), []string{"sa_lifetime"}},
		"ipsec_proposal":        {NewIPSecProposalResource(), []string{"sa_lifetime_seconds", "sa_lifetime_data"}},
		"module_type":           {NewModuleTypeResource(), []string{"weight"}},
		"power_feed":            {NewPowerFeedResource(), []string{"amperage", "max_utilization"}},
		"power_port":            {NewPowerPortResource(), []string{"maximum_draw", "allocated_draw"}},
		"power_port_template":   {NewPowerPortTemplateResource(), []string{"maximum_draw", "allocated_draw"}},
		"rack":                  {NewRackResource(), []string{"u_height", "starting_unit", "weight", "max_weight", "outer_width", "outer_depth", "mounting_depth"}},
		"rack_type":             {NewRackTypeResource(), []string{"u_height", "starting_unit", "weight", "max_weight", "outer_width", "outer_depth", "mounting_depth"}},
		"rear_port":             {NewRearPortResource(), []string{"positions"}},
		"rear_port_template":    {NewRearPortTemplateResource(), []string{"positions"}},
		"role":                  {NewRoleResource(), []string{"weight"}},
		"virtual_disk":          {NewVirtualDiskResource(), []string{"size"}},
		"virtual_machine":       {NewVirtualMachineResource(), []string{"vcpus", "memory", "disk"}},
		"vm_interface":          {NewVMInterfaceResource(), []string{"mtu"}},
		"wireless_link":         {NewWirelessLinkResource(), []string{"distance"}},
	} {
		var s resource.SchemaResponse
		tc.resource.Schema(ctx, resource.SchemaRequest{}, &s)
		for _, attribute := range tc.attributes {
			for value, valid := range map[int32]bool{-1: false, 0: true} {
				if got := !hasValidationError(ctx, s.Schema.Attributes[attribute], value); got != valid {
					t.Errorf("%s.%s = %d: valid is %t, want %t", name, attribute, value, got, valid)
				}
			}
		}
	}
}

func hasValidationError(ctx context.Context, attribute schema.Attribute, value int32) bool {
	p := path.Root("quantity")
	failed := false
	switch a := attribute.(type) {
	case schema.StringAttribute:
		for _, v := range a.Validators {
			var resp validator.StringResponse
			v.ValidateString(ctx, validator.StringRequest{Path: p, ConfigValue: types.StringValue(strconv.Itoa(int(value)))}, &resp)
			failed = failed || resp.Diagnostics.HasError()
		}
	case schema.Int32Attribute:
		for _, v := range a.Validators {
			var resp validator.Int32Response
			v.ValidateInt32(ctx, validator.Int32Request{Path: p, ConfigValue: types.Int32Value(value)}, &resp)
			failed = failed || resp.Diagnostics.HasError()
		}
	case schema.Int64Attribute:
		for _, v := range a.Validators {
			var resp validator.Int64Response
			v.ValidateInt64(ctx, validator.Int64Request{Path: p, ConfigValue: types.Int64Value(int64(value))}, &resp)
			failed = failed || resp.Diagnostics.HasError()
		}
	case schema.Float64Attribute:
		for _, v := range a.Validators {
			var resp validator.Float64Response
			v.ValidateFloat64(ctx, validator.Float64Request{Path: p, ConfigValue: types.Float64Value(float64(value))}, &resp)
			failed = failed || resp.Diagnostics.HasError()
		}
	}
	return failed
}
