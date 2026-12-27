package resources

import (
	"context"
	"fmt"
	"net/http"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxlookup"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// CoolingIntakeResourceModel describes the resource data model.
type CoolingIntakeResourceModel struct {
	ID             types.String  `tfsdk:"id"`
	Device         types.String  `tfsdk:"device"`
	Name           types.String  `tfsdk:"name"`
	Label          types.String  `tfsdk:"label"`
	Type           types.String  `tfsdk:"type"`
	Diameter       types.Float64 `tfsdk:"diameter"`
	DiameterUnit   types.String  `tfsdk:"diameter_unit"`
	MaxFlow        types.Float64 `tfsdk:"max_flow"`
	MaxFlowUnit    types.String  `tfsdk:"max_flow_unit"`
	CoolingOutflow types.Int64   `tfsdk:"cooling_outflow"`
	Description    types.String  `tfsdk:"description"`
	Tags           types.Set     `tfsdk:"tags"`
	CustomFields   types.Set     `tfsdk:"custom_fields"`
	OwnerModel
}

// NewCoolingIntakeResource returns a new cooling intake resource.
func NewCoolingIntakeResource() resource.Resource {
	attributes := coolingComponentAttributes("cooling intake", coolingFlowAttributes("Maximum flow of coolant that the intake supports"))
	attributes["cooling_outflow"] = schema.Int64Attribute{
		MarkdownDescription: "The ID of the cooling outflow that supplies this intake, usually on another device. Intakes and outflows cannot form a loop.",
		Optional:            true,
	}
	return newCoolingResource(coolingObject[CoolingIntakeResourceModel, netbox.WritableCoolingIntakeRequest, netbox.CoolingIntake]{
		typeName:     "cooling_intake",
		name:         "cooling intake",
		description:  "Manages a cooling intake in NetBox: a port through which a device, such as a server or a coolant distribution unit (CDU), receives coolant. NetBox does not use cables for coolant: `cooling_outflow` connects the intake to the outflow that supplies it.",
		attributes:   attributes,
		parents:      []templateParent{coolingDevice},
		id:           func(data *CoolingIntakeResourceModel) *types.String { return &data.ID },
		customFields: func(data *CoolingIntakeResourceModel) *types.Set { return &data.CustomFields },
		owner:        func(data *CoolingIntakeResourceModel) *OwnerModel { return &data.OwnerModel },
		ownerOf:      func(object *netbox.CoolingIntake) netbox.NullableBriefOwner { return object.Owner },
		buildRequest: buildCoolingIntakeRequest,
		mapToState:   mapCoolingIntakeToState,
		create: func(ctx context.Context, api netbox.DcimAPI, request netbox.WritableCoolingIntakeRequest) (*netbox.CoolingIntake, *http.Response, error) {
			return api.DcimCoolingIntakesCreate(ctx).WritableCoolingIntakeRequest(request).Execute()
		},
		retrieve: func(ctx context.Context, api netbox.DcimAPI, id int64) (*netbox.CoolingIntake, *http.Response, error) {
			return api.DcimCoolingIntakesRetrieve(ctx, id).Execute()
		},
		update: func(ctx context.Context, api netbox.DcimAPI, id int64, request netbox.WritableCoolingIntakeRequest) (*netbox.CoolingIntake, *http.Response, error) {
			return api.DcimCoolingIntakesUpdate(ctx, id).WritableCoolingIntakeRequest(request).Execute()
		},
		destroy: func(ctx context.Context, api netbox.DcimAPI, id int64) (*http.Response, error) {
			return api.DcimCoolingIntakesDestroy(ctx, id).Execute()
		},
	})
}

func buildCoolingIntakeRequest(ctx context.Context, client *netbox.APIClient, plan, state *CoolingIntakeResourceModel, diags *diag.Diagnostics) *netbox.WritableCoolingIntakeRequest {
	device := coolingRequiredReference(ctx, client, plan.Device, netboxlookup.LookupDevice, diags)
	request := netbox.NewWritableCoolingIntakeRequest(*device, plan.Name.ValueString())
	utils.ApplyLabel(request, plan.Label)
	request.Type = *netbox.NewNullableCoolingIntakeTypeValue(coolingChoice[netbox.CoolingIntakeTypeValue](plan.Type))
	request.Diameter = *netbox.NewNullableFloat64(plan.Diameter.ValueFloat64Pointer())
	request.DiameterUnit = *netbox.NewNullableCoolingIntakeDiameterUnitValue(coolingChoice[netbox.CoolingIntakeDiameterUnitValue](plan.DiameterUnit))
	request.MaxFlow = *netbox.NewNullableFloat64(plan.MaxFlow.ValueFloat64Pointer())
	request.MaxFlowUnit = *netbox.NewNullableCoolingIntakeMaxFlowUnitValue(coolingChoice[netbox.CoolingIntakeMaxFlowUnitValue](plan.MaxFlowUnit))
	request.CoolingOutflow = *netbox.NewNullableInt64(plan.CoolingOutflow.ValueInt64Pointer())
	utils.ApplyDescription(request, plan.Description)
	utils.ApplyTagsFromSlugs(ctx, client, request, plan.Tags, diags)
	plan.setOwner(ctx, client, &request.Owner, state.Owner, diags)
	utils.ApplyCustomFieldsWithMerge(ctx, request, plan.CustomFields, state.CustomFields, diags)
	return request
}

func mapCoolingIntakeToState(ctx context.Context, object *netbox.CoolingIntake, data *CoolingIntakeResourceModel, diags *diag.Diagnostics) {
	data.ID = types.StringValue(fmt.Sprintf("%d", object.GetId()))
	data.Device = utils.UpdateReferenceAttribute(data.Device, object.Device.GetName(), "", object.Device.GetId())
	data.Name = types.StringValue(object.GetName())
	data.Label = utils.StringFromAPI(object.HasLabel(), object.GetLabel, data.Label)
	data.Type = coolingChoiceFromAPI(object.Type.Get().GetValue())
	data.Diameter = types.Float64PointerValue(object.Diameter.Get())
	data.DiameterUnit = coolingChoiceFromAPI(object.DiameterUnit.Get().GetValue())
	data.MaxFlow = types.Float64PointerValue(object.MaxFlow.Get())
	data.MaxFlowUnit = coolingChoiceFromAPI(object.MaxFlowUnit.Get().GetValue())
	if outflow := object.CoolingOutflow.Get(); outflow != nil {
		data.CoolingOutflow = types.Int64Value(outflow.GetId())
	} else {
		data.CoolingOutflow = types.Int64Null()
	}
	data.Description = utils.StringFromAPI(object.HasDescription(), object.GetDescription, data.Description)
	data.Tags = utils.PopulateTagsSlugFilteredToOwned(ctx, object.HasTags(), object.GetTags(), data.Tags)
	data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, data.CustomFields, object.GetCustomFields(), diags)
}
