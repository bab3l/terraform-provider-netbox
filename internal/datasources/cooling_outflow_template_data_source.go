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

// CoolingOutflowTemplateDataSourceModel describes the data source data model.
type CoolingOutflowTemplateDataSourceModel struct {
	ID              types.String  `tfsdk:"id"`
	Name            types.String  `tfsdk:"name"`
	DisplayName     types.String  `tfsdk:"display_name"`
	DeviceTypeID    types.Int64   `tfsdk:"device_type_id"`
	DeviceType      types.String  `tfsdk:"device_type"`
	ModuleTypeID    types.Int64   `tfsdk:"module_type_id"`
	ModuleType      types.String  `tfsdk:"module_type"`
	CoolingIntakeID types.Int64   `tfsdk:"cooling_intake_id"`
	CoolingIntake   types.String  `tfsdk:"cooling_intake"`
	Label           types.String  `tfsdk:"label"`
	Type            types.String  `tfsdk:"type"`
	Diameter        types.Float64 `tfsdk:"diameter"`
	DiameterUnit    types.String  `tfsdk:"diameter_unit"`
	Description     types.String  `tfsdk:"description"`
}

// NewCoolingOutflowTemplateDataSource returns a new cooling outflow template data source.
func NewCoolingOutflowTemplateDataSource() datasource.DataSource {
	return newCoolingDataSource(coolingObject[CoolingOutflowTemplateDataSourceModel, netbox.CoolingOutflowTemplate]{
		typeName: "cooling_outflow_template",
		name:     "cooling outflow template",
		parents:  []string{"device_type_id", "module_type_id"},
		attributes: map[string]schema.Attribute{
			"device_type":       nbschema.DSComputedStringAttribute("Model of the device type of the cooling outflow template."),
			"module_type":       nbschema.DSComputedStringAttribute("Model of the module type of the cooling outflow template."),
			"cooling_intake":    nbschema.DSComputedStringAttribute("Name of the cooling intake template that supplies this outflow."),
			"cooling_intake_id": nbschema.DSComputedInt64Attribute("ID of the cooling intake template that supplies this outflow."),
			"label":             nbschema.DSComputedStringAttribute("Physical label of the cooling outflow template."),
			"type":              nbschema.DSComputedStringAttribute("Type of connector."),
			"diameter":          nbschema.DSComputedFloat64Attribute("Inner diameter of the connection."),
			"diameter_unit":     nbschema.DSComputedStringAttribute("Unit of `diameter`."),
		},
		key:        func(data *CoolingOutflowTemplateDataSourceModel) (id, name types.String) { return data.ID, data.Name },
		mapToState: mapCoolingOutflowTemplateToState,
		retrieve: func(ctx context.Context, api netbox.DcimAPI, id int64) (*netbox.CoolingOutflowTemplate, *http.Response, error) {
			return api.DcimCoolingOutflowTemplatesRetrieve(ctx, id).Execute()
		},
		list: func(ctx context.Context, api netbox.DcimAPI, data *CoolingOutflowTemplateDataSourceModel) ([]netbox.CoolingOutflowTemplate, *http.Response, error) {
			request := api.DcimCoolingOutflowTemplatesList(ctx).Name([]string{data.Name.ValueString()})
			if utils.IsSet(data.DeviceTypeID) {
				request = request.DeviceTypeId([]*int64{data.DeviceTypeID.ValueInt64Pointer()})
			}
			if utils.IsSet(data.ModuleTypeID) {
				request = request.ModuleTypeId([]*int64{data.ModuleTypeID.ValueInt64Pointer()})
			}
			list, httpResp, err := request.Execute()
			return list.GetResults(), httpResp, err
		},
	})
}

func mapCoolingOutflowTemplateToState(_ context.Context, object *netbox.CoolingOutflowTemplate, data *CoolingOutflowTemplateDataSourceModel, _ *diag.Diagnostics) {
	data.ID = types.StringValue(fmt.Sprintf("%d", object.GetId()))
	data.Name = types.StringValue(object.GetName())
	data.DisplayName = types.StringValue(object.GetDisplay())
	data.DeviceTypeID, data.DeviceType = coolingRelated(object.DeviceType.Get(), (*netbox.BriefDeviceType).GetModel)
	data.ModuleTypeID, data.ModuleType = coolingRelated(object.ModuleType.Get(), (*netbox.BriefModuleType).GetModel)
	data.CoolingIntakeID, data.CoolingIntake = coolingRelated(object.CoolingIntake.Get(), (*netbox.BriefCoolingIntakeTemplate).GetName)
	data.Label = utils.StringFromAPI(object.HasLabel(), object.GetLabel, data.Label)
	data.Type = coolingChoiceFromAPI(object.Type.Get().GetValue())
	data.Diameter = types.Float64PointerValue(object.Diameter.Get())
	data.DiameterUnit = coolingChoiceFromAPI(object.DiameterUnit.Get().GetValue())
	data.Description = utils.StringFromAPI(object.HasDescription(), object.GetDescription, data.Description)
}
