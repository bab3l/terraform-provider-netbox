// Package resources provides Terraform resource implementations for NetBox objects.

package resources

import (
	"context"
	"fmt"
	"maps"
	"net/http"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxlookup"
	nbschema "github.com/bab3l/terraform-provider-netbox/internal/schema"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// Ensure provider defined types fully satisfy framework interfaces.
var (
	_ resource.Resource                = &ConsoleServerPortTemplateResource{}
	_ resource.ResourceWithImportState = &ConsoleServerPortTemplateResource{}
)

// NewConsoleServerPortTemplateResource returns a new resource implementing the console server port template resource.
func NewConsoleServerPortTemplateResource() resource.Resource {
	return &ConsoleServerPortTemplateResource{}
}

// ConsoleServerPortTemplateResource defines the resource implementation.
type ConsoleServerPortTemplateResource struct {
	client *netbox.APIClient
}

// ConsoleServerPortTemplateResourceModel describes the resource data model.
type ConsoleServerPortTemplateResourceModel struct {
	ID          types.Int64  `tfsdk:"id"`
	DeviceType  types.String `tfsdk:"device_type"`
	ModuleType  types.String `tfsdk:"module_type"`
	Name        types.String `tfsdk:"name"`
	Label       types.String `tfsdk:"label"`
	Type        types.String `tfsdk:"type"`
	Description types.String `tfsdk:"description"`
}

// Metadata returns the resource type name.
func (r *ConsoleServerPortTemplateResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_console_server_port_template"
}

// Schema defines the schema for the resource.
func (r *ConsoleServerPortTemplateResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a console server port template in NetBox. Console server port templates define the default console server ports that will be created on new devices of a specific device type or modules of a module type. NetBox copies the template only when it creates a device or module, so a `netbox_device` or `netbox_module` in the same configuration needs `depends_on` to wait for it.",
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				MarkdownDescription: "The unique numeric ID of the console server port template.",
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
				MarkdownDescription: "The name of the console server port template. Use {module} as a substitution for the module bay position when attached to a module type.",
				Required:            true,
			},
			"label": schema.StringAttribute{
				MarkdownDescription: "Physical label of the console server port template.",
				Optional:            true,
			},
			"type": schema.StringAttribute{
				MarkdownDescription: "The type of console server port (e.g., de-9, db-25, rj-45, usb-a, usb-b, usb-c, usb-mini-a, usb-mini-b, usb-micro-a, usb-micro-b, usb-micro-ab, other).",
				Optional:            true,
			},
		},
	}

	// Add description attribute
	maps.Copy(resp.Schema.Attributes, nbschema.DescriptionOnlyAttributes("console server port template"))
}

