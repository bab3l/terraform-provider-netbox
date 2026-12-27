// Package resources provides Terraform resource implementations for NetBox objects.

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
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// Ensure provider defined types fully satisfy framework interfaces.
var (
	_ resource.Resource                = &InterfaceTemplateResource{}
	_ resource.ResourceWithImportState = &InterfaceTemplateResource{}
)

// NewInterfaceTemplateResource returns a new resource implementing the interface template resource.
func NewInterfaceTemplateResource() resource.Resource {
	return &InterfaceTemplateResource{}
}

// InterfaceTemplateResource defines the resource implementation.
type InterfaceTemplateResource struct {
	client *netbox.APIClient
}

// InterfaceTemplateResourceModel describes the resource data model.
type InterfaceTemplateResourceModel struct {
	ID          types.Int64  `tfsdk:"id"`
	DeviceType  types.String `tfsdk:"device_type"`
	ModuleType  types.String `tfsdk:"module_type"`
	Name        types.String `tfsdk:"name"`
	Label       types.String `tfsdk:"label"`
	Type        types.String `tfsdk:"type"`
	Enabled     types.Bool   `tfsdk:"enabled"`
	MgmtOnly    types.Bool   `tfsdk:"mgmt_only"`
	Description types.String `tfsdk:"description"`
	Bridge      types.Int64  `tfsdk:"bridge"`
	PoeMode     types.String `tfsdk:"poe_mode"`
	PoeType     types.String `tfsdk:"poe_type"`
	RfRole      types.String `tfsdk:"rf_role"`
}

// Metadata returns the resource type name.
func (r *InterfaceTemplateResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_interface_template"
}

// Schema defines the schema for the resource.
func (r *InterfaceTemplateResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages an interface template in NetBox. Interface templates define the default interfaces that will be created on new devices of a specific device type or modules of a module type. NetBox copies the template only when it creates a device or module, so a `netbox_device` or `netbox_module` in the same configuration needs `depends_on` to wait for it.",
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				MarkdownDescription: "The unique numeric ID of the interface template.",
				Computed:            true,
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.UseStateForUnknown(),
				},
			},
			"device_type": nbschema.ReferenceAttributeWithDiffSuppress(
				"device_type",
				"The device type ID or slug. Either device_type or module_type must be specified. Changing it to another object replaces the template.",
			),
			"module_type": nbschema.ReferenceAttributeWithDiffSuppress(
				"module_type",
				"The module type ID or model name. Either device_type or module_type must be specified. Changing it to another object replaces the template.",
			),
			"name": schema.StringAttribute{
				MarkdownDescription: "The name of the interface template. Use {module} as a substitution for the module bay position when attached to a module type.",
				Required:            true,
			},
			"label": schema.StringAttribute{
				MarkdownDescription: "Physical label of the interface template.",
				Optional:            true,
			},
			"type": schema.StringAttribute{
				MarkdownDescription: "The type of interface (e.g., 1000base-t, 10gbase-x-sfpp, 25gbase-x-sfp28, 40gbase-x-qsfpp, 100gbase-x-qsfp28, virtual, lag, etc.).",
				Required:            true,
			},
			"enabled": schema.BoolAttribute{
				MarkdownDescription: "Whether the interface is enabled by default.",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
			},
			"mgmt_only": schema.BoolAttribute{
				MarkdownDescription: "Whether the interface is for management only.",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
			},
			"bridge": schema.Int64Attribute{
				MarkdownDescription: "The ID of the bridge interface template this interface belongs to.",
				Optional:            true,
			},
			"poe_mode": schema.StringAttribute{
				MarkdownDescription: "PoE mode (" + choices.List(netbox.AllowedInterfaceTemplatePoeModeValueEnumValues) + ").",
				Optional:            true,
			},
			"poe_type": schema.StringAttribute{
				MarkdownDescription: "PoE type (" + choices.List(netbox.AllowedInterfaceTemplatePoeTypeValueEnumValues) + ").",
				Optional:            true,
			},
			"rf_role": schema.StringAttribute{
				MarkdownDescription: "Wireless role (" + choices.List(netbox.AllowedInterfaceTemplateRfRoleValueEnumValues) + ").",
				Optional:            true,
			},
		},
	}

	// Add description attribute
	maps.Copy(resp.Schema.Attributes, nbschema.DescriptionOnlyAttributes("interface template"))
}

