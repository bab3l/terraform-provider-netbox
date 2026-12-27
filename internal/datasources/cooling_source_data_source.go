package datasources

import (
	"context"
	"fmt"
	"net/http"

	"github.com/bab3l/go-netbox"
	nbschema "github.com/bab3l/terraform-provider-netbox/internal/schema"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// CoolingSourceDataSourceModel describes the data source data model.
type CoolingSourceDataSourceModel struct {
	ID              types.String  `tfsdk:"id"`
	Name            types.String  `tfsdk:"name"`
	DisplayName     types.String  `tfsdk:"display_name"`
	SiteID          types.Int64   `tfsdk:"site_id"`
	Site            types.String  `tfsdk:"site"`
	LocationID      types.Int64   `tfsdk:"location_id"`
	Location        types.String  `tfsdk:"location"`
	Type            types.String  `tfsdk:"type"`
	Status          types.String  `tfsdk:"status"`
	FluidType       types.String  `tfsdk:"fluid_type"`
	CoolingCapacity types.Float64 `tfsdk:"cooling_capacity"`
	Description     types.String  `tfsdk:"description"`
	Comments        types.String  `tfsdk:"comments"`
	Tags            types.List    `tfsdk:"tags"`
	CustomFields    types.Set     `tfsdk:"custom_fields"`
	OwnerModel
}

// NewCoolingSourceDataSource returns a new cooling source data source.
func NewCoolingSourceDataSource() datasource.DataSource {
	return newCoolingDataSource(coolingObject[CoolingSourceDataSourceModel, netbox.CoolingSource]{
		typeName: "cooling_source",
		name:     "cooling source",
		parents:  []string{"site_id"},
		tagged:   true,
		attributes: map[string]schema.Attribute{
			"site":             nbschema.DSComputedStringAttribute("Name of the site of the cooling source."),
			"location":         nbschema.DSComputedStringAttribute("Name of the location of the cooling source."),
			"location_id":      nbschema.DSComputedInt64Attribute("ID of the location of the cooling source."),
			"type":             nbschema.DSComputedStringAttribute("Type of the cooling source."),
			"status":           nbschema.DSComputedStringAttribute("Status of the cooling source."),
			"fluid_type":       nbschema.DSComputedStringAttribute("The fluid that the cooling source supplies."),
			"cooling_capacity": nbschema.DSComputedFloat64Attribute("Total rated cooling capacity in kilowatts."),
			"comments":         nbschema.DSComputedStringAttribute("Comments for the cooling source."),
		},
		key:        func(data *CoolingSourceDataSourceModel) (id, name types.String) { return data.ID, data.Name },
		mapToState: mapCoolingSourceToState,
		retrieve: func(ctx context.Context, api netbox.DcimAPI, id int64) (*netbox.CoolingSource, *http.Response, error) {
			return api.DcimCoolingSourcesRetrieve(ctx, id).Execute()
		},
		list: func(ctx context.Context, api netbox.DcimAPI, data *CoolingSourceDataSourceModel) ([]netbox.CoolingSource, *http.Response, error) {
			request := api.DcimCoolingSourcesList(ctx).Name([]string{data.Name.ValueString()})
			if utils.IsSet(data.SiteID) {
				request = request.SiteId([]int64{data.SiteID.ValueInt64()})
			}
			list, httpResp, err := request.Execute()
			return list.GetResults(), httpResp, err
		},
	})
}

func mapCoolingSourceToState(ctx context.Context, object *netbox.CoolingSource, data *CoolingSourceDataSourceModel, diags *diag.Diagnostics) {
	data.ID = types.StringValue(fmt.Sprintf("%d", object.GetId()))
	data.Name = types.StringValue(object.GetName())
	data.DisplayName = types.StringValue(object.GetDisplay())
	data.SiteID, data.Site = coolingRelated(&object.Site, (*netbox.BriefSite).GetName)
	data.LocationID, data.Location = coolingRelated(object.Location.Get(), (*netbox.BriefLocation).GetName)
	data.Type = coolingChoiceFromAPI(object.Type.GetValue())
	data.Status = coolingChoiceFromAPI(object.Status.GetValue())
	data.FluidType = coolingChoiceFromAPI(object.FluidType.Get().GetValue())
	data.CoolingCapacity = types.Float64PointerValue(object.CoolingCapacity.Get())
	data.Description = utils.StringFromAPI(object.HasDescription(), object.GetDescription, data.Description)
	data.Comments = utils.StringFromAPI(object.HasComments(), object.GetComments, data.Comments)
	data.Tags = utils.PopulateTagsSlugListFromAPI(ctx, object.HasTags(), object.GetTags(), diags)
	data.CustomFields = utils.CustomFieldsSetFromAPI(ctx, object.HasCustomFields(), object.GetCustomFields(), diags)
	data.OwnerModel = ownerFromAPI(object.Owner)
}
