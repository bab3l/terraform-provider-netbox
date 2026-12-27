package resources

import (
	"context"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/choices"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ resource.ResourceWithModifyPlan = &DeviceTypeResource{}

// v0.2.0 and older didn't read the cooling method, so devices and device types may
// have one that their configuration doesn't. A new device without a cooling method
// also gets the one of its device type.
var coolingMethodManaged = managedAttribute{name: "cooling_method", newlyRead: true}

func coolingMethodAttribute(description, keeps string) schema.StringAttribute {
	return schema.StringAttribute{
		MarkdownDescription: description + " Valid values: " + choices.List(netbox.AllowedDeviceCoolingMethodValueEnumValues) + ". " +
			"Removing the attribute clears the cooling method if Terraform set it, and keeps one that " + keeps + "was set outside Terraform or was imported. " +
			"Requires NetBox 4.7 or later.",
		Optional:      true,
		Computed:      true,
		Validators:    []validator.String{choices.OneOf(netbox.AllowedDeviceCoolingMethodValueEnumValues)},
		PlanModifiers: []planmodifier.String{coolingMethodManaged.planModifier()},
	}
}

// requireCoolingMethod is for ModifyPlan. It refuses a configured cooling method
// for a NetBox release without it.
func requireCoolingMethod(ctx context.Context, client *netbox.APIClient, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return // destroy
	}
	attribute := path.Root(coolingMethodManaged.name)
	var configured types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, attribute, &configured)...)
	if !resp.Diagnostics.HasError() && !configured.IsNull() {
		netboxversion.Require(client, netboxversion.Cooling, attribute, &resp.Diagnostics)
	}
}

// ModifyPlan refuses attributes that the NetBox release doesn't have.
func (r *DeviceTypeResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	r.requireOwner(ctx, req, resp)
	requireCoolingMethod(ctx, r.client, req, resp)
}

// sendCoolingMethod returns whether a request must mention the cooling method:
// to set it, or to clear one that was removed. The state is null for Create.
func sendCoolingMethod(plan, state types.String) bool {
	return utils.IsSet(plan) || plan.IsNull() && !state.IsNull()
}
