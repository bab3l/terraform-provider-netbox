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

// CoolingOutflowDataSourceModel describes the data source data model.
type CoolingOutflowDataSourceModel struct {
	ID              types.String  `tfsdk:"id"`
	Name            types.String  `tfsdk:"name"`
	DisplayName     types.String  `tfsdk:"display_name"`
	DeviceID        types.Int64   `tfsdk:"device_id"`
	Device          types.String  `tfsdk:"device"`
	CoolingIntakeID types.Int64   `tfsdk:"cooling_intake_id"`
	CoolingIntake   types.String  `tfsdk:"cooling_intake"`
	Label           types.String  `tfsdk:"label"`
	Type            types.String  `tfsdk:"type"`
	Diameter        types.Float64 `tfsdk:"diameter"`
	DiameterUnit    types.String  `tfsdk:"diameter_unit"`
	Description     types.String  `tfsdk:"description"`
	Tags            types.List    `tfsdk:"tags"`
	CustomFields    types.Set     `tfsdk:"custom_fields"`
	OwnerModel
}

// NewCoolingOutflowDataSource returns a new cooling outflow data source.
func NewCoolingOutflowDataSource() datasource.DataSource {
	return newCoolingDataSource(coolingObject[CoolingOutflowDataSourceModel, netbox.CoolingOutflow]{
		typeName: "cooling_outflow",
		name:     "cooling outflow",
		parents:  []string{"device_id"},
		tagged:   true,
		attributes: map[string]schema.Attribute{
			"device":            nbschema.DSComputedStringAttribute("Name of the device of the cooling outflow."),
			"cooling_intake":    nbschema.DSComputedStringAttribute("Name of the cooling intake that supplies this outflow."),
			"cooling_intake_id": nbschema.DSComputedInt64Attribute("ID of the cooling intake that supplies this outflow."),
			"label":             nbschema.DSComputedStringAttribute("Physical label of the cooling outflow."),
			"type":              nbschema.DSComputedStringAttribute("Type of connector."),
			"diameter":          nbschema.DSComputedFloat64Attribute("Inner diameter of the connection."),
			"diameter_unit":     nbschema.DSComputedStringAttribute("Unit of `diameter`."),
		},
		key:        func(data *CoolingOutflowDataSourceModel) (id, name types.String) { return data.ID, data.Name },
		mapToState: mapCoolingOutflowToState,
		retrieve: func(ctx context.Context, api netbox.DcimAPI, id int64) (*netbox.CoolingOutflow, *http.Response, error) {
			return api.DcimCoolingOutflowsRetrieve(ctx, id).Execute()
		},
		list: func(ctx context.Context, api netbox.DcimAPI, data *CoolingOutflowDataSourceModel) ([]netbox.CoolingOutflow, *http.Response, error) {
			request := api.DcimCoolingOutflowsList(ctx).Name([]string{data.Name.ValueString()})
			if utils.IsSet(data.DeviceID) {
				request = request.DeviceId([]int64{data.DeviceID.ValueInt64()})
			}
			list, httpResp, err := request.Execute()
			return list.GetResults(), httpResp, err
		},
	})
}

func mapCoolingOutflowToState(ctx context.Context, object *netbox.CoolingOutflow, data *CoolingOutflowDataSourceModel, diags *diag.Diagnostics) {
	data.ID = types.StringValue(fmt.Sprintf("%d", object.GetId()))
	data.Name = types.StringValue(object.GetName())
	data.DisplayName = types.StringValue(object.GetDisplay())
	data.DeviceID, data.Device = coolingRelated(&object.Device, (*netbox.BriefDevice).GetName)
	data.CoolingIntakeID, data.CoolingIntake = coolingRelated(object.CoolingIntake.Get(), (*netbox.BriefCoolingIntake).GetName)
	data.Label = utils.StringFromAPI(object.HasLabel(), object.GetLabel, data.Label)
	data.Type = coolingChoiceFromAPI(object.Type.Get().GetValue())
	data.Diameter = types.Float64PointerValue(object.Diameter.Get())
	data.DiameterUnit = coolingChoiceFromAPI(object.DiameterUnit.Get().GetValue())
	data.Description = utils.StringFromAPI(object.HasDescription(), object.GetDescription, data.Description)
	data.Tags = utils.PopulateTagsSlugListFromAPI(ctx, object.HasTags(), object.GetTags(), diags)
	data.CustomFields = utils.CustomFieldsSetFromAPI(ctx, object.HasCustomFields(), object.GetCustomFields(), diags)
	data.OwnerModel = ownerFromAPI(object.Owner)
}
