// Package resources contains Terraform resource implementations for NetBox objects.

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
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// Ensure provider defined types fully satisfy framework interfaces.
var (
	_ resource.Resource                = &DeviceBayResource{}
	_ resource.ResourceWithConfigure   = &DeviceBayResource{}
	_ resource.ResourceWithImportState = &DeviceBayResource{}
	_ resource.ResourceWithIdentity    = &DeviceBayResource{}
)

// NewDeviceBayResource returns a new resource implementing the DeviceBay resource.
func NewDeviceBayResource() resource.Resource {
	return &DeviceBayResource{}
}

// DeviceBayResource defines the resource implementation.
type DeviceBayResource struct {
	ownedResource
}

// DeviceBayResourceModel describes the resource data model.
type DeviceBayResourceModel struct {
	ID              types.String `tfsdk:"id"`
	Device          types.String `tfsdk:"device"`
	Name            types.String `tfsdk:"name"`
	Label           types.String `tfsdk:"label"`
	Description     types.String `tfsdk:"description"`
	InstalledDevice types.String `tfsdk:"installed_device"`
	Tags            types.Set    `tfsdk:"tags"`
	CustomFields    types.Set    `tfsdk:"custom_fields"`
	OwnerModel
}

// Metadata returns the resource type name.
func (r *DeviceBayResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_device_bay"
}

// Schema defines the schema for the resource.
func (r *DeviceBayResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a device bay in NetBox. A device bay is a slot within a parent device where a child device can be installed, such as a blade server chassis slot or a modular switch slot.",
		Attributes: map[string]schema.Attribute{
			"id":     nbschema.IDAttribute("device bay"),
			"device": nbschema.RequiredReferenceAttributeWithDiffSuppress("device", "The parent device containing this device bay. Accepts ID or name."),
			"name":   nbschema.NameAttribute("device bay", 64),
			"label": schema.StringAttribute{
				MarkdownDescription: "Physical label for the device bay.",
				Optional:            true,
			},
			"installed_device": nbschema.ReferenceAttributeWithDiffSuppress("device", "The child device installed in this bay. Accepts ID or name."),
			"tags":             nbschema.TagsSlugAttribute(),
			"owner":            ownerAttribute(),
			"custom_fields":    nbschema.CustomFieldsAttribute(),
		},
	}

	// Add description attribute
	maps.Copy(resp.Schema.Attributes, nbschema.DescriptionOnlyAttributes("device bay"))

	// Tags and custom fields are defined directly in the schema above.
}

func (r *DeviceBayResource) IdentitySchema(ctx context.Context, req resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = nbschema.ImportIdentityWithCustomFieldsSchema()
}

