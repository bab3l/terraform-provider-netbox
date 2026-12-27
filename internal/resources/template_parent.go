package resources

import (
	"context"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxlookup"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// NetBox can't move a component template to another device or module type, so
// each component template resource replaces the template when its parent changes.
var (
	_ resource.ResourceWithModifyPlan = &ConsolePortTemplateResource{}
	_ resource.ResourceWithModifyPlan = &ConsoleServerPortTemplateResource{}
	_ resource.ResourceWithModifyPlan = &PowerPortTemplateResource{}
	_ resource.ResourceWithModifyPlan = &PowerOutletTemplateResource{}
	_ resource.ResourceWithModifyPlan = &InterfaceTemplateResource{}
	_ resource.ResourceWithModifyPlan = &FrontPortTemplateResource{}
	_ resource.ResourceWithModifyPlan = &RearPortTemplateResource{}
	_ resource.ResourceWithModifyPlan = &ModuleBayTemplateResource{}
	_ resource.ResourceWithModifyPlan = &DeviceBayTemplateResource{}
	_ resource.ResourceWithModifyPlan = &InventoryItemTemplateResource{}
)

// templateParent is an attribute that names a component template's parent.
type templateParent struct {
	attribute string
	// same reports whether two references name the same existing object.
	same func(ctx context.Context, client *netbox.APIClient, state, plan string) (bool, diag.Diagnostics)
}

var (
	templateDeviceType = templateParent{
		attribute: "device_type",
		same: func(ctx context.Context, client *netbox.APIClient, state, plan string) (bool, diag.Diagnostics) {
			return sameObject(ctx, state, plan, netboxlookup.DeviceTypeLookupConfig(client))
		},
	}
	templateModuleType = templateParent{
		attribute: "module_type",
		same: func(ctx context.Context, client *netbox.APIClient, state, plan string) (bool, diag.Diagnostics) {
			return sameObject(ctx, state, plan, netboxlookup.ModuleTypeLookupConfig(client))
		},
	}
)

func sameObject[TFull interface{ GetId() int64 }](ctx context.Context, state, plan string, config netboxlookup.LookupConfig[TFull]) (bool, diag.Diagnostics) {
	planID, found, diags := netboxlookup.ResolveID(ctx, plan, config)
	// Not found: the same apply creates or renames the parent.
	if diags.HasError() || !found {
		return false, diags
	}
	return netboxlookup.NamesID(ctx, state, planID, config)
}

// replaceOnTemplateParentChange requires replacement when the plan names another
// parent than the state does. A parent that is only written differently (ID, slug
// or model) is looked up and doesn't require it; NetBox is queried only when the
// written value changed.
func replaceOnTemplateParentChange(ctx context.Context, client *netbox.APIClient, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse, parents ...templateParent) {
	if client == nil || req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}

	var changed path.Paths
	hasParent := false
	for _, parent := range parents {
		attribute := path.Root(parent.attribute)
		var state, plan types.String
		resp.Diagnostics.Append(req.State.GetAttribute(ctx, attribute, &state)...)
		resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, attribute, &plan)...)
		if resp.Diagnostics.HasError() {
			return
		}
		hasParent = hasParent || !plan.IsNull()
		if plan.Equal(state) {
			continue
		}
		if !state.IsNull() && !plan.IsNull() && !plan.IsUnknown() {
			same, diags := parent.same(ctx, client, state.ValueString(), plan.ValueString())
			resp.Diagnostics.Append(diags...)
			if resp.Diagnostics.HasError() {
				return
			}
			if same {
				continue
			}
		}
		changed = append(changed, attribute)
	}

	// Without any parent the configuration is invalid. Leave that to fail as an
	// update instead of destroying the template first.
	if hasParent {
		resp.RequiresReplace = append(resp.RequiresReplace, changed...)
	}
}

// ModifyPlan replaces the template when its parent changes.
func (r *ConsolePortTemplateResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	replaceOnTemplateParentChange(ctx, r.client, req, resp, templateDeviceType, templateModuleType)
}

// ModifyPlan replaces the template when its parent changes.
func (r *ConsoleServerPortTemplateResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	replaceOnTemplateParentChange(ctx, r.client, req, resp, templateDeviceType, templateModuleType)
}

// ModifyPlan replaces the template when its parent changes.
func (r *PowerPortTemplateResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	replaceOnTemplateParentChange(ctx, r.client, req, resp, templateDeviceType, templateModuleType)
}

// ModifyPlan replaces the template when its parent changes.
func (r *PowerOutletTemplateResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	replaceOnTemplateParentChange(ctx, r.client, req, resp, templateDeviceType, templateModuleType)
}

// ModifyPlan replaces the template when its parent changes.
func (r *InterfaceTemplateResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	replaceOnTemplateParentChange(ctx, r.client, req, resp, templateDeviceType, templateModuleType)
}

// ModifyPlan plans the rear port mappings, and replaces the template when its
// parent changes.
func (r *FrontPortTemplateResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	planFrontPortMappings(ctx, r.client, req, resp, plannedRearPortTemplate(ctx, r.client, req, &resp.Diagnostics))
	replaceOnTemplateParentChange(ctx, r.client, req, resp, templateDeviceType, templateModuleType)
}

// ModifyPlan replaces the template when its parent changes, and records the number
// of positions for the front port templates.
func (r *RearPortTemplateResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	recordRearPortTemplatePlan(ctx, r.client, req, resp)
	replaceOnTemplateParentChange(ctx, r.client, req, resp, templateDeviceType, templateModuleType)
}

// ModifyPlan replaces the template when its parent changes.
func (r *ModuleBayTemplateResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	moduleBayTemplateTypes.requireRelease(ctx, r.client, req, resp)
	replaceOnTemplateParentChange(ctx, r.client, req, resp, templateDeviceType, templateModuleType)
}

// ModifyPlan replaces the template when its parent changes.
func (r *DeviceBayTemplateResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	replaceOnTemplateParentChange(ctx, r.client, req, resp, templateDeviceType)
}

// ModifyPlan replaces the template when its parent changes.
func (r *InventoryItemTemplateResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	replaceOnTemplateParentChange(ctx, r.client, req, resp, templateDeviceType)
}
