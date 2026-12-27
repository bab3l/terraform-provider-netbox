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

// CoolingFeedDataSourceModel describes the data source data model.
type CoolingFeedDataSourceModel struct {
	ID              types.String  `tfsdk:"id"`
	Name            types.String  `tfsdk:"name"`
	DisplayName     types.String  `tfsdk:"display_name"`
	CoolingSourceID types.Int64   `tfsdk:"cooling_source_id"`
	CoolingSource   types.String  `tfsdk:"cooling_source"`
	RackID          types.Int64   `tfsdk:"rack_id"`
	Rack            types.String  `tfsdk:"rack"`
	TenantID        types.Int64   `tfsdk:"tenant_id"`
	Tenant          types.String  `tfsdk:"tenant"`
	Status          types.String  `tfsdk:"status"`
	CoolingCapacity types.Float64 `tfsdk:"cooling_capacity"`
	MaxFlow         types.Float64 `tfsdk:"max_flow"`
	MaxFlowUnit     types.String  `tfsdk:"max_flow_unit"`
	Description     types.String  `tfsdk:"description"`
	Comments        types.String  `tfsdk:"comments"`
	Tags            types.List    `tfsdk:"tags"`
	CustomFields    types.Set     `tfsdk:"custom_fields"`
	OwnerModel
}

// NewCoolingFeedDataSource returns a new cooling feed data source.
func NewCoolingFeedDataSource() datasource.DataSource {
	return newCoolingDataSource(coolingObject[CoolingFeedDataSourceModel, netbox.CoolingFeed]{
		typeName: "cooling_feed",
		name:     "cooling feed",
		parents:  []string{"cooling_source_id"},
		tagged:   true,
		attributes: map[string]schema.Attribute{
			"cooling_source":   nbschema.DSComputedStringAttribute("Name of the cooling source that supplies the feed."),
			"rack":             nbschema.DSComputedStringAttribute("Name of the rack the feed serves."),
			"rack_id":          nbschema.DSComputedInt64Attribute("ID of the rack the feed serves."),
			"tenant":           nbschema.DSComputedStringAttribute("Name of the tenant the feed belongs to."),
			"tenant_id":        nbschema.DSComputedInt64Attribute("ID of the tenant the feed belongs to."),
			"status":           nbschema.DSComputedStringAttribute("Status of the cooling feed."),
			"cooling_capacity": nbschema.DSComputedFloat64Attribute("Rated cooling capacity in kilowatts."),
			"max_flow":         nbschema.DSComputedFloat64Attribute("Maximum flow of coolant that the loop supports."),
			"max_flow_unit":    nbschema.DSComputedStringAttribute("Unit of `max_flow`."),
			"comments":         nbschema.DSComputedStringAttribute("Comments for the cooling feed."),
		},
		key:        func(data *CoolingFeedDataSourceModel) (id, name types.String) { return data.ID, data.Name },
		mapToState: mapCoolingFeedToState,
		retrieve: func(ctx context.Context, api netbox.DcimAPI, id int64) (*netbox.CoolingFeed, *http.Response, error) {
			return api.DcimCoolingFeedsRetrieve(ctx, id).Execute()
		},
		list: func(ctx context.Context, api netbox.DcimAPI, data *CoolingFeedDataSourceModel) ([]netbox.CoolingFeed, *http.Response, error) {
			request := api.DcimCoolingFeedsList(ctx).Name([]string{data.Name.ValueString()})
			if utils.IsSet(data.CoolingSourceID) {
				request = request.CoolingSourceId([]int64{data.CoolingSourceID.ValueInt64()})
			}
			list, httpResp, err := request.Execute()
			return list.GetResults(), httpResp, err
		},
	})
}

func mapCoolingFeedToState(ctx context.Context, object *netbox.CoolingFeed, data *CoolingFeedDataSourceModel, diags *diag.Diagnostics) {
	data.ID = types.StringValue(fmt.Sprintf("%d", object.GetId()))
	data.Name = types.StringValue(object.GetName())
	data.DisplayName = types.StringValue(object.GetDisplay())
	data.CoolingSourceID, data.CoolingSource = coolingRelated(&object.CoolingSource, (*netbox.BriefCoolingSource).GetName)
	data.RackID, data.Rack = coolingRelated(object.Rack.Get(), (*netbox.BriefRack).GetName)
	data.TenantID, data.Tenant = coolingRelated(object.Tenant.Get(), (*netbox.BriefTenant).GetName)
	data.Status = coolingChoiceFromAPI(object.Status.GetValue())
	data.CoolingCapacity = types.Float64PointerValue(object.CoolingCapacity.Get())
	data.MaxFlow = types.Float64PointerValue(object.MaxFlow.Get())
	data.MaxFlowUnit = coolingChoiceFromAPI(object.MaxFlowUnit.Get().GetValue())
	data.Description = utils.StringFromAPI(object.HasDescription(), object.GetDescription, data.Description)
	data.Comments = utils.StringFromAPI(object.HasComments(), object.GetComments, data.Comments)
	data.Tags = utils.PopulateTagsSlugListFromAPI(ctx, object.HasTags(), object.GetTags(), diags)
	data.CustomFields = utils.CustomFieldsSetFromAPI(ctx, object.HasCustomFields(), object.GetCustomFields(), diags)
	data.OwnerModel = ownerFromAPI(object.Owner)
}
