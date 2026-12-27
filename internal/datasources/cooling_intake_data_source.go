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

// CoolingIntakeDataSourceModel describes the data source data model.
type CoolingIntakeDataSourceModel struct {
	ID               types.String  `tfsdk:"id"`
	Name             types.String  `tfsdk:"name"`
	DisplayName      types.String  `tfsdk:"display_name"`
	DeviceID         types.Int64   `tfsdk:"device_id"`
	Device           types.String  `tfsdk:"device"`
	CoolingOutflowID types.Int64   `tfsdk:"cooling_outflow_id"`
	CoolingOutflow   types.String  `tfsdk:"cooling_outflow"`
	Label            types.String  `tfsdk:"label"`
	Type             types.String  `tfsdk:"type"`
	Diameter         types.Float64 `tfsdk:"diameter"`
	DiameterUnit     types.String  `tfsdk:"diameter_unit"`
	MaxFlow          types.Float64 `tfsdk:"max_flow"`
	MaxFlowUnit      types.String  `tfsdk:"max_flow_unit"`
	Description      types.String  `tfsdk:"description"`
	Tags             types.List    `tfsdk:"tags"`
	CustomFields     types.Set     `tfsdk:"custom_fields"`
	OwnerModel
}

// NewCoolingIntakeDataSource returns a new cooling intake data source.
func NewCoolingIntakeDataSource() datasource.DataSource {
	return newCoolingDataSource(coolingObject[CoolingIntakeDataSourceModel, netbox.CoolingIntake]{
		typeName: "cooling_intake",
		name:     "cooling intake",
		parents:  []string{"device_id"},
		tagged:   true,
		attributes: map[string]schema.Attribute{
			"device":             nbschema.DSComputedStringAttribute("Name of the device of the cooling intake."),
			"cooling_outflow":    nbschema.DSComputedStringAttribute("Name of the cooling outflow that supplies this intake."),
			"cooling_outflow_id": nbschema.DSComputedInt64Attribute("ID of the cooling outflow that supplies this intake."),
			"label":              nbschema.DSComputedStringAttribute("Physical label of the cooling intake."),
			"type":               nbschema.DSComputedStringAttribute("Type of connector."),
			"diameter":           nbschema.DSComputedFloat64Attribute("Inner diameter of the connection."),
			"diameter_unit":      nbschema.DSComputedStringAttribute("Unit of `diameter`."),
			"max_flow":           nbschema.DSComputedFloat64Attribute("Maximum flow of coolant that the intake supports."),
			"max_flow_unit":      nbschema.DSComputedStringAttribute("Unit of `max_flow`."),
		},
		key:        func(data *CoolingIntakeDataSourceModel) (id, name types.String) { return data.ID, data.Name },
		mapToState: mapCoolingIntakeToState,
		retrieve: func(ctx context.Context, api netbox.DcimAPI, id int64) (*netbox.CoolingIntake, *http.Response, error) {
			return api.DcimCoolingIntakesRetrieve(ctx, id).Execute()
		},
		list: func(ctx context.Context, api netbox.DcimAPI, data *CoolingIntakeDataSourceModel) ([]netbox.CoolingIntake, *http.Response, error) {
			request := api.DcimCoolingIntakesList(ctx).Name([]string{data.Name.ValueString()})
			if utils.IsSet(data.DeviceID) {
				request = request.DeviceId([]int64{data.DeviceID.ValueInt64()})
			}
			list, httpResp, err := request.Execute()
			return list.GetResults(), httpResp, err
		},
	})
}

func mapCoolingIntakeToState(ctx context.Context, object *netbox.CoolingIntake, data *CoolingIntakeDataSourceModel, diags *diag.Diagnostics) {
	data.ID = types.StringValue(fmt.Sprintf("%d", object.GetId()))
	data.Name = types.StringValue(object.GetName())
	data.DisplayName = types.StringValue(object.GetDisplay())
	data.DeviceID, data.Device = coolingRelated(&object.Device, (*netbox.BriefDevice).GetName)
	data.CoolingOutflowID, data.CoolingOutflow = coolingRelated(object.CoolingOutflow.Get(), (*netbox.NestedCoolingOutflow).GetName)
	data.Label = utils.StringFromAPI(object.HasLabel(), object.GetLabel, data.Label)
	data.Type = coolingChoiceFromAPI(object.Type.Get().GetValue())
	data.Diameter = types.Float64PointerValue(object.Diameter.Get())
	data.DiameterUnit = coolingChoiceFromAPI(object.DiameterUnit.Get().GetValue())
	data.MaxFlow = types.Float64PointerValue(object.MaxFlow.Get())
	data.MaxFlowUnit = coolingChoiceFromAPI(object.MaxFlowUnit.Get().GetValue())
	data.Description = utils.StringFromAPI(object.HasDescription(), object.GetDescription, data.Description)
	data.Tags = utils.PopulateTagsSlugListFromAPI(ctx, object.HasTags(), object.GetTags(), diags)
	data.CustomFields = utils.CustomFieldsSetFromAPI(ctx, object.HasCustomFields(), object.GetCustomFields(), diags)
	data.OwnerModel = ownerFromAPI(object.Owner)
}
