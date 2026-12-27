package resources

import (
	"fmt"

	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
)

// checkRackTypeValues reports attributes that NetBox took from the rack type
// although the plan has another value. Terraform would only call that an
// inconsistent result.
//
// It isn't a check of the plan, because that doesn't show whether the same apply
// changes the rack type to the values of the rack.
func checkRackTypeValues(plan, applied *RackResourceModel, diags *diag.Diagnostics) {
	if !utils.IsSet(plan.RackType) {
		return
	}
	for _, a := range []struct {
		name             string
		planned, applied attr.Value
	}{
		{"form_factor", plan.FormFactor, applied.FormFactor},
		{"width", plan.Width, applied.Width},
		{"u_height", plan.UHeight, applied.UHeight},
		{"starting_unit", plan.StartingUnit, applied.StartingUnit},
		{"desc_units", plan.DescUnits, applied.DescUnits},
		{"outer_width", plan.OuterWidth, applied.OuterWidth},
		{"outer_height", plan.OuterHeight, applied.OuterHeight},
		{"outer_depth", plan.OuterDepth, applied.OuterDepth},
		{"outer_unit", plan.OuterUnit, applied.OuterUnit},
		{"mounting_depth", plan.MountingDepth, applied.MountingDepth},
		{"weight", plan.Weight, applied.Weight},
		{"weight_unit", plan.WeightUnit, applied.WeightUnit},
		{"max_weight", plan.MaxWeight, applied.MaxWeight},
		{"cooling_capability", plan.CoolingCapability, applied.CoolingCapability},
		{"cooling_capacity", plan.CoolingCapacity, applied.CoolingCapacity},
	} {
		if a.planned.IsUnknown() || a.planned.Equal(a.applied) {
			continue
		}
		value := func(v attr.Value) string {
			if v.IsNull() {
				return "no value"
			}
			return v.String()
		}
		solution := fmt.Sprintf("Set %s = %s in the rack", a.name, a.applied)
		if a.applied.IsNull() {
			solution = fmt.Sprintf("Remove %s from the rack", a.name)
		}
		diags.AddAttributeError(path.Root(a.name), "The rack type has another value",
			fmt.Sprintf("NetBox copies %s from the rack type, which has %s, but the plan for the rack has %s. %s, or change the rack type.",
				a.name, value(a.applied), value(a.planned), solution))
	}
}
