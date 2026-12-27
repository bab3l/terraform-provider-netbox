package resources

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ resource.ResourceWithModifyPlan = &DeviceResource{}

// ModifyPlan plans no location for a device that configures neither a location
// nor a rack.
//
// A racked device always has its rack's location: NetBox assigns it, rejects any
// other, and updates it when the rack moves. So with a rack and no configured
// location the framework's default is right: keep the current value, or make it
// unknown when the device changes, because the same apply may move the rack too.
func (r *DeviceResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	r.requireOwner(ctx, req, resp)
	if req.Plan.Raw.IsNull() {
		return
	}

	coolingMethodManaged.requireRelease(ctx, r.client, req, resp)

	var location, rack types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("location"), &location)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("rack"), &rack)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if location.IsNull() && rack.IsNull() {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("location"), types.StringNull())...)
	}
}
