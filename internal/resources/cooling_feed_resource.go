package resources

import (
	"context"
	"fmt"
	"maps"
	"net/http"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/choices"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxlookup"
	nbschema "github.com/bab3l/terraform-provider-netbox/internal/schema"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// CoolingFeedResourceModel describes the resource data model.
type CoolingFeedResourceModel struct {
	ID              types.String  `tfsdk:"id"`
	CoolingSource   types.String  `tfsdk:"cooling_source"`
	Rack            types.String  `tfsdk:"rack"`
	Name            types.String  `tfsdk:"name"`
	Status          types.String  `tfsdk:"status"`
	CoolingCapacity types.Float64 `tfsdk:"cooling_capacity"`
	MaxFlow         types.Float64 `tfsdk:"max_flow"`
	MaxFlowUnit     types.String  `tfsdk:"max_flow_unit"`
	Tenant          types.String  `tfsdk:"tenant"`
	Description     types.String  `tfsdk:"description"`
	Comments        types.String  `tfsdk:"comments"`
	Tags            types.Set     `tfsdk:"tags"`
	CustomFields    types.Set     `tfsdk:"custom_fields"`
	OwnerModel
}

// NewCoolingFeedResource returns a new cooling feed resource.
func NewCoolingFeedResource() resource.Resource {
	attributes := map[string]schema.Attribute{
		"cooling_source":   nbschema.RequiredReferenceAttributeWithDiffSuppress("cooling_source", "The cooling source that supplies the feed (ID or name)."),
		"rack":             nbschema.ReferenceAttributeWithDiffSuppress("rack", "The rack the feed serves (ID or name). It must be in the site of the cooling source."),
		"name":             nbschema.NameAttribute("cooling feed", 100),
		"status":           coolingStatusAttribute("cooling feed", choices.ExtensibleList(netbox.AllowedCoolingFeedStatusValueEnumValues)),
		"cooling_capacity": coolingCapacityAttribute("Rated cooling capacity"),
		"tenant":           nbschema.ReferenceAttributeWithDiffSuppress("tenant", "The tenant the feed belongs to (ID, name or slug)."),
		"comments":         nbschema.CommentsAttribute("cooling feed"),
	}
	maps.Copy(attributes, coolingFlowAttributes("Maximum flow of coolant that the loop supports"))
	return newCoolingResource(coolingObject[CoolingFeedResourceModel, netbox.WritableCoolingFeedRequest, netbox.CoolingFeed]{
		typeName: "cooling_feed",
		name:     "cooling feed",
		description: "Manages a cooling feed in NetBox: a coolant loop, supply and return, from a cooling source to a rack. " +
			"NetBox has no direct connection between feeds and cooling intakes: a feed serves the devices in its rack.",
		attributes:   attributes,
		id:           func(data *CoolingFeedResourceModel) *types.String { return &data.ID },
		customFields: func(data *CoolingFeedResourceModel) *types.Set { return &data.CustomFields },
		owner:        func(data *CoolingFeedResourceModel) *OwnerModel { return &data.OwnerModel },
		ownerOf:      func(object *netbox.CoolingFeed) netbox.NullableBriefOwner { return object.Owner },
		buildRequest: buildCoolingFeedRequest,
		mapToState:   mapCoolingFeedToState,
		create: func(ctx context.Context, api netbox.DcimAPI, request netbox.WritableCoolingFeedRequest) (*netbox.CoolingFeed, *http.Response, error) {
			return api.DcimCoolingFeedsCreate(ctx).WritableCoolingFeedRequest(request).Execute()
		},
		retrieve: func(ctx context.Context, api netbox.DcimAPI, id int64) (*netbox.CoolingFeed, *http.Response, error) {
			return api.DcimCoolingFeedsRetrieve(ctx, id).Execute()
		},
		update: func(ctx context.Context, api netbox.DcimAPI, id int64, request netbox.WritableCoolingFeedRequest) (*netbox.CoolingFeed, *http.Response, error) {
			return api.DcimCoolingFeedsUpdate(ctx, id).WritableCoolingFeedRequest(request).Execute()
		},
		destroy: func(ctx context.Context, api netbox.DcimAPI, id int64) (*http.Response, error) {
			return api.DcimCoolingFeedsDestroy(ctx, id).Execute()
		},
	})
}

func buildCoolingFeedRequest(ctx context.Context, client *netbox.APIClient, plan, state *CoolingFeedResourceModel, diags *diag.Diagnostics) *netbox.WritableCoolingFeedRequest {
	source := coolingRequiredReference(ctx, client, plan.CoolingSource, netboxlookup.LookupCoolingSource, diags)
	request := netbox.NewWritableCoolingFeedRequest(*source, plan.Name.ValueString())
	request.Rack = coolingReference(ctx, client, plan.Rack, netboxlookup.LookupRack, diags)
	request.Tenant = coolingReference(ctx, client, plan.Tenant, netboxlookup.LookupTenant, diags)
	request.Status = coolingChoice[netbox.CoolingFeedStatusValue](plan.Status)
	request.CoolingCapacity = *netbox.NewNullableFloat64(plan.CoolingCapacity.ValueFloat64Pointer())
	request.MaxFlow = *netbox.NewNullableFloat64(plan.MaxFlow.ValueFloat64Pointer())
	request.MaxFlowUnit = *netbox.NewNullableCoolingFeedMaxFlowUnitValue(coolingChoice[netbox.CoolingFeedMaxFlowUnitValue](plan.MaxFlowUnit))
	utils.ApplyDescription(request, plan.Description)
	utils.ApplyComments(request, plan.Comments)
	utils.ApplyTagsFromSlugs(ctx, client, request, plan.Tags, diags)
	plan.setOwner(ctx, client, &request.Owner, state.Owner, diags)
	utils.ApplyCustomFieldsWithMerge(ctx, request, plan.CustomFields, state.CustomFields, diags)
	return request
}

func mapCoolingFeedToState(ctx context.Context, object *netbox.CoolingFeed, data *CoolingFeedResourceModel, diags *diag.Diagnostics) {
	data.ID = types.StringValue(fmt.Sprintf("%d", object.GetId()))
	data.CoolingSource = utils.UpdateReferenceAttribute(data.CoolingSource, object.CoolingSource.GetName(), "", object.CoolingSource.GetId())
	if rack := object.Rack.Get(); rack != nil {
		data.Rack = utils.UpdateReferenceAttribute(data.Rack, rack.GetName(), "", rack.GetId())
	} else {
		data.Rack = types.StringNull()
	}
	if tenant := object.Tenant.Get(); tenant != nil {
		data.Tenant = utils.UpdateReferenceAttribute(data.Tenant, tenant.GetName(), tenant.GetSlug(), tenant.GetId())
	} else {
		data.Tenant = types.StringNull()
	}
	data.Name = types.StringValue(object.GetName())
	data.Status = coolingChoiceFromAPI(object.Status.GetValue())
	data.CoolingCapacity = types.Float64PointerValue(object.CoolingCapacity.Get())
	data.MaxFlow = types.Float64PointerValue(object.MaxFlow.Get())
	data.MaxFlowUnit = coolingChoiceFromAPI(object.MaxFlowUnit.Get().GetValue())
	data.Description = utils.StringFromAPI(object.HasDescription(), object.GetDescription, data.Description)
	data.Comments = utils.StringFromAPI(object.HasComments(), object.GetComments, data.Comments)
	data.Tags = utils.PopulateTagsSlugFilteredToOwned(ctx, object.HasTags(), object.GetTags(), data.Tags)
	data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, data.CustomFields, object.GetCustomFields(), diags)
}
