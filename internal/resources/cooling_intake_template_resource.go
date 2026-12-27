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
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// CoolingIntakeTemplateResourceModel describes the resource data model.
type CoolingIntakeTemplateResourceModel struct {
	ID           types.String  `tfsdk:"id"`
	DeviceType   types.String  `tfsdk:"device_type"`
	ModuleType   types.String  `tfsdk:"module_type"`
	Name         types.String  `tfsdk:"name"`
	Label        types.String  `tfsdk:"label"`
	Type         types.String  `tfsdk:"type"`
	Diameter     types.Float64 `tfsdk:"diameter"`
	DiameterUnit types.String  `tfsdk:"diameter_unit"`
	MaxFlow      types.Float64 `tfsdk:"max_flow"`
	MaxFlowUnit  types.String  `tfsdk:"max_flow_unit"`
	Description  types.String  `tfsdk:"description"`
}

// NewCoolingIntakeTemplateResource returns a new cooling intake template resource.
func NewCoolingIntakeTemplateResource() resource.Resource {
	attributes := coolingTemplateAttributes("cooling intake template", coolingFlowAttributes("Maximum flow of coolant that the intake supports"))
	return newCoolingResource(coolingObject[CoolingIntakeTemplateResourceModel, netbox.WritableCoolingIntakeTemplateRequest, netbox.CoolingIntakeTemplate]{
		typeName:     "cooling_intake_template",
		name:         "cooling intake template",
		description:  "Manages a cooling intake template in NetBox. Cooling intake templates define the default cooling intakes that will be created on new devices of a specific device type or modules of a module type. NetBox copies the template only when it creates a device or module, so a `netbox_device` or `netbox_module` in the same configuration needs `depends_on` to wait for it.",
		attributes:   attributes,
		parents:      []templateParent{templateDeviceType, templateModuleType},
		id:           func(data *CoolingIntakeTemplateResourceModel) *types.String { return &data.ID },
		buildRequest: buildCoolingIntakeTemplateRequest,
		mapToState:   mapCoolingIntakeTemplateToState,
		create: func(ctx context.Context, api netbox.DcimAPI, request netbox.WritableCoolingIntakeTemplateRequest) (*netbox.CoolingIntakeTemplate, *http.Response, error) {
			return api.DcimCoolingIntakeTemplatesCreate(ctx).WritableCoolingIntakeTemplateRequest(request).Execute()
		},
		retrieve: func(ctx context.Context, api netbox.DcimAPI, id int64) (*netbox.CoolingIntakeTemplate, *http.Response, error) {
			return api.DcimCoolingIntakeTemplatesRetrieve(ctx, id).Execute()
		},
		update: func(ctx context.Context, api netbox.DcimAPI, id int64, request netbox.WritableCoolingIntakeTemplateRequest) (*netbox.CoolingIntakeTemplate, *http.Response, error) {
			return api.DcimCoolingIntakeTemplatesUpdate(ctx, id).WritableCoolingIntakeTemplateRequest(request).Execute()
		},
		destroy: func(ctx context.Context, api netbox.DcimAPI, id int64) (*http.Response, error) {
			return api.DcimCoolingIntakeTemplatesDestroy(ctx, id).Execute()
		},
	})
}

func buildCoolingIntakeTemplateRequest(ctx context.Context, client *netbox.APIClient, plan, _ *CoolingIntakeTemplateResourceModel, diags *diag.Diagnostics) *netbox.WritableCoolingIntakeTemplateRequest {
	request := netbox.NewWritableCoolingIntakeTemplateRequest(plan.Name.ValueString())
	request.DeviceType = coolingReference(ctx, client, plan.DeviceType, netboxlookup.LookupDeviceType, diags)
	request.ModuleType = coolingReference(ctx, client, plan.ModuleType, netboxlookup.LookupModuleType, diags)
	utils.ApplyLabel(request, plan.Label)
	request.Type = *netbox.NewNullableCoolingIntakeTemplateTypeValue(coolingChoice[netbox.CoolingIntakeTemplateTypeValue](plan.Type))
	request.Diameter = *netbox.NewNullableFloat64(plan.Diameter.ValueFloat64Pointer())
	request.DiameterUnit = *netbox.NewNullableCoolingIntakeTemplateDiameterUnitValue(coolingChoice[netbox.CoolingIntakeTemplateDiameterUnitValue](plan.DiameterUnit))
	request.MaxFlow = *netbox.NewNullableFloat64(plan.MaxFlow.ValueFloat64Pointer())
	request.MaxFlowUnit = *netbox.NewNullableCoolingIntakeTemplateMaxFlowUnitValue(coolingChoice[netbox.CoolingIntakeTemplateMaxFlowUnitValue](plan.MaxFlowUnit))
	utils.ApplyDescription(request, plan.Description)
	return request
}

func mapCoolingIntakeTemplateToState(_ context.Context, object *netbox.CoolingIntakeTemplate, data *CoolingIntakeTemplateResourceModel, _ *diag.Diagnostics) {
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
	data.MaxFlow = types.Float64PointerValue(object.MaxFlow.Get())
	data.MaxFlowUnit = coolingChoiceFromAPI(object.MaxFlowUnit.Get().GetValue())
	data.Description = utils.StringFromAPI(object.HasDescription(), object.GetDescription, data.Description)
}
