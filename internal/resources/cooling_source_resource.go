package resources

import (
	"context"
	"fmt"
	"net/http"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/choices"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxlookup"
	nbschema "github.com/bab3l/terraform-provider-netbox/internal/schema"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// CoolingSourceResourceModel describes the resource data model.
type CoolingSourceResourceModel struct {
	ID              types.String  `tfsdk:"id"`
	Site            types.String  `tfsdk:"site"`
	Location        types.String  `tfsdk:"location"`
	Name            types.String  `tfsdk:"name"`
	Type            types.String  `tfsdk:"type"`
	Status          types.String  `tfsdk:"status"`
	FluidType       types.String  `tfsdk:"fluid_type"`
	CoolingCapacity types.Float64 `tfsdk:"cooling_capacity"`
	Description     types.String  `tfsdk:"description"`
	Comments        types.String  `tfsdk:"comments"`
	Tags            types.Set     `tfsdk:"tags"`
	CustomFields    types.Set     `tfsdk:"custom_fields"`
	OwnerModel
}

// NewCoolingSourceResource returns a new cooling source resource.
func NewCoolingSourceResource() resource.Resource {
	return newCoolingResource(coolingObject[CoolingSourceResourceModel, netbox.WritableCoolingSourceRequest, netbox.CoolingSource]{
		typeName:    "cooling_source",
		name:        "cooling source",
		description: "Manages a cooling source in NetBox: a chiller, cooling tower or other facility equipment that supplies cooling feeds.",
		attributes: map[string]schema.Attribute{
			"site":     nbschema.RequiredReferenceAttributeWithDiffSuppress("site", "The site of the cooling source (ID, name or slug)."),
			"location": nbschema.ReferenceAttributeWithDiffSuppress("location", "The location of the cooling source (ID, name or slug). It must be in the same site."),
			"name":     nbschema.NameAttribute("cooling source", 100),
			"type": schema.StringAttribute{
				MarkdownDescription: "Type of the cooling source. Valid values: " + choices.ExtensibleList(netbox.AllowedCoolingSourceTypeValueEnumValues) + ".",
				Required:            true,
			},
			"status": coolingStatusAttribute("cooling source", choices.ExtensibleList(netbox.AllowedCoolingSourceStatusValueEnumValues)),
			"fluid_type": schema.StringAttribute{
				MarkdownDescription: "The fluid that the cooling source supplies. Valid values: " + choices.List(netbox.AllowedCoolingSourceFluidTypeValueEnumValues) + ".",
				Optional:            true,
				Validators:          []validator.String{choices.OneOf(netbox.AllowedCoolingSourceFluidTypeValueEnumValues)},
			},
			"cooling_capacity": coolingCapacityAttribute("Total rated cooling capacity"),
			"comments":         nbschema.CommentsAttribute("cooling source"),
		},
		id:           func(data *CoolingSourceResourceModel) *types.String { return &data.ID },
		customFields: func(data *CoolingSourceResourceModel) *types.Set { return &data.CustomFields },
		owner:        func(data *CoolingSourceResourceModel) *OwnerModel { return &data.OwnerModel },
		ownerOf:      func(object *netbox.CoolingSource) netbox.NullableBriefOwner { return object.Owner },
		buildRequest: buildCoolingSourceRequest,
		mapToState:   mapCoolingSourceToState,
		create: func(ctx context.Context, api netbox.DcimAPI, request netbox.WritableCoolingSourceRequest) (*netbox.CoolingSource, *http.Response, error) {
			return api.DcimCoolingSourcesCreate(ctx).WritableCoolingSourceRequest(request).Execute()
		},
		retrieve: func(ctx context.Context, api netbox.DcimAPI, id int64) (*netbox.CoolingSource, *http.Response, error) {
			return api.DcimCoolingSourcesRetrieve(ctx, id).Execute()
		},
		update: func(ctx context.Context, api netbox.DcimAPI, id int64, request netbox.WritableCoolingSourceRequest) (*netbox.CoolingSource, *http.Response, error) {
			return api.DcimCoolingSourcesUpdate(ctx, id).WritableCoolingSourceRequest(request).Execute()
		},
		destroy: func(ctx context.Context, api netbox.DcimAPI, id int64) (*http.Response, error) {
			return api.DcimCoolingSourcesDestroy(ctx, id).Execute()
		},
	})
}

func buildCoolingSourceRequest(ctx context.Context, client *netbox.APIClient, plan, state *CoolingSourceResourceModel, diags *diag.Diagnostics) *netbox.WritableCoolingSourceRequest {
	site := coolingRequiredReference(ctx, client, plan.Site, netboxlookup.LookupSite, diags)
	request := netbox.NewWritableCoolingSourceRequest(*site, plan.Name.ValueString(), netbox.CoolingSourceTypeValue(plan.Type.ValueString()))
	request.Location = coolingReference(ctx, client, plan.Location, netboxlookup.LookupLocation, diags)
	request.Status = coolingChoice[netbox.CoolingSourceStatusValue](plan.Status)
	request.FluidType = *netbox.NewNullableCoolingSourceFluidTypeValue(coolingChoice[netbox.CoolingSourceFluidTypeValue](plan.FluidType))
	request.CoolingCapacity = *netbox.NewNullableFloat64(plan.CoolingCapacity.ValueFloat64Pointer())
	utils.ApplyDescription(request, plan.Description)
	utils.ApplyComments(request, plan.Comments)
	utils.ApplyTagsFromSlugs(ctx, client, request, plan.Tags, diags)
	plan.setOwner(ctx, client, &request.Owner, state.Owner, diags)
	utils.ApplyCustomFieldsWithMerge(ctx, request, plan.CustomFields, state.CustomFields, diags)
	return request
}

func mapCoolingSourceToState(ctx context.Context, object *netbox.CoolingSource, data *CoolingSourceResourceModel, diags *diag.Diagnostics) {
	data.ID = types.StringValue(fmt.Sprintf("%d", object.GetId()))
	data.Site = utils.UpdateReferenceAttribute(data.Site, object.Site.GetName(), object.Site.GetSlug(), object.Site.GetId())
	if location := object.Location.Get(); location != nil {
		data.Location = utils.UpdateReferenceAttribute(data.Location, location.GetName(), location.GetSlug(), location.GetId())
	} else {
		data.Location = types.StringNull()
	}
	data.Name = types.StringValue(object.GetName())
	data.Type = coolingChoiceFromAPI(object.Type.GetValue())
	data.Status = coolingChoiceFromAPI(object.Status.GetValue())
	data.FluidType = coolingChoiceFromAPI(object.FluidType.Get().GetValue())
	data.CoolingCapacity = types.Float64PointerValue(object.CoolingCapacity.Get())
	data.Description = utils.StringFromAPI(object.HasDescription(), object.GetDescription, data.Description)
	data.Comments = utils.StringFromAPI(object.HasComments(), object.GetComments, data.Comments)
	data.Tags = utils.PopulateTagsSlugFilteredToOwned(ctx, object.HasTags(), object.GetTags(), data.Tags)
	data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, data.CustomFields, object.GetCustomFields(), diags)
}