// Configure adds the provider configured client to the resource.
func (r *DeviceBayResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// Create creates a new device bay resource.
func (r *DeviceBayResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data DeviceBayResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Build the request
	dbRequest, diags := r.buildRequest(ctx, &data, nil)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Debug(ctx, "Creating device bay", map[string]interface{}{
		"name":   data.Name.ValueString(),
		"device": data.Device.ValueString(),
	})
	data.setOwner(ctx, r.client, &dbRequest.Owner, types.StringNull(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	db, httpResp, err := r.client.DcimAPI.DcimDeviceBaysCreate(ctx).DeviceBayRequest(*dbRequest).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating device bay",
			utils.FormatAPIError("create device bay", err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "create device bay", httpResp, http.StatusCreated) {
		return
	}

	// Map response to state
	r.mapResponseToModel(ctx, db, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(data.ID.ValueString()), data.CustomFields, &resp.Diagnostics)
	tflog.Debug(ctx, "Created device bay", map[string]interface{}{
		"id":   db.GetId(),
		"name": db.GetName(),
	})
	data.ownerApplied(ctx, db.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Read reads the device bay resource.
func (r *DeviceBayResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data DeviceBayResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	dbID, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Invalid Device Bay ID",
			fmt.Sprintf("Could not parse device bay ID: %s", err),
		)
		return
	}
	tflog.Debug(ctx, "Reading device bay", map[string]interface{}{
		"id": dbID,
	})

	db, httpResp, err := r.client.DcimAPI.DcimDeviceBaysRetrieve(ctx, dbID).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, func() { utils.RemoveMissingResource(ctx, req, resp) }) {
			return
		}
		resp.Diagnostics.AddError(
			"Error reading device bay",
			utils.FormatAPIError(fmt.Sprintf("read device bay ID %d", dbID), err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "read device bay", httpResp, http.StatusOK) {
		return
	}

	// Map response to state
	r.mapResponseToModel(ctx, db, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(data.ID.ValueString()), data.CustomFields, &resp.Diagnostics)
	data.ownerRead(ctx, db.Owner, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update updates the device bay resource.
func (r *DeviceBayResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var state, data DeviceBayResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	dbID, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Invalid Device Bay ID",
			fmt.Sprintf("Could not parse device bay ID: %s", err),
		)
		return
	}

	// Build the request
	dbRequest, diags := r.buildRequest(ctx, &data, &state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Debug(ctx, "Updating device bay", map[string]interface{}{
		"id": dbID,
	})
	data.setOwner(ctx, r.client, &dbRequest.Owner, state.Owner, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	db, httpResp, err := r.client.DcimAPI.DcimDeviceBaysUpdate(ctx, dbID).DeviceBayRequest(*dbRequest).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating device bay",
			utils.FormatAPIError(fmt.Sprintf("update device bay ID %d", dbID), err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "update device bay", httpResp, http.StatusOK) {
		return
	}

	// Map response to state
	r.mapResponseToModel(ctx, db, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(data.ID.ValueString()), data.CustomFields, &resp.Diagnostics)
	data.ownerApplied(ctx, db.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Delete deletes the device bay resource.
func (r *DeviceBayResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data DeviceBayResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	dbID, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Invalid Device Bay ID",
			fmt.Sprintf("Could not parse device bay ID: %s", err),
		)
		return
	}
	tflog.Debug(ctx, "Deleting device bay", map[string]interface{}{
		"id": dbID,
	})

	httpResp, err := r.client.DcimAPI.DcimDeviceBaysDestroy(ctx, dbID).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, nil) {
			return
		}
		resp.Diagnostics.AddError(
			"Error deleting device bay",
			utils.FormatAPIError(fmt.Sprintf("delete device bay ID %d", dbID), err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "delete device bay", httpResp, http.StatusNoContent) {
		return
	}
}

// ImportState imports an existing device bay resource.
func (r *DeviceBayResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if parsed, ok := utils.ParseImportIdentityCustomFields(ctx, req.Identity, &resp.Diagnostics); ok {
		if resp.Diagnostics.HasError() {
			return
		}
		if parsed.ID == "" {
			resp.Diagnostics.AddError("Invalid import identity", "Identity id must be provided")
			return
		}

		dbID, err := utils.ParseID(parsed.ID)
		if err != nil {
			resp.Diagnostics.AddError(
				"Invalid Device Bay ID",
				fmt.Sprintf("Device Bay ID must be a number, got: %s", parsed.ID),
			)
			return
		}

		db, httpResp, err := r.client.DcimAPI.DcimDeviceBaysRetrieve(ctx, dbID).Execute()
		defer utils.CloseResponseBody(httpResp)
		if err != nil {
			resp.Diagnostics.AddError(
				"Error importing device bay",
				utils.FormatAPIError("read device bay", err, httpResp),
			)
			return
		}
		if !utils.ValidateStatusCode(&resp.Diagnostics, "import device bay", httpResp, http.StatusOK) {
			return
		}

		var data DeviceBayResourceModel
		data.Tags = types.SetNull(types.StringType)
		if db.Device.GetId() != 0 {
			data.Device = utils.UpdateReferenceAttribute(data.Device, db.Device.GetName(), "", db.Device.GetId())
		}
		if db.InstalledDevice.IsSet() && db.InstalledDevice.Get() != nil {
			installedDevice := db.InstalledDevice.Get()
			data.InstalledDevice = utils.UpdateReferenceAttribute(data.InstalledDevice, installedDevice.GetName(), "", installedDevice.GetId())
		}
		if parsed.HasCustomFields {
			if len(parsed.CustomFields) == 0 {
				data.CustomFields = types.SetValueMust(utils.GetCustomFieldsAttributeType().ElemType, []attr.Value{})
			} else {
				ownedSet, setDiags := types.SetValueFrom(ctx, utils.GetCustomFieldsAttributeType().ElemType, parsed.CustomFields)
				resp.Diagnostics.Append(setDiags...)
				if resp.Diagnostics.HasError() {
					return
				}
				data.CustomFields = ownedSet
			}
		} else {
			data.CustomFields = types.SetNull(utils.GetCustomFieldsAttributeType().ElemType)
		}

		r.mapResponseToModel(ctx, db, &data, &resp.Diagnostics)
		if resp.Diagnostics.HasError() {
			return
		}
		if parsed.HasCustomFields {
			data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, data.CustomFields, db.GetCustomFields(), &resp.Diagnostics)
		} else {
			data.CustomFields = types.SetNull(utils.GetCustomFieldsAttributeType().ElemType)
		}
		if resp.Diagnostics.HasError() {
			return
		}

		if resp.Identity != nil {
			listValue, listDiags := types.ListValueFrom(ctx, types.StringType, parsed.CustomFieldItems)
			resp.Diagnostics.Append(listDiags...)
			if resp.Diagnostics.HasError() {
				return
			}
			resp.Diagnostics.Append(resp.Identity.Set(ctx, &utils.ImportIdentityCustomFieldsModel{
				ID:           types.StringValue(parsed.ID),
				CustomFields: listValue,
			})...)
		}

		resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
		return
	}

	var data DeviceBayResourceModel
	data.ID = types.StringValue(req.ID)
	data.Tags = types.SetNull(types.StringType)
	data.CustomFields = types.SetNull(utils.GetCustomFieldsAttributeType().ElemType)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// buildRequest builds the API request from the Terraform model with merge-aware custom fields.
// state may be nil for Create operations, in which case only plan fields are used.
func (r *DeviceBayResource) buildRequest(ctx context.Context, data, state *DeviceBayResourceModel) (*netbox.DeviceBayRequest, diag.Diagnostics) {
	var diags diag.Diagnostics

	// Look up device
	deviceRef, lookupDiags := netboxlookup.LookupDevice(ctx, r.client, data.Device.ValueString())
	diags.Append(lookupDiags...)
	if diags.HasError() {
		return nil, diags
	}
	dbRequest := netbox.NewDeviceBayRequest(*deviceRef, data.Name.ValueString())

	// Set optional fields
	utils.ApplyLabel(dbRequest, data.Label)

	if !data.InstalledDevice.IsNull() && !data.InstalledDevice.IsUnknown() {
		installedDeviceRef, lookupDiags := netboxlookup.LookupDevice(ctx, r.client, data.InstalledDevice.ValueString())
		diags.Append(lookupDiags...)
		if diags.HasError() {
			return nil, diags
		}
		dbRequest.InstalledDevice = *netbox.NewNullableInt64(installedDeviceRef)
	} else if data.InstalledDevice.IsNull() {
		// Explicitly set to nil when removed from config
		dbRequest.SetInstalledDeviceNil()
	}

	// Handle description, tags, and custom fields with merge-aware behavior
	utils.ApplyDescription(dbRequest, data.Description)

	// Handle tags - merge-aware: use plan if provided, else use state (if available)
	if utils.IsSet(data.Tags) {
		utils.ApplyTagsFromSlugs(ctx, r.client, dbRequest, data.Tags, &diags)
	} else if state != nil && utils.IsSet(state.Tags) {
		utils.ApplyTagsFromSlugs(ctx, r.client, dbRequest, state.Tags, &diags)
	}
	if diags.HasError() {
		return nil, diags
	}

	// Apply custom fields with merge logic (preserves unmanaged fields from state)
	var stateCustomFields types.Set
	if state != nil {
		stateCustomFields = state.CustomFields
	} else {
		// For Create, there's no state to merge with
		stateCustomFields = types.SetNull(types.StringType)
	}
	utils.ApplyCustomFieldsWithMerge(ctx, dbRequest, data.CustomFields, stateCustomFields, &diags)
	if diags.HasError() {
		return nil, diags
	}
	return dbRequest, diags
}

// mapResponseToModel maps the API response to the Terraform model.
func (r *DeviceBayResource) mapResponseToModel(ctx context.Context, db *netbox.DeviceBay, data *DeviceBayResourceModel, diags *diag.Diagnostics) {
	data.ID = types.StringValue(fmt.Sprintf("%d", db.GetId()))
	data.Name = types.StringValue(db.GetName())

	// Map device - preserve user's input format
	data.Device = utils.UpdateReferenceAttribute(data.Device, db.Device.GetName(), "", db.Device.GetId())

	// Map label
	if label, ok := db.GetLabelOk(); ok && label != nil && *label != "" {
		data.Label = types.StringValue(*label)
	} else {
		data.Label = types.StringNull()
	}

	// Map description
	if desc, ok := db.GetDescriptionOk(); ok && desc != nil && *desc != "" {
		data.Description = types.StringValue(*desc)
	} else {
		data.Description = types.StringNull()
	}

	// Map installed_device - preserve user's input format
	if db.InstalledDevice.IsSet() && db.InstalledDevice.Get() != nil {
		installedDevice := db.InstalledDevice.Get()

		data.InstalledDevice = utils.UpdateReferenceAttribute(data.InstalledDevice, installedDevice.GetName(), "", installedDevice.GetId())
	} else {
		data.InstalledDevice = types.StringNull()
	}

	// Tags (slug list)
	data.Tags = utils.PopulateTagsSlugFromAPI(ctx, db.HasTags(), db.GetTags(), data.Tags)

	// Handle custom fields - use filtered-to-owned for partial management
	if db.HasCustomFields() {
		data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, data.CustomFields, db.GetCustomFields(), diags)
	}
}
