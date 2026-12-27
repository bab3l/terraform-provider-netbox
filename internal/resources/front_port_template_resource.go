// Package resources provides Terraform resource implementations for NetBox objects.

package resources

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxlookup"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	nbschema "github.com/bab3l/terraform-provider-netbox/internal/schema"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/diag"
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
	_ resource.Resource                = &FrontPortTemplateResource{}
	_ resource.ResourceWithImportState = &FrontPortTemplateResource{}
)

// NewFrontPortTemplateResource returns a new resource implementing the front port template resource.
func NewFrontPortTemplateResource() resource.Resource {
	return &FrontPortTemplateResource{}
}

// FrontPortTemplateResource defines the resource implementation.
type FrontPortTemplateResource struct {
	client *netbox.APIClient
}

// FrontPortTemplateResourceModel describes the resource data model.
type FrontPortTemplateResourceModel struct {
	ID          types.Int64  `tfsdk:"id"`
	DeviceType  types.String `tfsdk:"device_type"`
	ModuleType  types.String `tfsdk:"module_type"`
	Name        types.String `tfsdk:"name"`
	Label       types.String `tfsdk:"label"`
	Type        types.String `tfsdk:"type"`
	Color       types.String `tfsdk:"color"`
	Description types.String `tfsdk:"description"`

	FrontPortMappingsModel
}

// Metadata returns the resource type name.
func (r *FrontPortTemplateResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_front_port_template"
}

// Schema defines the schema for the resource.
func (r *FrontPortTemplateResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a front port template in NetBox. Front port templates define the default front ports that will be created on new devices of a specific device type or modules of a module type. Each front port must map to a rear port. NetBox copies the template only when it creates a device or module, so a `netbox_device` or `netbox_module` in the same configuration needs `depends_on` to wait for it.",
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				MarkdownDescription: "The unique numeric ID of the front port template.",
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
				MarkdownDescription: "The name of the front port template. Use {module} as a substitution for the module bay position when attached to a module type.",
				Required:            true,
			},
			"label": schema.StringAttribute{
				MarkdownDescription: "Physical label of the front port template.",
				Optional:            true,
			},
			"type": schema.StringAttribute{
				MarkdownDescription: "The type of front port (e.g., `8p8c`, `8p6c`, `110-punch`, `bnc`, `f`, `n`, `mrj21`, `fc`, `lc`, `lc-pc`, `lc-upc`, `lc-apc`, `lsh`, `lsh-pc`, `lsh-upc`, `lsh-apc`, `mpo`, `mtrj`, `sc`, `sc-pc`, `sc-upc`, `sc-apc`, `st`, `cs`, `sn`, `sma-905`, `sma-906`, `splice`, `other`).",
				Required:            true,
			},
			"color": schema.StringAttribute{
				MarkdownDescription: "Color of the front port in hex format (e.g., `aa1409`).",
				Optional:            true,
			},
		},
	}

	maps.Copy(resp.Schema.Attributes, frontPortMappingAttributes("The rear port template that this front port template maps to (ID or name). It must belong to the same device type or module type."))

	// Add description attribute
	maps.Copy(resp.Schema.Attributes, nbschema.DescriptionOnlyAttributes("front port template"))
}

