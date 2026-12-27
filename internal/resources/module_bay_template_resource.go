// Package resources provides Terraform resource implementations for NetBox objects.

package resources

import (
	"context"
	"fmt"
	"maps"
	"net/http"

	"github.com/bab3l/go-netbox"
	lookup "github.com/bab3l/terraform-provider-netbox/internal/netboxlookup"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	nbschema "github.com/bab3l/terraform-provider-netbox/internal/schema"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// Ensure provider defined types fully satisfy framework interfaces.
var (
	_ resource.Resource                = &ModuleBayTemplateResource{}
	_ resource.ResourceWithConfigure   = &ModuleBayTemplateResource{}
	_ resource.ResourceWithImportState = &ModuleBayTemplateResource{}
)

var moduleBayTemplateTypes = newLaterAttribute("module_bay_types", netboxversion.ModuleBayTypes)

// NewModuleBayTemplateResource returns a new resource implementing the module bay template resource.
func NewModuleBayTemplateResource() resource.Resource {
	return &ModuleBayTemplateResource{}
}

// ModuleBayTemplateResource defines the resource implementation.
type ModuleBayTemplateResource struct {
	client *netbox.APIClient
}

// ModuleBayTemplateResourceModel describes the resource data model.
type ModuleBayTemplateResourceModel struct {
	ID             types.String `tfsdk:"id"`
	DeviceType     types.String `tfsdk:"device_type"`
	ModuleType     types.String `tfsdk:"module_type"`
	Name           types.String `tfsdk:"name"`
	Label          types.String `tfsdk:"label"`
	Position       types.String `tfsdk:"position"`
	ModuleBayTypes types.Set    `tfsdk:"module_bay_types"`
	Description    types.String `tfsdk:"description"`
}

// Metadata returns the resource type name.
func (r *ModuleBayTemplateResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_module_bay_template"
}

// Schema defines the schema for the resource.
func (r *ModuleBayTemplateResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a module bay template in NetBox. Module bay templates define module bay configurations for device types or module types. NetBox copies the template only when it creates a device or module, so a `netbox_device` or `netbox_module` in the same configuration needs `depends_on` to wait for it.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The unique numeric ID of the module bay template.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"device_type": nbschema.ReferenceAttributeWithDiffSuppress(
				"device_type",
				"The device type this module bay template belongs to (ID or model name). Either device_type or module_type is required. Changing it to another object replaces the template.",
			),
			"module_type": nbschema.ReferenceAttributeWithDiffSuppress(
				"module_type",
				"The module type this module bay template belongs to (ID or model name). Either device_type or module_type is required. Changing it to another object replaces the template.",
			),
			"name": schema.StringAttribute{
				MarkdownDescription: "The name of the module bay template. {module} is accepted as a substitution for the module bay position when attached to a module type.",
				Required:            true,
			},
			"label": schema.StringAttribute{
				MarkdownDescription: "Physical label of the module bay template.",
				Optional:            true,
			},
			"module_bay_types": moduleBayTemplateTypes.idSet("IDs of the module bay types (`netbox_module_bay_type`) of the module bays created from this template."),
			"position": schema.StringAttribute{
				MarkdownDescription: "Identifier to reference when renaming installed components.",
				Optional:            true,
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "A description of the module bay template.",
				Optional:            true,
			},
		},
	}

	// Add description attribute
	maps.Copy(resp.Schema.Attributes, nbschema.DescriptionOnlyAttributes("module bay template"))

	// This resource does not support tags or custom fields.
}

