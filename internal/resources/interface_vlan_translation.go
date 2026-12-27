package resources

import (
	"context"
	"strconv"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxlookup"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Provider versions without vlan_translation_policy left it alone, so an
// interface can have one that the configuration doesn't know about.
var vlanTranslationPolicyManaged = managedAttribute{name: "vlan_translation_policy", newlyRead: true}

var (
	_ resource.ResourceWithModifyPlan = &InterfaceResource{}
	_ resource.ResourceWithModifyPlan = &VMInterfaceResource{}
)

func vlanTranslationPolicyAttribute() schema.StringAttribute {
	return schema.StringAttribute{
		MarkdownDescription: "ID or name of the VLAN translation policy of the interface (a `netbox_vlan_translation_policy`). Requires NetBox 4.2 or later. " +
			"Removing the attribute clears the policy if Terraform set it, and keeps one that was set outside Terraform or was imported. " +
			"To clear the policy in any case, set it to an empty string.",
		Optional:      true,
		Computed:      true,
		PlanModifiers: []planmodifier.String{vlanTranslationPolicyManaged.planModifier()},
	}
}

// ModifyPlan rejects what the server is too old for.
func (r *InterfaceResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	r.requireOwner(ctx, req, resp)
	requireInPlan(ctx, r.client, req, &resp.Diagnostics, attributeRequirement{vlanTranslationPolicyManaged.name, netboxversion.VLANTranslation})
}

// ModifyPlan rejects what the server is too old for.
func (r *VMInterfaceResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	r.requireOwner(ctx, req, resp)
	requireInPlan(ctx, r.client, req, &resp.Diagnostics, attributeRequirement{vlanTranslationPolicyManaged.name, netboxversion.VLANTranslation})
}

// setVLANTranslationPolicy adds the policy to an interface request if there is
// one, or null if it was removed. state is null for a new interface.
func setVLANTranslationPolicy(ctx context.Context, client *netbox.APIClient, request interface {
	SetVlanTranslationPolicy(id int64)
	SetVlanTranslationPolicyNil()
}, plan, state types.String, diags *diag.Diagnostics) {
	switch {
	case plan.IsUnknown():
	case plan.ValueString() != "":
		id, lookupDiags := netboxlookup.LookupVLANTranslationPolicy(ctx, client, plan.ValueString())
		diags.Append(lookupDiags...)
		if id != nil {
			request.SetVlanTranslationPolicy(*id)
		}
	case !plan.IsNull() || !state.IsNull():
		request.SetVlanTranslationPolicyNil()
	}
}

// vlanTranslationPolicyFromAPI returns the policy for the state. An empty string
// in the configuration means the same as no policy.
func vlanTranslationPolicyFromAPI(policy *netbox.BriefVLANTranslationPolicy, current types.String) types.String {
	switch {
	case policy != nil && current.IsUnknown():
		return types.StringValue(strconv.FormatInt(policy.GetId(), 10))
	case policy != nil:
		return utils.UpdateReferenceAttribute(current, policy.GetName(), "", policy.GetId())
	case !current.IsNull() && !current.IsUnknown() && current.ValueString() == "":
		return current
	default:
		return types.StringNull()
	}
}