// Configure adds the provider configured client to the resource.
func (r *FrontPortTemplateResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// rearPortLookup returns the lookup of references to rear port templates of the
// request's device type or module type.
func (r *FrontPortTemplateResource) rearPortLookup(ctx context.Context, apiReq *netbox.WritableFrontPortTemplateRequest) func(reference string) (int64, diag.Diagnostics) {
	return func(reference string) (int64, diag.Diagnostics) {
		id, diags := netboxlookup.LookupRearPortTemplate(ctx, r.client, reference, apiReq.DeviceType.Get(), apiReq.ModuleType.Get())
		if diags.HasError() {
			return 0, diags
		}
		return *id, diags
	}
}

// rearPortPositions returns the number of positions of a rear port template in
// NetBox.
func (r *FrontPortTemplateResource) rearPortPositions(ctx context.Context) func(id int64) (*int32, error) {
	return func(id int64) (*int32, error) {
		template, httpResp, err := r.client.DcimAPI.DcimRearPortTemplatesRetrieve(ctx, id).Execute()
		defer utils.CloseResponseBody(httpResp)
		if err != nil {
			return nil, errors.New(utils.FormatAPIError(fmt.Sprintf("read rear port template ID %d", id), err, httpResp))
		}
		return template.Positions, nil
	}
}

// Create creates the resource and sets the initial Terraform state.
func (r *FrontPortTemplateResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data FrontPortTemplateResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Build the API request
	apiReq := netbox.NewWritableFrontPortTemplateRequest(
		data.Name.ValueString(),
		netbox.FrontPortTemplateTypeValue(data.Type.ValueString()),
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

	mappings := data.resolve(ctx, r.rearPortLookup(ctx, apiReq), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// NetBox 4.5 replaced rear_port and rear_port_position with rear_ports
	if netboxversion.Supports(r.client, netboxversion.PortMappings) {
		checkRearPortPositions(mappings, nil, r.rearPortPositions(ctx), &resp.Diagnostics)
		if resp.Diagnostics.HasError() {
			return
		}
		apiReq.RearPorts = frontPortTemplateMappingRequests(mappings)
		if utils.IsSet(data.Positions) {
			apiReq.SetPositions(data.Positions.ValueInt32())
		}
	} else {
		setLegacyFrontPortMapping(&apiReq.AdditionalProperties, mappings)
	}

	// Set optional fields
	utils.ApplyLabel(apiReq, data.Label)

	if !data.Color.IsNull() && !data.Color.IsUnknown() {
		apiReq.SetColor(data.Color.ValueString())
	}

	// Apply description
	utils.ApplyDescription(apiReq, data.Description)
	tflog.Debug(ctx, "Creating front port template", map[string]interface{}{
		"name":      data.Name.ValueString(),
		"rear_port": data.RearPort.ValueString(),
	})
	response, httpResp, err := r.client.DcimAPI.DcimFrontPortTemplatesCreate(ctx).WritableFrontPortTemplateRequest(*apiReq).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating front port template",
			utils.FormatAPIError("create front port template", err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "create front port template", httpResp, http.StatusCreated) {
		return
	}

	// Map response to model. The object exists even if this reports an error, so
	// it is saved to state either way.
	r.mapResponseToModel(ctx, response, &data, &resp.Diagnostics)
	tflog.Trace(ctx, "Created front port template", map[string]interface{}{
		"id": data.ID.ValueInt64(),
	})
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Read refreshes the Terraform state with the latest data.
func (r *FrontPortTemplateResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data FrontPortTemplateResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	templateID := data.ID.ValueInt64()
	tflog.Debug(ctx, "Reading front port template", map[string]interface{}{
		"id": templateID,
	})
	response, httpResp, err := r.client.DcimAPI.DcimFrontPortTemplatesRetrieve(ctx, templateID).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, func() {
			tflog.Debug(ctx, "Front port template not found, removing from state", map[string]interface{}{
				"id": templateID,
			})
			utils.RemoveMissingResource(ctx, req, resp)
		}) {
			return
		}
		resp.Diagnostics.AddError(
			"Error reading front port template",
			utils.FormatAPIError(fmt.Sprintf("read front port template ID %d", templateID), err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "read front port template", httpResp, http.StatusOK) {
		return
	}

	// Map response to model
	r.mapResponseToModel(ctx, response, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update updates the resource and sets the updated Terraform state on success.
func (r *FrontPortTemplateResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data FrontPortTemplateResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	templateID := data.ID.ValueInt64()

	// Build the API request
	apiReq := netbox.NewWritableFrontPortTemplateRequest(
		data.Name.ValueString(),
		netbox.FrontPortTemplateTypeValue(data.Type.ValueString()),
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

	mappings := data.resolve(ctx, r.rearPortLookup(ctx, apiReq), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// NetBox 4.5 replaced rear_port and rear_port_position with rear_ports
	hasMappings := netboxversion.Supports(r.client, netboxversion.PortMappings)
	if !hasMappings {
		setLegacyFrontPortMapping(&apiReq.AdditionalProperties, mappings)
	} else if utils.IsSet(data.Positions) {
		apiReq.SetPositions(data.Positions.ValueInt32())
	}

	// Set optional fields
	utils.ApplyLabel(apiReq, data.Label)
	if utils.IsSet(data.Color) {
		apiReq.SetColor(data.Color.ValueString())
	} else if data.Color.IsNull() {
		// Explicitly clear color when removed from config
		apiReq.SetColor("")
	}

	// Apply description
	utils.ApplyDescription(apiReq, data.Description)
	tflog.Debug(ctx, "Updating front port template", map[string]interface{}{
		"id": templateID,
	})

	var response *netbox.FrontPortTemplate
	update := func() bool {
		updated, httpResp, err := r.client.DcimAPI.DcimFrontPortTemplatesUpdate(ctx, templateID).WritableFrontPortTemplateRequest(*apiReq).Execute()
		defer utils.CloseResponseBody(httpResp)
		if err != nil {
			resp.Diagnostics.AddError(
				"Error updating front port template",
				utils.FormatAPIError(fmt.Sprintf("update front port template ID %d", templateID), err, httpResp),
			)
			return false
		}
		response = updated
		return utils.ValidateStatusCode(&resp.Diagnostics, "update front port template", httpResp, http.StatusOK)
	}
	if hasMappings {
		current, httpResp, err := r.client.DcimAPI.DcimFrontPortTemplatesRetrieve(ctx, templateID).Execute()
		defer utils.CloseResponseBody(httpResp)
		if err != nil {
			resp.Diagnostics.AddError(
				"Error updating front port template",
				utils.FormatAPIError(fmt.Sprintf("read front port template ID %d", templateID), err, httpResp),
			)
			return
		}
		currentMappings := utils.FrontPortTemplateMappingsFromAPI(current.RearPorts, current.AdditionalProperties)
		checkRearPortPositions(mappings, currentMappings, r.rearPortPositions(ctx), &resp.Diagnostics)
		if resp.Diagnostics.HasError() {
			return
		}
		if !updateFrontPortMappings(
			currentMappings, current.Positions, mappings, data.Positions,
			func(m []utils.FrontPortMapping) { apiReq.RearPorts = frontPortTemplateMappingRequests(m) },
			func(m []utils.FrontPortMapping, positions int32) error {
				patch := netbox.PatchedWritableFrontPortTemplateRequest{RearPorts: frontPortTemplateMappingRequests(m), Positions: &positions}
				_, httpResp, err := r.client.DcimAPI.DcimFrontPortTemplatesPartialUpdate(ctx, templateID).PatchedWritableFrontPortTemplateRequest(patch).Execute()
				defer utils.CloseResponseBody(httpResp)
				if err != nil {
					return errors.New(utils.FormatAPIError(fmt.Sprintf("set the mappings of front port template ID %d", templateID), err, httpResp))
				}
				return nil
			},
			update, &resp.Diagnostics,
		) {
			return
		}
	} else if !update() {
		return
	}

	// Map response to model. The object exists even if this reports an error, so
	// it is saved to state either way.
	r.mapResponseToModel(ctx, response, &data, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Delete deletes the resource and removes the Terraform state on success.
func (r *FrontPortTemplateResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data FrontPortTemplateResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	templateID := data.ID.ValueInt64()
	tflog.Debug(ctx, "Deleting front port template", map[string]interface{}{
		"id": templateID,
	})
	httpResp, err := r.client.DcimAPI.DcimFrontPortTemplatesDestroy(ctx, templateID).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, nil) {
			// Resource already deleted
			return
		}
		resp.Diagnostics.AddError(
			"Error deleting front port template",
			utils.FormatAPIError(fmt.Sprintf("delete front port template ID %d", templateID), err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "delete front port template", httpResp, http.StatusNoContent) {
		return
	}
}

// ImportState imports the resource state from Terraform.
func (r *FrontPortTemplateResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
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
func (r *FrontPortTemplateResource) mapResponseToModel(ctx context.Context, template *netbox.FrontPortTemplate, data *FrontPortTemplateResourceModel, diags *diag.Diagnostics) {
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

	// Map type
	data.Type = types.StringValue(string(template.Type.GetValue()))

	// Map label
	data.Label = utils.StringFromAPI(template.HasLabel(), template.GetLabel, data.Label)

	// Map color - always set since it's computed
	data.Color = utils.StringFromAPI(template.HasColor(), template.GetColor, data.Color)

	// Map the rear port mappings. From NetBox 4.5 on they hold only the ID of the
	// rear port template, so a reference by name needs a lookup.
	name := func(id int64) string {
		if rearPort := utils.GetLegacyObject(template.AdditionalProperties, "rear_port"); rearPort != nil {
			return rearPort.GetName()
		}
		rearPort, httpResp, err := r.client.DcimAPI.DcimRearPortTemplatesRetrieve(ctx, id).Execute()
		defer utils.CloseResponseBody(httpResp)
		if err != nil {
			diags.AddError("Error reading rear port template",
				utils.FormatAPIError(fmt.Sprintf("read rear port template ID %d", id), err, httpResp))
			return ""
		}
		return rearPort.GetName()
	}
	data.refresh(ctx, template.Positions, utils.FrontPortTemplateMappingsFromAPI(template.RearPorts, template.AdditionalProperties), rearPortNames(name), diags)

	// Map description
	data.Description = utils.StringFromAPI(template.HasDescription(), template.GetDescription, data.Description)
}
