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

// CoolingOutflowTemplateResourceModel describes the resource data model.
type CoolingOutflowTemplateResourceModel struct {
	ID            types.String  `tfsdk:"id"`
	DeviceType    types.String  `tfsdk:"device_type"`
	ModuleType    types.String  `tfsdk:"module_type"`
	Name          types.String  `tfsdk:"name"`
	Label         types.String  `tfsdk:"label"`
	Type          types.String  `tfsdk:"type"`
	Diameter      types.Float64 `tfsdk:"diameter"`
	DiameterUnit  types.String  `tfsdk:"diameter_unit"`
	CoolingIntake types.Int64   `tfsdk:"cooling_intake"`
	Description   types.String  `tfsdk:"description"`
}

// NewCoolingOutflowTemplateResource returns a new cooling outflow template resource.
func NewCoolingOutflowTemplateResource() resource.Resource {
	attributes := coolingTemplateAttributes("cooling outflow template", map[string]schema.Attribute{
		"cooling_intake": schema.Int64Attribute{
			MarkdownDescription: "The ID of the cooling intake template that supplies this outflow. It must belong to the same device type or module type.",
			Optional:            true,
		},
	})
	return newCoolingResource(coolingObject[CoolingOutflowTemplateResourceModel, netbox.WritableCoolingOutflowTemplateRequest, netbox.CoolingOutflowTemplate]{
		typeName:     "cooling_outflow_template",
		name:         "cooling outflow template",
		description:  "Manages a cooling outflow template in NetBox. Cooling outflow templates define the default cooling outflows that will be created on new devices of a specific device type or modules of a module type. NetBox copies the template only when it creates a device or module, so a `netbox_device` or `netbox_module` in the same configuration needs `depends_on` to wait for it.",
		attributes:   attributes,
		parents:      []templateParent{templateDeviceType, templateModuleType},
		id:           func(data *CoolingOutflowTemplateResourceModel) *types.String { return &data.ID },
		buildRequest: buildCoolingOutflowTemplateRequest,
		mapToState:   mapCoolingOutflowTemplateToState,
		create: func(ctx context.Context, api netbox.DcimAPI, request netbox.WritableCoolingOutflowTemplateRequest) (*netbox.CoolingOutflowTemplate, *http.Response, error) {
			return api.DcimCoolingOutflowTemplatesCreate(ctx).WritableCoolingOutflowTemplateRequest(request).Execute()
		},
		retrieve: func(ctx context.Context, api netbox.DcimAPI, id int64) (*netbox.CoolingOutflowTemplate, *http.Response, error) {
			return api.DcimCoolingOutflowTemplatesRetrieve(ctx, id).Execute()
		},
		update: func(ctx context.Context, api netbox.DcimAPI, id int64, request netbox.WritableCoolingOutflowTemplateRequest) (*netbox.CoolingOutflowTemplate, *http.Response, error) {
			return api.DcimCoolingOutflowTemplatesUpdate(ctx, id).WritableCoolingOutflowTemplateRequest(request).Execute()
		},
		destroy: func(ctx context.Context, api netbox.DcimAPI, id int64) (*http.Response, error) {
			return api.DcimCoolingOutflowTemplatesDestroy(ctx, id).Execute()
		},
	})
}

func buildCoolingOutflowTemplateRequest(ctx context.Context, client *netbox.APIClient, plan, _ *CoolingOutflowTemplateResourceModel, diags *diag.Diagnostics) *netbox.WritableCoolingOutflowTemplateRequest {
	request := netbox.NewWritableCoolingOutflowTemplateRequest(plan.Name.ValueString())
	request.DeviceType = coolingReference(ctx, client, plan.DeviceType, netboxlookup.LookupDeviceType, diags)
	request.ModuleType = coolingReference(ctx, client, plan.ModuleType, netboxlookup.LookupModuleType, diags)
	utils.ApplyLabel(request, plan.Label)
	request.Type = *netbox.NewNullableCoolingOutflowTemplateTypeValue(coolingChoice[netbox.CoolingOutflowTemplateTypeValue](plan.Type))
	request.Diameter = *netbox.NewNullableFloat64(plan.Diameter.ValueFloat64Pointer())
	request.DiameterUnit = *netbox.NewNullableCoolingOutflowTemplateDiameterUnitValue(coolingChoice[netbox.CoolingOutflowTemplateDiameterUnitValue](plan.DiameterUnit))
	request.CoolingIntake = *netbox.NewNullableInt64(plan.CoolingIntake.ValueInt64Pointer())
	utils.ApplyDescription(request, plan.Description)
	return request
}

func mapCoolingOutflowTemplateToState(_ context.Context, object *netbox.CoolingOutflowTemplate, data *CoolingOutflowTemplateResourceModel, _ *diag.Diagnostics) {
	data.ID = types.StringValue(fmt.Sprintf("%d", object.GetId()))
	if deviceType := object.DeviceType.Get(); deviceType != nil {
		data.DeviceType = utils.UpdateReferenceAttribute(data.DeviceType, deviceType.GetModel(), deviceType.GetSlug(), deviceType.GetId())
	} else {
		data.DeviceType = types.StringNull()
	}
	if moduleType := object.ModuleType.Get(); moduleType != nil {
		data.ModuleType = utils.UpdateReferenceAttribute(data.ModuleType, moduleType.GetModel(), "", moduleType.GetId())
	} else {
		data.ModuleType = types.StringNull()
	}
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
}
