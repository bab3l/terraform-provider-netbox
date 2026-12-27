package resources

import (
	"context"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/choices"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework-validators/float64validator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.ResourceWithModifyPlan = &DeviceTypeResource{}
	_ resource.ResourceWithModifyPlan = &RackTypeResource{}
)

var (
	// A new device without a cooling method gets the one of its device type.
	coolingMethodManaged = newLaterAttribute("cooling_method", netboxversion.Cooling)

	coolingCapabilityManaged = newLaterAttribute("cooling_capability", netboxversion.Cooling)
	coolingCapacityManaged   = newLaterAttribute("cooling_capacity", netboxversion.Cooling)

	// NetBox copies them from the rack type whenever it saves a rack that has one.
	rackCoolingCapabilityManaged = laterAttribute{managedAttribute{name: "cooling_capability", newlyRead: true, inheritedFrom: "rack_type"}, netboxversion.Cooling}
	rackCoolingCapacityManaged   = laterAttribute{managedAttribute{name: "cooling_capacity", newlyRead: true, inheritedFrom: "rack_type"}, netboxversion.Cooling}
)

func coolingMethodAttribute(description string) schema.StringAttribute {
	return schema.StringAttribute{
		MarkdownDescription: coolingMethodManaged.describe(description + " Valid values: " + choices.List(netbox.AllowedDeviceCoolingMethodValueEnumValues) + "."),
		Optional:            true,
		Computed:            true,
		Validators:          []validator.String{choices.OneOf(netbox.AllowedDeviceCoolingMethodValueEnumValues)},
		PlanModifiers:       []planmodifier.String{coolingMethodManaged.planModifier()},
	}
}

func coolingCapabilityAttribute(a laterAttribute, description string) schema.StringAttribute {
	return schema.StringAttribute{
		MarkdownDescription: a.describe(description + " Valid values: " + choices.List(netbox.AllowedRackCoolingCapabilityValueEnumValues) + "."),
		Optional:            true,
		Computed:            true,
		Validators:          []validator.String{choices.OneOf(netbox.AllowedRackCoolingCapabilityValueEnumValues)},
		PlanModifiers:       []planmodifier.String{a.planModifier()},
	}
}

func rackCoolingCapacityAttribute(a laterAttribute, description string) schema.Float64Attribute {
	return schema.Float64Attribute{
		MarkdownDescription: a.describe(description),
		Optional:            true,
		Computed:            true,
		Validators:          []validator.Float64{float64validator.AtLeast(0)},
		PlanModifiers:       []planmodifier.Float64{a.planModifier()},
	}
}

// ModifyPlan refuses attributes that the NetBox release doesn't have.
func (r *DeviceTypeResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	r.requireOwner(ctx, req, resp)
	coolingMethodManaged.requireRelease(ctx, r.client, req, resp)
}

// ModifyPlan refuses attributes that the NetBox release doesn't have.
func (r *RackTypeResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	r.requireOwner(ctx, req, resp)
	coolingCapabilityManaged.requireRelease(ctx, r.client, req, resp)
	coolingCapacityManaged.requireRelease(ctx, r.client, req, resp)
}

// sendCooling returns whether a request must mention an attribute: to set it, or
// to clear one that was removed. The state is null for Create.
func sendCooling(plan, state attr.Value) bool {
	return utils.IsSet(plan) || plan.IsNull() && !state.IsNull()
}

func writeRackCooling(request *netbox.WritableRackRequest, plan, state *RackResourceModel) {
	if sendCooling(plan.CoolingCapability, state.CoolingCapability) {
		request.CoolingCapability = *netbox.NewNullableRackCoolingCapabilityValue(coolingChoice[netbox.RackCoolingCapabilityValue](plan.CoolingCapability))
	}
	if sendCooling(plan.CoolingCapacity, state.CoolingCapacity) {
		request.CoolingCapacity = *netbox.NewNullableFloat64(plan.CoolingCapacity.ValueFloat64Pointer())
	}
}

func readRackCooling(rack *netbox.Rack, data *RackResourceModel) {
	data.CoolingCapability = coolingChoiceFromAPI(rack.CoolingCapability.Get().GetValue())
	data.CoolingCapacity = types.Float64PointerValue(rack.CoolingCapacity.Get())
}

func writeRackTypeCooling(request *netbox.WritableRackTypeRequest, plan, state *RackTypeResourceModel) {
	if sendCooling(plan.CoolingCapability, state.CoolingCapability) {
		request.CoolingCapability = *netbox.NewNullableRackTypeCoolingCapabilityValue(coolingChoice[netbox.RackTypeCoolingCapabilityValue](plan.CoolingCapability))
	}
	if sendCooling(plan.CoolingCapacity, state.CoolingCapacity) {
		request.CoolingCapacity = *netbox.NewNullableFloat64(plan.CoolingCapacity.ValueFloat64Pointer())
	}
}

func readRackTypeCooling(rackType *netbox.RackType, data *RackTypeResourceModel) {
	data.CoolingCapability = coolingChoiceFromAPI(rackType.CoolingCapability.Get().GetValue())
	data.CoolingCapacity = types.Float64PointerValue(rackType.CoolingCapacity.Get())
}
