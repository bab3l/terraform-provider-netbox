package resources

import (
	"context"
	"testing"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestCheckPlannedRearPortPositions(t *testing.T) {
	t.Parallel()
	mapped := func(rearPort types.String, position types.Int32) FrontPortMappingsModel {
		return FrontPortMappingsModel{RearPorts: types.SetValueMust(utils.FrontPortMappingType,
			[]attr.Value{utils.FrontPortMappingValue(types.Int32Value(1), rearPort, position)})}
	}
	n := types.Int32Value
	to := func(position int32) FrontPortMappingsModel { return mapped(types.StringValue("7"), n(position)) }
	for name, tc := range map[string]struct {
		planned, state   FrontPortMappingsModel
		rear             *rearPortPlan
		errors, warnings int
	}{
		"exists":                           {planned: to(4), rear: &rearPortPlan{n(4), n(4)}},
		"doesn't exist":                    {planned: to(5), rear: &rearPortPlan{n(4), n(4)}, errors: 1},
		"changed to one that doesn't":      {planned: to(5), state: to(4), rear: &rearPortPlan{n(4), n(4)}, errors: 1},
		"rear port not planned":            {planned: to(5)},
		"same apply adds it":               {planned: to(4), rear: &rearPortPlan{n(1), n(4)}},
		"same apply removes it":            {planned: to(4), state: to(4), rear: &rearPortPlan{n(4), n(1)}, errors: 1},
		"positions unknown":                {planned: to(4), rear: &rearPortPlan{n(1), types.Int32Unknown()}},
		"rear port new, positions unknown": {planned: to(4), rear: &rearPortPlan{types.Int32Null(), types.Int32Unknown()}},
		"position unknown":                 {planned: mapped(types.StringValue("7"), types.Int32Unknown()), rear: &rearPortPlan{n(1), n(1)}},
		"rear port unknown":                {planned: mapped(types.StringUnknown(), n(5)), rear: &rearPortPlan{n(1), n(1)}},
		"mappings unknown":                 {planned: FrontPortMappingsModel{RearPorts: types.SetUnknown(utils.FrontPortMappingType)}, rear: &rearPortPlan{n(1), n(1)}},
		"invalid before and unchanged":     {planned: to(5), state: to(5), rear: &rearPortPlan{n(4), n(4)}, warnings: 1},
		"invalid before and changed":       {planned: to(6), state: to(5), rear: &rearPortPlan{n(4), n(4)}, errors: 1},
	} {
		var diags diag.Diagnostics
		tc.planned.checkPlannedRearPortPositions(context.Background(), tc.state, path.Root("rear_ports"), func(string) (rearPortPlan, bool) {
			if tc.rear == nil {
				return rearPortPlan{}, false
			}
			return *tc.rear, true
		}, &diags)
		if diags.ErrorsCount() != tc.errors || diags.WarningsCount() != tc.warnings {
			t.Errorf("%s: got %v, want %d errors and %d warnings", name, diags, tc.errors, tc.warnings)
		}
	}
}

// Provider configurations for different servers must not see each other's rear
// ports, which can have the same ID.
func TestRearPortPlansPerClient(t *testing.T) {
	t.Parallel()
	a, b := netbox.NewAPIClient(netbox.NewConfiguration()), netbox.NewAPIClient(netbox.NewConfiguration())
	rearPortPlansOf(a).set(rearPortKey{id: 1}, rearPortPlan{after: types.Int32Value(4)})
	if plan, ok := plannedRearPort(a)("1"); !ok || plan.after.ValueInt32() != 4 {
		t.Errorf("got %v, %v", plan, ok)
	}
	if plan, ok := plannedRearPort(b)("1"); ok {
		t.Errorf("other client: got %v", plan)
	}
	for _, reference := range []string{"2", "", "rear"} {
		if plan, ok := plannedRearPort(a)(reference); ok {
			t.Errorf("%q: got %v", reference, plan)
		}
	}
}
