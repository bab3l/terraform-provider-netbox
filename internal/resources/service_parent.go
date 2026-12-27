package resources

import (
	"context"
	"strconv"

	"github.com/bab3l/go-netbox"
	lookup "github.com/bab3l/terraform-provider-netbox/internal/netboxlookup"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// A service's parent can be written in two forms: parent_object_type with
// parent_object_id, or the deprecated aliases device and virtual_machine. The
// configured form keeps the value the user wrote; the other one is computed.

var (
	_ resource.ResourceWithConfigValidators = &ServiceResource{}
	_ resource.ResourceWithModifyPlan       = &ServiceResource{}
)

// ConfigValidators requires one parent, in one form. Every NetBox release
// rejects a service without a parent.
func (r *ServiceResource) ConfigValidators(_ context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.ExactlyOneOf(path.MatchRoot("parent_object_type"), path.MatchRoot("device"), path.MatchRoot("virtual_machine")),
		resourcevalidator.RequiredTogether(path.MatchRoot("parent_object_type"), path.MatchRoot("parent_object_id")),
	}
}

// ModifyPlan plans the forms of the parent and the ports that aren't configured
// from those that are.
func (r *ServiceResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	r.requireOwner(ctx, req, resp)
	if req.Plan.Raw.IsNull() {
		return // destroy
	}
	var config, plan, state ServiceResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if !req.State.Raw.IsNull() {
		resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	}
	if resp.Diagnostics.HasError() {
		return
	}

	planServiceParent(&config, &state, &plan)
	if plan.ParentObjectType.ValueString() == utils.ServiceParentFHRPGroup &&
		!netboxversion.Require(r.client, netboxversion.ServiceParentObject, path.Root("parent_object_type"), &resp.Diagnostics) {
		return
	}

	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("parent_object_type"), plan.ParentObjectType)...)
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("parent_object_id"), plan.ParentObjectID)...)
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("device"), plan.Device)...)
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("virtual_machine"), plan.VirtualMachine)...)
	planPortMappings(ctx, r.client, req, resp)
}

// planServiceParent fills in the parent attributes that aren't configured. The
// framework has marked them unknown if the plan changes anything; otherwise they
// hold the state's value, which is null in a state written before the provider
// had them. A null stays, so that such a state plans no change.
func planServiceParent(config, state, plan *ServiceResourceModel) {
	configured := 0
	for _, isNull := range []bool{config.ParentObjectType.IsNull(), config.Device.IsNull(), config.VirtualMachine.IsNull()} {
		if !isNull {
			configured++
		}
	}
	if configured != 1 {
		return // values still unknown decide which form is used
	}

	planAlias := func(alias, stateAlias types.String, objectType string) types.String {
		switch {
		case plan.ParentObjectType.IsUnknown():
			return types.StringUnknown()
		case plan.ParentObjectType.ValueString() != objectType:
			return types.StringNull()
		case alias.IsNull():
			return alias
		case plan.ParentObjectID.IsUnknown():
			return types.StringUnknown()
		case !stateAlias.IsNull() && plan.ParentObjectType.Equal(state.ParentObjectType) && plan.ParentObjectID.Equal(state.ParentObjectID):
			return stateAlias
		default:
			return types.StringValue(strconv.FormatInt(plan.ParentObjectID.ValueInt64(), 10))
		}
	}
	planParent := func(alias, stateAlias types.String, objectType string) {
		if plan.ParentObjectType.IsNull() && plan.ParentObjectID.IsNull() {
			return
		}
		plan.ParentObjectType = types.StringValue(objectType)
		if alias.Equal(stateAlias) && !state.ParentObjectID.IsNull() {
			plan.ParentObjectID = state.ParentObjectID
		} else {
			plan.ParentObjectID = types.Int64Unknown()
		}
	}

	switch {
	case !config.Device.IsNull():
		planParent(plan.Device, state.Device, utils.ServiceParentDevice)
		plan.VirtualMachine = types.StringNull()
	case !config.VirtualMachine.IsNull():
		planParent(plan.VirtualMachine, state.VirtualMachine, utils.ServiceParentVirtualMachine)
		plan.Device = types.StringNull()
	default:
		plan.Device = planAlias(plan.Device, state.Device, utils.ServiceParentDevice)
		plan.VirtualMachine = planAlias(plan.VirtualMachine, state.VirtualMachine, utils.ServiceParentVirtualMachine)
	}
}

// setServiceParent writes the planned parent to a request.
func (r *ServiceResource) setServiceParent(ctx context.Context, apiReq *netbox.WritableServiceRequest, plan *ServiceResourceModel, diags *diag.Diagnostics) {
	objectType, objectID := plan.ParentObjectType.ValueString(), plan.ParentObjectID.ValueInt64()
	if !utils.IsSet(plan.ParentObjectType) || !utils.IsSet(plan.ParentObjectID) {
		var id *int64
		var lookupDiags diag.Diagnostics
		switch {
		case utils.IsSet(plan.Device):
			objectType = utils.ServiceParentDevice
			id, lookupDiags = lookup.LookupDevice(ctx, r.client, plan.Device.ValueString())
		case utils.IsSet(plan.VirtualMachine):
			objectType = utils.ServiceParentVirtualMachine
			id, lookupDiags = lookup.LookupVirtualMachine(ctx, r.client, plan.VirtualMachine.ValueString())
		default:
			diags.AddAttributeError(path.Root("parent_object_type"), "Missing service parent",
				"A service needs parent_object_type and parent_object_id.")
			return
		}
		diags.Append(lookupDiags...)
		if lookupDiags.HasError() {
			return
		}
		objectID = *id
	}

	// go-netbox always sends these two. NetBox before 4.3 ignores them.
	apiReq.SetParentObjectType(objectType)
	apiReq.SetParentObjectId(objectID)
	if netboxversion.Supports(r.client, netboxversion.ServiceParentObject) {
		return
	}

	var device, vm interface{}
	switch objectType {
	case utils.ServiceParentDevice:
		device = objectID
	case utils.ServiceParentVirtualMachine:
		vm = objectID
	default:
		netboxversion.Require(r.client, netboxversion.ServiceParentObject, path.Root("parent_object_type"), diags)
		return
	}
	utils.SetLegacyField(&apiReq.AdditionalProperties, "device", device)
	utils.SetLegacyField(&apiReq.AdditionalProperties, "virtual_machine", vm)
}

// mapServiceParent maps a response's parent to both forms.
func mapServiceParent(service *netbox.Service, data *ServiceResourceModel) {
	device, vm := data.Device, data.VirtualMachine
	data.ParentObjectType, data.ParentObjectID = types.StringNull(), types.Int64Null()
	data.Device, data.VirtualMachine = types.StringNull(), types.StringNull()

	parent := utils.ServiceParentFromAPI(service)
	if parent == nil {
		return
	}
	data.ParentObjectType = types.StringValue(parent.ObjectType)
	data.ParentObjectID = types.Int64Value(parent.ID)
	switch parent.ObjectType {
	case utils.ServiceParentDevice:
		data.Device = serviceParentAlias(device, parent)
	case utils.ServiceParentVirtualMachine:
		data.VirtualMachine = serviceParentAlias(vm, parent)
	}
}

// serviceParentAlias keeps an alias as written while it names the parent. A
// computed alias is the parent's ID.
func serviceParentAlias(current types.String, parent *utils.ServiceParent) types.String {
	if current.IsUnknown() {
		current = types.StringNull()
	}
	return utils.UpdateReferenceAttribute(current, parent.Name, "", parent.ID)
}
