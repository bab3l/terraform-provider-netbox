package resources

import (
	"context"
	"fmt"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// v0.2.2 and older didn't read the ranges. A group always has some: NetBox gives
// a new one all VLAN IDs.
var vlanGroupRangesManaged = managedAttribute{
	name:      "vid_ranges",
	newlyRead: true,
	reset:     types.SetValueMust(types.StringType, []attr.Value{types.StringValue("1-4094")}),
}

func vlanGroupRangesAttribute() schema.SetAttribute {
	return schema.SetAttribute{
		MarkdownDescription: "The VLAN IDs that VLANs in this group can have, as ranges such as `100-199` or single IDs such as `100`. The ranges cannot overlap. " +
			"NetBox gives a new group without this attribute all VLAN IDs, `1-4094`. " +
			"Removing the attribute allows all VLAN IDs again if Terraform set it, and keeps ranges that were set outside Terraform or were imported.",
		ElementType: types.StringType,
		Optional:    true,
		Computed:    true,
		Validators:  []validator.Set{setvalidator.SizeAtLeast(1), vlanIDRangesValidator{}},
		PlanModifiers: []planmodifier.Set{
			vlanGroupRangesManaged.planModifier(),
			sameVLANIDsModifier{},
		},
	}
}

// vlanIDRanges parses the ranges. ok is false if one is unknown or invalid.
func vlanIDRanges(set types.Set) (ranges []utils.VLANIDRange, ok bool) {
	if !utils.IsSet(set) {
		return nil, false
	}
	for _, element := range set.Elements() {
		value, isString := element.(types.String)
		if !isString || !utils.IsSet(value) {
			return nil, false
		}
		r, err := utils.ParseVLANIDRange(value.ValueString())
		if err != nil {
			return nil, false
		}
		ranges = append(ranges, r)
	}
	return ranges, true
}

// writeVLANGroupRanges adds the ranges to a request if they change. The state is
// null for Create.
func writeVLANGroupRanges(request *netbox.VLANGroupRequest, plan, state types.Set) {
	ranges, ok := vlanIDRanges(plan)
	if !ok || plan.Equal(state) {
		return
	}
	for _, r := range ranges {
		request.VidRanges = append(request.VidRanges, []int32{r.First, r.Last})
	}
}

// vlanGroupRangesFromAPI returns the ranges for the state. It keeps the current
// ones if they have the same VLAN IDs.
func vlanGroupRangesFromAPI(pairs [][]int32, current types.Set) types.Set {
	ranges := utils.VLANIDRangesFromAPI(pairs)
	if written, ok := vlanIDRanges(current); ok && utils.SameVLANIDs(written, ranges) {
		return current
	}
	values := make([]attr.Value, len(ranges))
	for i, r := range ranges {
		values[i] = types.StringValue(r.String())
	}
	return types.SetValueMust(types.StringType, values)
}

// appliedRanges returns the ranges for the state after Create or Update. NetBox
// 4.2 may answer those with one VLAN ID less in each range than it stores, so
// this takes them from the plan, or reads the group. If that fails, they are
// null until the next refresh, because the group itself was saved.
func (r *VLANGroupResource) appliedRanges(ctx context.Context, id int64, plan types.Set) types.Set {
	if utils.IsSet(plan) {
		return plan
	}
	vlanGroup, httpResp, err := r.client.IpamAPI.IpamVlanGroupsRetrieve(ctx, id).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		tflog.Warn(ctx, "Could not read the VLAN ID ranges of a VLAN group", map[string]interface{}{"id": id, "error": err.Error()})
		return types.SetNull(types.StringType)
	}
	return vlanGroupRangesFromAPI(vlanGroup.VidRanges, plan)
}

type vlanIDRangesValidator struct{}

func (vlanIDRangesValidator) Description(context.Context) string {
	return "Each value must be a range of VLAN IDs or one VLAN ID, and they cannot overlap."
}

func (v vlanIDRangesValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (vlanIDRangesValidator) ValidateSet(_ context.Context, req validator.SetRequest, resp *validator.SetResponse) {
	var ranges []utils.VLANIDRange
	for _, element := range req.ConfigValue.Elements() {
		value, ok := element.(types.String)
		if !ok || value.IsUnknown() {
			continue
		}
		r, err := utils.ParseVLANIDRange(value.ValueString())
		if err != nil {
			resp.Diagnostics.AddAttributeError(req.Path, "Invalid VLAN ID range", err.Error())
			continue
		}
		for _, other := range ranges {
			if r.Overlaps(other) {
				resp.Diagnostics.AddAttributeError(req.Path, "Overlapping VLAN ID ranges", fmt.Sprintf("%s and %s overlap.", other, r))
			}
		}
		ranges = append(ranges, r)
	}
}

// sameVLANIDsModifier plans no change for ranges that are only written another way.
type sameVLANIDsModifier struct{}

func (sameVLANIDsModifier) Description(context.Context) string {
	return "Keeps the current ranges if the configuration has the same VLAN IDs."
}

func (m sameVLANIDsModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (sameVLANIDsModifier) PlanModifySet(_ context.Context, req planmodifier.SetRequest, resp *planmodifier.SetResponse) {
	planned, ok := vlanIDRanges(resp.PlanValue)
	current, hasCurrent := vlanIDRanges(req.StateValue)
	if ok && hasCurrent && utils.SameVLANIDs(planned, current) {
		resp.PlanValue = req.StateValue
	}
}