// Configure adds the provider configured client to the resource.
func (r *ConsoleServerPortTemplateResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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
func (r *ConsoleServerPortTemplateResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data ConsoleServerPortTemplateResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Build the API request
	apiReq := netbox.NewWritableConsoleServerPortTemplateRequest(data.Name.ValueString())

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
	utils.ApplyLabel(apiReq, data.Label)

	if utils.IsSet(data.Type) {
		apiReq.SetType(netbox.ConsoleServerPortTemplateTypeValue(data.Type.ValueString()))
	} else if data.Type.IsNull() {
		// NetBox expects an empty enum value to clear the field.
		apiReq.SetType(netbox.CONSOLESERVERPORTTEMPLATETYPEVALUE_EMPTY)
	}

	// Apply description
	utils.ApplyDescription(apiReq, data.Description)

	tflog.Debug(ctx, "Creating console server port template", map[string]interface{}{
		"name": data.Name.ValueString(),
	})
	response, httpResp, err := r.client.DcimAPI.DcimConsoleServerPortTemplatesCreate(ctx).WritableConsoleServerPortTemplateRequest(*apiReq).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating console server port template",
			utils.FormatAPIError("create console server port template", err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "create console server port template", httpResp, http.StatusCreated) {
		return
	}

	// Map response to model
	r.mapResponseToModel(response, &data)

	tflog.Trace(ctx, "Created console server port template", map[string]interface{}{
		"id": data.ID.ValueInt64(),
	})
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Read refreshes the Terraform state with the latest data.
func (r *ConsoleServerPortTemplateResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data ConsoleServerPortTemplateResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	templateID := data.ID.ValueInt64()
	tflog.Debug(ctx, "Reading console server port template", map[string]interface{}{
		"id": templateID,
	})
	response, httpResp, err := r.client.DcimAPI.DcimConsoleServerPortTemplatesRetrieve(ctx, templateID).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, func() {
			tflog.Debug(ctx, "Console server port template not found, removing from state", map[string]interface{}{
				"id": templateID,
			})
			utils.RemoveMissingResource(ctx, req, resp)
		}) {
			return
		}
		resp.Diagnostics.AddError(
			"Error reading console server port template",
			utils.FormatAPIError(fmt.Sprintf("read console server port template ID %d", templateID), err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "read console server port template", httpResp, http.StatusOK) {
		return
	}

	// Map response to model
	r.mapResponseToModel(response, &data)

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update updates the resource and sets the updated Terraform state on success.
func (r *ConsoleServerPortTemplateResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data ConsoleServerPortTemplateResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	templateID := data.ID.ValueInt64()

	// Build the API request
	apiReq := netbox.NewWritableConsoleServerPortTemplateRequest(data.Name.ValueString())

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
	utils.ApplyLabel(apiReq, data.Label)

	if utils.IsSet(data.Type) {
		apiReq.SetType(netbox.ConsoleServerPortTemplateTypeValue(data.Type.ValueString()))
	} else if data.Type.IsNull() {
		// NetBox expects an empty enum value to clear the field.
		apiReq.SetType(netbox.CONSOLESERVERPORTTEMPLATETYPEVALUE_EMPTY)
	}

	// Apply description
	utils.ApplyDescription(apiReq, data.Description)

	tflog.Debug(ctx, "Updating console server port template", map[string]interface{}{
		"id": templateID,
	})

	response, httpResp, err := r.client.DcimAPI.DcimConsoleServerPortTemplatesUpdate(ctx, templateID).WritableConsoleServerPortTemplateRequest(*apiReq).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating console server port template",
			utils.FormatAPIError(fmt.Sprintf("update console server port template ID %d", templateID), err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "update console server port template", httpResp, http.StatusOK) {
		return
	}

	// Map response to model
	r.mapResponseToModel(response, &data)

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Delete deletes the resource and removes the Terraform state on success.
func (r *ConsoleServerPortTemplateResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data ConsoleServerPortTemplateResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	templateID := data.ID.ValueInt64()
	tflog.Debug(ctx, "Deleting console server port template", map[string]interface{}{
		"id": templateID,
	})
	httpResp, err := r.client.DcimAPI.DcimConsoleServerPortTemplatesDestroy(ctx, templateID).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, nil) {
			// Resource already deleted
			return
		}
		resp.Diagnostics.AddError(
			"Error deleting console server port template",
			utils.FormatAPIError(fmt.Sprintf("delete console server port template ID %d", templateID), err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "delete console server port template", httpResp, http.StatusNoContent) {
		return
	}
}

// ImportState imports the resource state from Terraform.
func (r *ConsoleServerPortTemplateResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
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
func (r *ConsoleServerPortTemplateResource) mapResponseToModel(template *netbox.ConsoleServerPortTemplate, data *ConsoleServerPortTemplateResourceModel) {
	data.ID = types.Int64Value(template.GetId())
	data.Name = types.StringValue(template.GetName())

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
	if template.HasLabel() && template.GetLabel() != "" {
		data.Label = types.StringValue(template.GetLabel())
	} else {
		data.Label = types.StringNull()
	}

	// Map type
	if template.Type != nil {
		v := string(template.Type.GetValue())
		if v != "" {
			data.Type = types.StringValue(v)
		} else {
			data.Type = types.StringNull()
		}
	} else {
		data.Type = types.StringNull()
	}

	// Map description
	data.Description = utils.StringFromAPI(template.HasDescription(), template.GetDescription, data.Description)
}