// Configure adds the provider configured client to the resource.
func (r *ModuleBayTemplateResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// Create creates the resource.
func (r *ModuleBayTemplateResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data ModuleBayTemplateResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Validate that at least one of device_type or module_type is set
	if data.DeviceType.IsNull() && data.ModuleType.IsNull() {
		resp.Diagnostics.AddError(
			"Missing Required Attribute",
			"Either device_type or module_type must be specified.",
		)
		return
	}

	// Build request
	apiReq := netbox.NewModuleBayTemplateRequest(data.Name.ValueString())

	// Set device type or module type
	if !data.DeviceType.IsNull() && !data.DeviceType.IsUnknown() {
		deviceType, diags := lookup.LookupDeviceType(ctx, r.client, data.DeviceType.ValueString())
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		apiReq.SetDeviceType(*deviceType)
	}
	if !data.ModuleType.IsNull() && !data.ModuleType.IsUnknown() {
		moduleType, diags := lookup.LookupModuleType(ctx, r.client, data.ModuleType.ValueString())
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		apiReq.SetModuleType(*moduleType)
	}

	// Set optional fields
	utils.ApplyLabel(apiReq, data.Label)
	if !data.Position.IsNull() && !data.Position.IsUnknown() {
		apiReq.SetPosition(data.Position.ValueString())
	}

	setIDs(ctx, &apiReq.ModuleBayTypes, data.ModuleBayTypes, types.SetNull(types.Int64Type), &resp.Diagnostics)

	// Apply description
	utils.ApplyDescription(apiReq, data.Description)
	tflog.Debug(ctx, "Creating module bay template", map[string]interface{}{
		"name":        data.Name.ValueString(),
		"device_type": data.DeviceType.ValueString(),
		"module_type": data.ModuleType.ValueString(),
	})

	// Create the resource
	result, httpResp, err := r.client.DcimAPI.DcimModuleBayTemplatesCreate(ctx).ModuleBayTemplateRequest(*apiReq).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating module bay template",
			utils.FormatAPIError("create module bay template", err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "create module bay template", httpResp, http.StatusCreated) {
		return
	}

	// Map response to state
	r.mapToState(result, &data)
	if resp.Diagnostics.HasError() {
		return
	}
	moduleBayTemplateTypes.recordApplied(ctx, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Read reads the resource.
func (r *ModuleBayTemplateResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data ModuleBayTemplateResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Parse ID
	id, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error parsing module bay template ID",
			fmt.Sprintf("Could not parse ID '%s': %s", data.ID.ValueString(), err.Error()),
		)
		return
	}

	// Read from API
	result, httpResp, err := r.client.DcimAPI.DcimModuleBayTemplatesRetrieve(ctx, id).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, func() { utils.RemoveMissingResource(ctx, req, resp) }) {
			return
		}
		resp.Diagnostics.AddError(
			"Error reading module bay template",
			utils.FormatAPIError(fmt.Sprintf("read module bay template ID %d", id), err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "read module bay template", httpResp, http.StatusOK) {
		return
	}

	// Map response to state
	prior := data.ModuleBayTypes
	r.mapToState(result, &data)
	moduleBayTemplateTypes.recordRead(ctx, prior, data.ModuleBayTypes, resp.Private, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update updates the resource.
func (r *ModuleBayTemplateResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var state, plan ModuleBayTemplateResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Parse ID
	id, err := utils.ParseID(plan.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error parsing module bay template ID",
			fmt.Sprintf("Could not parse ID '%s': %s", plan.ID.ValueString(), err.Error()),
		)
		return
	}

	// Validate that at least one of device_type or module_type is set
	if plan.DeviceType.IsNull() && plan.ModuleType.IsNull() {
		resp.Diagnostics.AddError(
			"Missing Required Attribute",
			"Either device_type or module_type must be specified.",
		)
		return
	}

	// Build request
	apiReq := netbox.NewModuleBayTemplateRequest(plan.Name.ValueString())

	// Set device type or module type
	if !plan.DeviceType.IsNull() && !plan.DeviceType.IsUnknown() {
		deviceType, diags := lookup.LookupDeviceType(ctx, r.client, plan.DeviceType.ValueString())
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		apiReq.SetDeviceType(*deviceType)
	} else if plan.DeviceType.IsNull() {
		apiReq.SetDeviceTypeNil()
	}

	if !plan.ModuleType.IsNull() && !plan.ModuleType.IsUnknown() {
		moduleType, diags := lookup.LookupModuleType(ctx, r.client, plan.ModuleType.ValueString())
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		apiReq.SetModuleType(*moduleType)
	} else if plan.ModuleType.IsNull() {
		apiReq.SetModuleTypeNil()
	}

	// Set optional fields
	utils.ApplyLabel(apiReq, plan.Label)
	switch {
	case plan.Position.IsUnknown():
		// Leave position unset when unknown to avoid sending an invalid value.
	case plan.Position.IsNull():
		// NetBox PATCH semantics: omitted fields are preserved, so explicitly clear.
		apiReq.SetPosition("")
	default:
		apiReq.SetPosition(plan.Position.ValueString())
	}

	setIDs(ctx, &apiReq.ModuleBayTypes, plan.ModuleBayTypes, state.ModuleBayTypes, &resp.Diagnostics)

	// Apply description
	utils.ApplyDescription(apiReq, plan.Description)

	tflog.Debug(ctx, "Updating module bay template", map[string]interface{}{
		"id":          id,
		"name":        plan.Name.ValueString(),
		"device_type": plan.DeviceType.ValueString(),
		"module_type": plan.ModuleType.ValueString(),
	})

	// Update the resource
	result, httpResp, err := r.client.DcimAPI.DcimModuleBayTemplatesUpdate(ctx, id).ModuleBayTemplateRequest(*apiReq).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating module bay template",
			utils.FormatAPIError(fmt.Sprintf("update module bay template ID %d", id), err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "update module bay template", httpResp, http.StatusOK) {
		return
	}

	// Map response to state
	r.mapToState(result, &plan)
	if resp.Diagnostics.HasError() {
		return
	}
	moduleBayTemplateTypes.recordApplied(ctx, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete deletes the resource.
func (r *ModuleBayTemplateResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data ModuleBayTemplateResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Parse ID
	id, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error parsing module bay template ID",
			fmt.Sprintf("Could not parse ID '%s': %s", data.ID.ValueString(), err.Error()),
		)
		return
	}
	tflog.Debug(ctx, "Deleting module bay template", map[string]interface{}{"id": id})

	// Delete the resource
	httpResp, err := r.client.DcimAPI.DcimModuleBayTemplatesDestroy(ctx, id).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, nil) {
			return
		}
		resp.Diagnostics.AddError(
			"Error deleting module bay template",
			utils.FormatAPIError(fmt.Sprintf("delete module bay template ID %d", id), err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "delete module bay template", httpResp, http.StatusNoContent) {
		return
	}
}

// ImportState imports the resource state.
func (r *ModuleBayTemplateResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	utils.ImportStatePassthroughIDWithValidation(ctx, req, resp, path.Root("id"), true)
}

// mapToState maps the API response to the Terraform state.
func (r *ModuleBayTemplateResource) mapToState(result *netbox.ModuleBayTemplate, data *ModuleBayTemplateResourceModel) {
	data.ID = types.StringValue(fmt.Sprintf("%d", result.GetId()))
	data.Name = types.StringValue(result.GetName())

	// Map device type - preserve user's input format
	if result.HasDeviceType() && result.GetDeviceType().Id != 0 {
		dt := result.GetDeviceType()
		data.DeviceType = utils.UpdateReferenceAttribute(data.DeviceType, dt.GetModel(), dt.GetSlug(), dt.GetId())
	} else {
		data.DeviceType = types.StringNull()
	}

	// Map module type - preserve user's input format
	if result.HasModuleType() && result.GetModuleType().Id != 0 {
		mt := result.GetModuleType()
		data.ModuleType = utils.UpdateReferenceAttribute(data.ModuleType, mt.GetModel(), "", mt.GetId())
	} else {
		data.ModuleType = types.StringNull()
	}

	// Map label
	if result.HasLabel() && result.GetLabel() != "" {
		data.Label = types.StringValue(result.GetLabel())
	} else {
		data.Label = types.StringNull()
	}

	// Map position
	if result.HasPosition() && result.GetPosition() != "" {
		data.Position = types.StringValue(result.GetPosition())
	} else {
		data.Position = types.StringNull()
	}

	data.ModuleBayTypes = idsFromAPI(result.GetModuleBayTypes(), data.ModuleBayTypes)

	// Map description
	if result.HasDescription() && result.GetDescription() != "" {
		data.Description = types.StringValue(result.GetDescription())
	} else {
		data.Description = types.StringNull()
	}
}
