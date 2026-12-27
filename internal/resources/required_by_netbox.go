package resources

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.ResourceWithModifyPlan = &ContactAssignmentResource{}
	_ resource.ResourceWithModifyPlan = &IKEPolicyResource{}
	_ resource.ResourceWithModifyPlan = &JournalEntryResource{}
	_ resource.ResourceWithModifyPlan = &TunnelTerminationResource{}
)

// ModifyPlan refuses an assignment without a role.
func (r *ContactAssignmentResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	requireValue(ctx, "role_id", req, resp)
}

// ModifyPlan refuses an entry without comments.
func (r *JournalEntryResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	requireValue(ctx, "comments", req, resp)
}

// ModifyPlan refuses a new policy without a version. An existing one keeps it.
func (r *IKEPolicyResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() {
		requireValue(ctx, "version", req, resp)
	}
	r.requireOwner(ctx, req, resp)
}

// ModifyPlan refuses a new termination without a role. An existing one keeps it.
func (r *TunnelTerminationResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() {
		requireValue(ctx, "role", req, resp)
	}
}

// requireValue is for ModifyPlan. It reports an attribute that NetBox requires,
// but that is optional in the schema. The schema can't require it before 0.3,
// because that would also reject unused configurations.
func requireValue(ctx context.Context, name string, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return // destroy
	}
	var value attr.Value
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(name), &value)...)
	if resp.Diagnostics.HasError() || value.IsUnknown() || !value.IsNull() && !value.Equal(types.StringValue("")) {
		return
	}
	resp.Diagnostics.AddAttributeError(path.Root(name), "Missing value", fmt.Sprintf("NetBox requires %s, and it can't be empty.", name))
}