// Configure adds the provider configured client to the resource.
func (r *InterfaceTemplateResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	client, ok := req.ProviderData.(*netbox.APIClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Resource Configure Type",
			fmt.Sprintf("Expected *netbox.APIClient, got: %T. Please report this issue to the provider developers.", req.ProviderData),
		)
		return
	}
	r.client = client
}

// Create creates the resource and sets the initial Terraform state.
func (r *InterfaceTemplateResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data InterfaceTemplateResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Build the API request
	apiReq := netbox.NewWritableInterfaceTemplateRequest(
		data.Name.ValueString(),
		netbox.InterfaceTemplateTypeValue(data.Type.ValueString()),
	)

	// Set device type or module type
	if !data.DeviceType.IsNull() && !data.DeviceType.IsUnknown() {
		deviceType, diags := netboxlookup.LookupDeviceType(ctx, r.client, data.DeviceType.ValueString())
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		apiReq.SetDeviceType(*deviceType)
	}

	if !data.ModuleType.IsNull() && !data.ModuleType.IsUnknown() {
		moduleType, diags := netboxlookup.LookupModuleType(ctx, r.client, data.ModuleType.ValueString())
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		apiReq.SetModuleType(*moduleType)
	}

	// Set optional fields
	if !data.Label.IsNull() && !data.Label.IsUnknown() {
		apiReq.SetLabel(data.Label.ValueString())
	} else {
		// Clear field when removed from config
		apiReq.SetLabel("")
	}

	if !data.Enabled.IsNull() && !data.Enabled.IsUnknown() {
		apiReq.SetEnabled(data.Enabled.ValueBool())
	}

	if !data.MgmtOnly.IsNull() && !data.MgmtOnly.IsUnknown() {
		apiReq.SetMgmtOnly(data.MgmtOnly.ValueBool())
	}

	// Apply description
	utils.ApplyDescription(apiReq, data.Description)

	if !data.Bridge.IsNull() && !data.Bridge.IsUnknown() {
		apiReq.SetBridge(data.Bridge.ValueInt64())
	}

	if !data.PoeMode.IsNull() && !data.PoeMode.IsUnknown() {
		apiReq.SetPoeMode(netbox.InterfaceTemplatePoeModeValue(data.PoeMode.ValueString()))
	}

	if !data.PoeType.IsNull() && !data.PoeType.IsUnknown() {
		apiReq.SetPoeType(netbox.InterfaceTemplatePoeTypeValue(data.PoeType.ValueString()))
	}

	if !data.RfRole.IsNull() && !data.RfRole.IsUnknown() {
		apiReq.SetRfRole(netbox.InterfaceTemplateRfRoleValue(data.RfRole.ValueString()))
	}

	tflog.Debug(ctx, "Creating interface template", map[string]interface{}{
		"name": data.Name.ValueString(),
	})
	response, httpResp, err := r.client.DcimAPI.DcimInterfaceTemplatesCreate(ctx).WritableInterfaceTemplateRequest(*apiReq).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating interface template",
			utils.FormatAPIError("create interface template", err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "create interface template", httpResp, http.StatusCreated) {
		return
	}

	// Map response to model
	r.mapResponseToModel(response, &data)
	tflog.Trace(ctx, "Created interface template", map[string]interface{}{
		"id": data.ID.ValueInt64(),
	})
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Read refreshes the Terraform state with the latest data.
func (r *InterfaceTemplateResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data InterfaceTemplateResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	templateID := data.ID.ValueInt64()
	tflog.Debug(ctx, "Reading interface template", map[string]interface{}{
		"id": templateID,
	})
	response, httpResp, err := r.client.DcimAPI.DcimInterfaceTemplatesRetrieve(ctx, templateID).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, func() {
			tflog.Debug(ctx, "Interface template not found, removing from state", map[string]interface{}{
				"id": templateID,
			})
			resp.State.RemoveResource(ctx)
		}) {
			return
		}
		resp.Diagnostics.AddError(
			"Error reading interface template",
			utils.FormatAPIError(fmt.Sprintf("read interface template ID %d", templateID), err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "read interface template", httpResp, http.StatusOK) {
		return
	}

	// Map response to model
	r.mapResponseToModel(response, &data)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update updates the resource and sets the updated Terraform state on success.
func (r *InterfaceTemplateResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data InterfaceTemplateResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	templateID := data.ID.ValueInt64()

	// Build the API request
	apiReq := netbox.NewWritableInterfaceTemplateRequest(
		data.Name.ValueString(),
		netbox.InterfaceTemplateTypeValue(data.Type.ValueString()),
	)

	// Set device type or module type
	if !data.DeviceType.IsNull() && !data.DeviceType.IsUnknown() {
		deviceType, diags := netboxlookup.LookupDeviceType(ctx, r.client, data.DeviceType.ValueString())
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		apiReq.SetDeviceType(*deviceType)
	} else if data.DeviceType.IsNull() {
		apiReq.SetDeviceTypeNil()
	}

	if !data.ModuleType.IsNull() && !data.ModuleType.IsUnknown() {
		moduleType, diags := netboxlookup.LookupModuleType(ctx, r.client, data.ModuleType.ValueString())
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		apiReq.SetModuleType(*moduleType)
	} else if data.ModuleType.IsNull() {
		apiReq.SetModuleTypeNil()
	}

	// Set optional fields
	if !data.Label.IsNull() && !data.Label.IsUnknown() {
		apiReq.SetLabel(data.Label.ValueString())
	} else {
		// Clear field when removed from config
		apiReq.SetLabel("")
	}

	if !data.Enabled.IsNull() && !data.Enabled.IsUnknown() {
		apiReq.SetEnabled(data.Enabled.ValueBool())
	}

	if !data.MgmtOnly.IsNull() && !data.MgmtOnly.IsUnknown() {
		apiReq.SetMgmtOnly(data.MgmtOnly.ValueBool())
	}

	// Apply description
	utils.ApplyDescription(apiReq, data.Description)

	if !data.Bridge.IsNull() && !data.Bridge.IsUnknown() {
		apiReq.SetBridge(data.Bridge.ValueInt64())
	} else if data.Bridge.IsNull() {
		apiReq.SetBridgeNil()
	}

	if !data.PoeMode.IsNull() && !data.PoeMode.IsUnknown() {
		apiReq.SetPoeMode(netbox.InterfaceTemplatePoeModeValue(data.PoeMode.ValueString()))
	} else if data.PoeMode.IsNull() {
		apiReq.PoeMode = *netbox.NewNullableInterfaceTemplatePoeModeValue(netbox.INTERFACETEMPLATEPOEMODEVALUE_EMPTY.Ptr())
	}
	// Note: poe_mode has a NOT NULL constraint in Netbox DB and cannot be explicitly cleared

	if !data.PoeType.IsNull() && !data.PoeType.IsUnknown() {
		apiReq.SetPoeType(netbox.InterfaceTemplatePoeTypeValue(data.PoeType.ValueString()))
	} else if data.PoeType.IsNull() {
		apiReq.PoeType = *netbox.NewNullableInterfaceTemplatePoeTypeValue(netbox.INTERFACETEMPLATEPOETYPEVALUE_EMPTY.Ptr())
	}
	// Note: poe_type has a NOT NULL constraint in Netbox DB and cannot be explicitly cleared

	if !data.RfRole.IsNull() && !data.RfRole.IsUnknown() {
		apiReq.SetRfRole(netbox.InterfaceTemplateRfRoleValue(data.RfRole.ValueString()))
	} else if data.RfRole.IsNull() {
		apiReq.RfRole = *netbox.NewNullableInterfaceTemplateRfRoleValue(netbox.INTERFACETEMPLATERFROLEVALUE_EMPTY.Ptr())
	}
	// Note: rf_role has a NOT NULL constraint in Netbox DB and cannot be explicitly cleared

	tflog.Debug(ctx, "Updating interface template", map[string]interface{}{
		"id": templateID,
	})

	response, httpResp, err := r.client.DcimAPI.DcimInterfaceTemplatesUpdate(ctx, templateID).WritableInterfaceTemplateRequest(*apiReq).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating interface template",
			utils.FormatAPIError(fmt.Sprintf("update interface template ID %d", templateID), err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "update interface template", httpResp, http.StatusOK) {
		return
	}

	// Map response to model
	r.mapResponseToModel(response, &data)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Delete deletes the resource and removes the Terraform state on success.
func (r *InterfaceTemplateResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data InterfaceTemplateResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	templateID := data.ID.ValueInt64()
	tflog.Debug(ctx, "Deleting interface template", map[string]interface{}{
		"id": templateID,
	})
	httpResp, err := r.client.DcimAPI.DcimInterfaceTemplatesDestroy(ctx, templateID).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, nil) {
			// Resource already deleted
			return
		}
		resp.Diagnostics.AddError(
			"Error deleting interface template",
			utils.FormatAPIError(fmt.Sprintf("delete interface template ID %d", templateID), err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "delete interface template", httpResp, http.StatusNoContent) {
		return
	}
}

// ImportState imports the resource state from Terraform.
func (r *InterfaceTemplateResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	// Parse the import ID as an integer
	id, err := utils.ParseID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError(
			"Invalid Import ID",
			fmt.Sprintf("Could not parse import ID %q as integer: %s", req.ID, err),
		)
		return
	}

	// Set the ID in state
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}

// mapResponseToModel maps the API response to the Terraform model.
func (r *InterfaceTemplateResource) mapResponseToModel(template *netbox.InterfaceTemplate, data *InterfaceTemplateResourceModel) {
	data.ID = types.Int64Value(template.GetId())
	data.Name = types.StringValue(template.GetName())
	data.Type = types.StringValue(string(template.Type.GetValue()))

	// Map device type - preserve user's input format
	if template.DeviceType.IsSet() && template.DeviceType.Get() != nil {
		dt := template.DeviceType.Get()
		data.DeviceType = utils.UpdateReferenceAttribute(data.DeviceType, dt.GetModel(), dt.GetSlug(), dt.Id)
	} else {
		data.DeviceType = types.StringNull()
	}

	// Map module type - preserve user's input format
	if template.ModuleType.IsSet() && template.ModuleType.Get() != nil {
		mt := template.ModuleType.Get()
		data.ModuleType = utils.UpdateReferenceAttribute(data.ModuleType, mt.GetModel(), "", mt.Id)
	} else {
		data.ModuleType = types.StringNull()
	}

	// Map label
	if label, ok := template.GetLabelOk(); ok && label != nil && *label != "" {
		data.Label = types.StringValue(*label)
	} else {
		data.Label = types.StringNull()
	}

	// Map enabled
	if enabled, ok := template.GetEnabledOk(); ok && enabled != nil {
		// Only set enabled if it was already present in state (user specified or import)
		if !data.Enabled.IsNull() {
			data.Enabled = types.BoolValue(*enabled)
		}
	} else {
		// Only set default if it was already present in state
		if !data.Enabled.IsNull() {
			data.Enabled = types.BoolValue(true)
		}
	}

	// Map mgmt_only
	if mgmtOnly, ok := template.GetMgmtOnlyOk(); ok && mgmtOnly != nil {
		data.MgmtOnly = types.BoolValue(*mgmtOnly)
	} else {
		data.MgmtOnly = types.BoolValue(false)
	}

	// Map description
	data.Description = utils.StringFromAPI(template.HasDescription(), template.GetDescription, data.Description)

	// Map bridge
	if template.Bridge.IsSet() && template.Bridge.Get() != nil {
		data.Bridge = types.Int64Value(template.Bridge.Get().Id)
	} else {
		data.Bridge = types.Int64Null()
	}

	// Map poe_mode
	if poeMode, ok := template.GetPoeModeOk(); ok && poeMode != nil && poeMode.Value != nil {
		data.PoeMode = types.StringValue(string(*poeMode.Value))
	} else {
		data.PoeMode = types.StringNull()
	}

	// Map poe_type
	if poeType, ok := template.GetPoeTypeOk(); ok && poeType != nil && poeType.Value != nil {
		data.PoeType = types.StringValue(string(*poeType.Value))
	} else {
		data.PoeType = types.StringNull()
	}

	// Map rf_role
	if rfRole, ok := template.GetRfRoleOk(); ok && rfRole != nil && rfRole.Value != nil {
		data.RfRole = types.StringValue(string(*rfRole.Value))
	} else {
		data.RfRole = types.StringNull()
	}
}
