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

// CoolingIntakeTemplateDataSourceModel describes the data source data model.
type CoolingIntakeTemplateDataSourceModel struct {
	ID           types.String  `tfsdk:"id"`
	Name         types.String  `tfsdk:"name"`
	DisplayName  types.String  `tfsdk:"display_name"`
	DeviceTypeID types.Int64   `tfsdk:"device_type_id"`
	DeviceType   types.String  `tfsdk:"device_type"`
	ModuleTypeID types.Int64   `tfsdk:"module_type_id"`
	ModuleType   types.String  `tfsdk:"module_type"`
	Label        types.String  `tfsdk:"label"`
	Type         types.String  `tfsdk:"type"`
	Diameter     types.Float64 `tfsdk:"diameter"`
	DiameterUnit types.String  `tfsdk:"diameter_unit"`
	MaxFlow      types.Float64 `tfsdk:"max_flow"`
	MaxFlowUnit  types.String  `tfsdk:"max_flow_unit"`
	Description  types.String  `tfsdk:"description"`
}

// NewCoolingIntakeTemplateDataSource returns a new cooling intake template data source.
func NewCoolingIntakeTemplateDataSource() datasource.DataSource {
	return newCoolingDataSource(coolingObject[CoolingIntakeTemplateDataSourceModel, netbox.CoolingIntakeTemplate]{
		typeName: "cooling_intake_template",
		name:     "cooling intake template",
		parents:  []string{"device_type_id", "module_type_id"},
		attributes: map[string]schema.Attribute{
			"device_type":   nbschema.DSComputedStringAttribute("Model of the device type of the cooling intake template."),
			"module_type":   nbschema.DSComputedStringAttribute("Model of the module type of the cooling intake template."),
			"label":         nbschema.DSComputedStringAttribute("Physical label of the cooling intake template."),
			"type":          nbschema.DSComputedStringAttribute("Type of connector."),
			"diameter":      nbschema.DSComputedFloat64Attribute("Inner diameter of the connection."),
			"diameter_unit": nbschema.DSComputedStringAttribute("Unit of `diameter`."),
			"max_flow":      nbschema.DSComputedFloat64Attribute("Maximum flow of coolant that the intake supports."),
			"max_flow_unit": nbschema.DSComputedStringAttribute("Unit of `max_flow`."),
		},
		key:        func(data *CoolingIntakeTemplateDataSourceModel) (id, name types.String) { return data.ID, data.Name },
		mapToState: mapCoolingIntakeTemplateToState,
		retrieve: func(ctx context.Context, api netbox.DcimAPI, id int64) (*netbox.CoolingIntakeTemplate, *http.Response, error) {
			return api.DcimCoolingIntakeTemplatesRetrieve(ctx, id).Execute()
		},
		list: func(ctx context.Context, api netbox.DcimAPI, data *CoolingIntakeTemplateDataSourceModel) ([]netbox.CoolingIntakeTemplate, *http.Response, error) {
			request := api.DcimCoolingIntakeTemplatesList(ctx).Name([]string{data.Name.ValueString()})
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

func mapCoolingIntakeTemplateToState(_ context.Context, object *netbox.CoolingIntakeTemplate, data *CoolingIntakeTemplateDataSourceModel, _ *diag.Diagnostics) {
	data.ID = types.StringValue(fmt.Sprintf("%d", object.GetId()))
	data.Name = types.StringValue(object.GetName())
	data.DisplayName = types.StringValue(object.GetDisplay())
	data.DeviceTypeID, data.DeviceType = coolingRelated(object.DeviceType.Get(), (*netbox.BriefDeviceType).GetModel)
	data.ModuleTypeID, data.ModuleType = coolingRelated(object.ModuleType.Get(), (*netbox.BriefModuleType).GetModel)
	data.Label = utils.StringFromAPI(object.HasLabel(), object.GetLabel, data.Label)
	data.Type = coolingChoiceFromAPI(object.Type.Get().GetValue())
	data.Diameter = types.Float64PointerValue(object.Diameter.Get())
	data.DiameterUnit = coolingChoiceFromAPI(object.DiameterUnit.Get().GetValue())
	data.MaxFlow = types.Float64PointerValue(object.MaxFlow.Get())
	data.MaxFlowUnit = coolingChoiceFromAPI(object.MaxFlowUnit.Get().GetValue())
	data.Description = utils.StringFromAPI(object.HasDescription(), object.GetDescription, data.Description)
}
