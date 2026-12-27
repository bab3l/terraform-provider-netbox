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

// CoolingOutflowResourceModel describes the resource data model.
type CoolingOutflowResourceModel struct {
	ID            types.String  `tfsdk:"id"`
	Device        types.String  `tfsdk:"device"`
	Name          types.String  `tfsdk:"name"`
	Label         types.String  `tfsdk:"label"`
	Type          types.String  `tfsdk:"type"`
	Diameter      types.Float64 `tfsdk:"diameter"`
	DiameterUnit  types.String  `tfsdk:"diameter_unit"`
	CoolingIntake types.Int64   `tfsdk:"cooling_intake"`
	Description   types.String  `tfsdk:"description"`
	Tags          types.Set     `tfsdk:"tags"`
	CustomFields  types.Set     `tfsdk:"custom_fields"`
	OwnerModel
}

// NewCoolingOutflowResource returns a new cooling outflow resource.
func NewCoolingOutflowResource() resource.Resource {
	attributes := coolingComponentAttributes("cooling outflow", map[string]schema.Attribute{
		"cooling_intake": schema.Int64Attribute{
			MarkdownDescription: "The ID of the cooling intake that supplies this outflow. It must be on the same device.",
			Optional:            true,
		},
	})
	return newCoolingResource(coolingObject[CoolingOutflowResourceModel, netbox.WritableCoolingOutflowRequest, netbox.CoolingOutflow]{
		typeName:     "cooling_outflow",
		name:         "cooling outflow",
		description:  "Manages a cooling outflow in NetBox: a port through which a device, such as a coolant distribution unit (CDU) or a manifold, supplies coolant. NetBox does not use cables for coolant: each `netbox_cooling_intake` refers to the outflow that supplies it.",
		attributes:   attributes,
		parents:      []templateParent{coolingDevice},
		id:           func(data *CoolingOutflowResourceModel) *types.String { return &data.ID },
		customFields: func(data *CoolingOutflowResourceModel) *types.Set { return &data.CustomFields },
		owner:        func(data *CoolingOutflowResourceModel) *OwnerModel { return &data.OwnerModel },
		ownerOf:      func(object *netbox.CoolingOutflow) netbox.NullableBriefOwner { return object.Owner },
		buildRequest: buildCoolingOutflowRequest,
		mapToState:   mapCoolingOutflowToState,
		create: func(ctx context.Context, api netbox.DcimAPI, request netbox.WritableCoolingOutflowRequest) (*netbox.CoolingOutflow, *http.Response, error) {
			return api.DcimCoolingOutflowsCreate(ctx).WritableCoolingOutflowRequest(request).Execute()
		},
		retrieve: func(ctx context.Context, api netbox.DcimAPI, id int64) (*netbox.CoolingOutflow, *http.Response, error) {
			return api.DcimCoolingOutflowsRetrieve(ctx, id).Execute()
		},
		update: func(ctx context.Context, api netbox.DcimAPI, id int64, request netbox.WritableCoolingOutflowRequest) (*netbox.CoolingOutflow, *http.Response, error) {
			return api.DcimCoolingOutflowsUpdate(ctx, id).WritableCoolingOutflowRequest(request).Execute()
		},
		destroy: func(ctx context.Context, api netbox.DcimAPI, id int64) (*http.Response, error) {
			return api.DcimCoolingOutflowsDestroy(ctx, id).Execute()
		},
	})
}

func buildCoolingOutflowRequest(ctx context.Context, client *netbox.APIClient, plan, state *CoolingOutflowResourceModel, diags *diag.Diagnostics) *netbox.WritableCoolingOutflowRequest {
	device := coolingRequiredReference(ctx, client, plan.Device, netboxlookup.LookupDevice, diags)
	request := netbox.NewWritableCoolingOutflowRequest(*device, plan.Name.ValueString())
	utils.ApplyLabel(request, plan.Label)
	request.Type = *netbox.NewNullableCoolingOutflowTypeValue(coolingChoice[netbox.CoolingOutflowTypeValue](plan.Type))
	request.Diameter = *netbox.NewNullableFloat64(plan.Diameter.ValueFloat64Pointer())
	request.DiameterUnit = *netbox.NewNullableCoolingOutflowDiameterUnitValue(coolingChoice[netbox.CoolingOutflowDiameterUnitValue](plan.DiameterUnit))
	request.CoolingIntake = *netbox.NewNullableInt64(plan.CoolingIntake.ValueInt64Pointer())
	utils.ApplyDescription(request, plan.Description)
	utils.ApplyTagsFromSlugs(ctx, client, request, plan.Tags, diags)
	plan.setOwner(ctx, client, &request.Owner, state.Owner, diags)
	utils.ApplyCustomFieldsWithMerge(ctx, request, plan.CustomFields, state.CustomFields, diags)
	return request
}

func mapCoolingOutflowToState(ctx context.Context, object *netbox.CoolingOutflow, data *CoolingOutflowResourceModel, diags *diag.Diagnostics) {
	data.ID = types.StringValue(fmt.Sprintf("%d", object.GetId()))
	data.Device = utils.UpdateReferenceAttribute(data.Device, object.Device.GetName(), "", object.Device.GetId())
	data.Name = types.StringValue(object.GetName())
	data.Label = utils.StringFromAPI(object.HasLabel(), object.GetLabel, data.Label)
	data.Type = coolingChoiceFromAPI(object.Type.Get().GetValue())
	data.Diameter = types.Float64PointerValue(object.Diameter.Get())
	data.DiameterUnit = coolingChoiceFromAPI(object.DiameterUnit.Get().GetValue())
	if intake := object.CoolingIntake.Get(); intake != nil {
		data.CoolingIntake = types.Int64Value(intake.GetId())
	} else {
		data.CoolingIntake = types.Int64Null()
	}
	data.Description = utils.StringFromAPI(object.HasDescription(), object.GetDescription, data.Description)
	data.Tags = utils.PopulateTagsSlugFilteredToOwned(ctx, object.HasTags(), object.GetTags(), data.Tags)
	data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, data.CustomFields, object.GetCustomFields(), diags)
}
