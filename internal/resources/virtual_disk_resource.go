// Package resources contains Terraform resource implementations for the Netbox provider.

package resources

import (
	"context"
	"fmt"
	"maps"
	"math"
	"net/http"
	"sync"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxlookup"
	nbschema "github.com/bab3l/terraform-provider-netbox/internal/schema"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/bab3l/terraform-provider-netbox/internal/validators"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// Ensure provider defined types fully satisfy framework interfaces.
var (
	_ resource.Resource                = &VirtualDiskResource{}
	_ resource.ResourceWithConfigure   = &VirtualDiskResource{}
	_ resource.ResourceWithImportState = &VirtualDiskResource{}
	_ resource.ResourceWithIdentity    = &VirtualDiskResource{}
)

// NewVirtualDiskResource returns a new VirtualDisk resource.
func NewVirtualDiskResource() resource.Resource {
	return &VirtualDiskResource{}
}

// VirtualDiskResource defines the resource implementation.
type VirtualDiskResource struct {
	ownedResource
}

// VirtualDiskResourceModel describes the resource data model.
type VirtualDiskResourceModel struct {
	ID             types.String `tfsdk:"id"`
	VirtualMachine types.String `tfsdk:"virtual_machine"`
	Name           types.String `tfsdk:"name"`
	Size           types.String `tfsdk:"size"`
	Description    types.String `tfsdk:"description"`
	Tags           types.Set    `tfsdk:"tags"`
	CustomFields   types.Set    `tfsdk:"custom_fields"`
	OwnerModel
}

// Metadata returns the resource type name.
func (r *VirtualDiskResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_virtual_disk"
}

// Schema defines the schema for the resource.
func (r *VirtualDiskResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a virtual disk attached to a virtual machine in Netbox. Virtual disks represent storage volumes associated with VMs.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The unique numeric ID of the virtual disk.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"virtual_machine": nbschema.RequiredReferenceAttributeWithDiffSuppress(
				"virtual machine",
				"ID or name of the virtual machine this disk belongs to. Required.",
			),
			"name": nbschema.NameAttribute("virtual disk", 64),
			"size": schema.StringAttribute{
				MarkdownDescription: "Size of the virtual disk in MB. Required.",
				Required:            true,
				Validators:          []validator.String{validators.WholeNumber(0, math.MaxInt32)},
			},
		},
	}

	// Add description attribute
	maps.Copy(resp.Schema.Attributes, nbschema.DescriptionOnlyAttributes("virtual disk"))

	// Add common metadata attributes (tags, custom_fields)
	resp.Schema.Attributes["tags"] = nbschema.TagsSlugAttribute()
	resp.Schema.Attributes["owner"] = ownerAttribute()
	resp.Schema.Attributes["custom_fields"] = nbschema.CustomFieldsAttribute()
}

func (r *VirtualDiskResource) IdentitySchema(ctx context.Context, req resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = nbschema.ImportIdentityWithCustomFieldsSchema()
}

// Configure adds the provider configured client to the resource.
func (r *VirtualDiskResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// virtualDiskLocks holds a *sync.Mutex for each ID of a virtual machine.
//
// NetBox adds up the virtual disks of a virtual machine whenever one of them
// changes. Two changes at the same time don't see each other, and leave a wrong
// total in the virtual machine's disk. So the provider makes them one by one.
var virtualDiskLocks sync.Map

// lockVirtualDisks waits until no other virtual disk of the virtual machine is
// being changed, and returns the function that ends the change.
func lockVirtualDisks(virtualMachineID int64) (unlock func()) {
	lock, _ := virtualDiskLocks.LoadOrStore(virtualMachineID, &sync.Mutex{})
	mutex := lock.(*sync.Mutex)
	mutex.Lock()
	return mutex.Unlock
}

// Create creates the resource and sets the initial Terraform state.
func (r *VirtualDiskResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data VirtualDiskResourceModel

	// Read Terraform plan data into the model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Lookup virtual machine
	vmRef, vmDiags := netboxlookup.LookupVirtualMachine(ctx, r.client, data.VirtualMachine.ValueString())
	resp.Diagnostics.Append(vmDiags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Parse size to int32
	size := int32Attribute("size", data.Size, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Create the VirtualDisk request
	vdRequest := netbox.NewVirtualDiskRequest(*vmRef, data.Name.ValueString(), *size)

	// Set optional fields - pass empty state since this is Create()
	var emptyState VirtualDiskResourceModel
	r.setOptionalFields(ctx, vdRequest, &data, &emptyState, &resp.Diagnostics)
	data.setOwner(ctx, r.client, &vdRequest.Owner, types.StringNull(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Debug(ctx, "Creating VirtualDisk", map[string]interface{}{
		"name":            data.Name.ValueString(),
		"virtual_machine": data.VirtualMachine.ValueString(),
		"size":            *size,
	})

	// Create the VirtualDisk
	unlock := lockVirtualDisks(*vmRef)
	vd, httpResp, err := r.client.VirtualizationAPI.VirtualizationVirtualDisksCreate(ctx).VirtualDiskRequest(*vdRequest).Execute()
	unlock()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating VirtualDisk",
			utils.FormatAPIError("create VirtualDisk", err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "create VirtualDisk", httpResp, http.StatusCreated) {
		return
	}

	// Map response to model
	r.mapVirtualDiskToState(ctx, vd, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Debug(ctx, "Created VirtualDisk", map[string]interface{}{
		"id":   data.ID.ValueString(),
		"name": data.Name.ValueString(),
	})

	// Save data into Terraform state
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(data.ID.ValueString()), data.CustomFields, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	data.ownerApplied(ctx, vd.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Read refreshes the Terraform state with the latest data.
func (r *VirtualDiskResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data VirtualDiskResourceModel

	// Read Terraform prior state data into the model
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)

	// Preserve original custom_fields from state for potential restoration
	originalCustomFields := data.CustomFields
	if resp.Diagnostics.HasError() {
		return
	}

	// Parse the ID
	id, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Invalid ID",
			fmt.Sprintf("Unable to parse ID %q: %s", data.ID.ValueString(), err.Error()),
		)
		return
	}
	tflog.Debug(ctx, "Reading VirtualDisk", map[string]interface{}{
		"id": id,
	})

	// Get the VirtualDisk from Netbox
	vd, httpResp, err := r.client.VirtualizationAPI.VirtualizationVirtualDisksRetrieve(ctx, id).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, func() { utils.RemoveMissingResource(ctx, req, resp) }) {
			return
		}
		resp.Diagnostics.AddError(
			"Error reading VirtualDisk",
			utils.FormatAPIError(fmt.Sprintf("read VirtualDisk ID %d", id), err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "read VirtualDisk", httpResp, http.StatusOK) {
		return
	}

	// Map response to model
	r.mapVirtualDiskToState(ctx, vd, &data, &resp.Diagnostics)
	tflog.Debug(ctx, "Read VirtualDisk", map[string]interface{}{
		"id":   data.ID.ValueString(),
		"name": data.Name.ValueString(),
	})

	// If custom_fields was null or empty before (not managed or explicitly cleared),
	// restore that state after mapping.
	// This prevents Terraform from trying to manage fields that aren't in the configuration.
	if originalCustomFields.IsNull() || (utils.IsSet(originalCustomFields) && len(originalCustomFields.Elements()) == 0) {
		tflog.Debug(ctx, "Custom fields unmanaged/cleared, preserving original state during Read", map[string]interface{}{
			"was_null":  originalCustomFields.IsNull(),
			"was_empty": !originalCustomFields.IsNull() && len(originalCustomFields.Elements()) == 0,
		})
		data.CustomFields = originalCustomFields
	}

	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(data.ID.ValueString()), data.CustomFields, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	data.ownerRead(ctx, vd.Owner, resp.Private, &resp.Diagnostics)
	// Save updated data into Terraform state
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update updates the resource and sets the updated Terraform state on success.

func (r *VirtualDiskResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var state, plan VirtualDiskResourceModel

	// Read Terraform plan data into the model
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Parse the ID
	id, err := utils.ParseID(plan.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Invalid ID",
			fmt.Sprintf("Unable to parse ID %q: %s", plan.ID.ValueString(), err.Error()),
		)
		return
	}

	// Lookup virtual machine
	vmRef, vmDiags := netboxlookup.LookupVirtualMachine(ctx, r.client, plan.VirtualMachine.ValueString())
	resp.Diagnostics.Append(vmDiags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Parse size to int32
	size := int32Attribute("size", plan.Size, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Create the VirtualDisk request
	vdRequest := netbox.NewVirtualDiskRequest(*vmRef, plan.Name.ValueString(), *size)

	// Set optional fields
	r.setOptionalFields(ctx, vdRequest, &plan, &state, &resp.Diagnostics)
	plan.setOwner(ctx, r.client, &vdRequest.Owner, state.Owner, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Debug(ctx, "Updating VirtualDisk", map[string]interface{}{
		"id":   id,
		"name": plan.Name.ValueString(),
	})

	// Update the VirtualDisk
	unlock := lockVirtualDisks(*vmRef)
	vd, httpResp, err := r.client.VirtualizationAPI.VirtualizationVirtualDisksUpdate(ctx, id).VirtualDiskRequest(*vdRequest).Execute()
	unlock()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating VirtualDisk",
			utils.FormatAPIError(fmt.Sprintf("update VirtualDisk ID %d", id), err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "update VirtualDisk", httpResp, http.StatusOK) {
		return
	}

	// Store plan's custom_fields to filter the response
	planCustomFields := plan.CustomFields

	// Map response to model
	r.mapVirtualDiskToState(ctx, vd, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Filter custom_fields to only those owned by this resource
	plan.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, planCustomFields, vd.GetCustomFields(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(plan.ID.ValueString()), plan.CustomFields, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Debug(ctx, "Updated VirtualDisk", map[string]interface{}{
		"id":   plan.ID.ValueString(),
		"name": plan.Name.ValueString(),
	})

	plan.ownerApplied(ctx, vd.Owner, req.Config, resp.Private, &resp.Diagnostics)
	// Save updated data into Terraform state
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete deletes the resource and removes the Terraform state on success.
func (r *VirtualDiskResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data VirtualDiskResourceModel

	// Read Terraform prior state data into the model
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Parse the ID
	id, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Invalid ID",
			fmt.Sprintf("Unable to parse ID %q: %s", data.ID.ValueString(), err.Error()),
		)
		return
	}
	tflog.Debug(ctx, "Deleting VirtualDisk", map[string]interface{}{
		"id": id,
	})

	// The state may refer to the virtual machine by name. If the virtual disk
	// can't be read, deleting it reports the reason.
	vd, readResp, err := r.client.VirtualizationAPI.VirtualizationVirtualDisksRetrieve(ctx, id).Execute()
	defer utils.CloseResponseBody(readResp)
	if err == nil {
		defer lockVirtualDisks(vd.VirtualMachine.GetId())()
	}

	// Delete the VirtualDisk
	httpResp, err := r.client.VirtualizationAPI.VirtualizationVirtualDisksDestroy(ctx, id).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, nil) {
			return // Already deleted
		}
		resp.Diagnostics.AddError(
			"Error deleting VirtualDisk",
			utils.FormatAPIError(fmt.Sprintf("delete VirtualDisk ID %d", id), err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "delete VirtualDisk", httpResp, http.StatusNoContent) {
		return
	}
	tflog.Debug(ctx, "Deleted VirtualDisk", map[string]interface{}{
		"id": id,
	})
}

func (r *VirtualDiskResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if parsed, ok := utils.ParseImportIdentityCustomFields(ctx, req.Identity, &resp.Diagnostics); ok {
		if resp.Diagnostics.HasError() {
			return
		}
		if parsed.ID == "" {
			resp.Diagnostics.AddError("Invalid import identity", "Identity id must be provided")
			return
		}

		id, err := utils.ParseID(parsed.ID)
		if err != nil {
			resp.Diagnostics.AddError("Invalid ID", fmt.Sprintf("Unable to parse ID %q: %s", parsed.ID, err.Error()))
			return
		}

		vd, httpResp, err := r.client.VirtualizationAPI.VirtualizationVirtualDisksRetrieve(ctx, id).Execute()
		defer utils.CloseResponseBody(httpResp)
		if err != nil {
			resp.Diagnostics.AddError("Error importing VirtualDisk", utils.FormatAPIError(fmt.Sprintf("read VirtualDisk ID %d", id), err, httpResp))
			return
		}
		if !utils.ValidateStatusCode(&resp.Diagnostics, "read VirtualDisk", httpResp, http.StatusOK) {
			return
		}

		var data VirtualDiskResourceModel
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

		r.mapVirtualDiskToState(ctx, vd, &data, &resp.Diagnostics)
		if resp.Diagnostics.HasError() {
			return
		}

		if parsed.HasCustomFields {
			data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, data.CustomFields, vd.GetCustomFields(), &resp.Diagnostics)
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

	importObject(ctx, "virtual disk", func(ctx context.Context, id int64) (*netbox.VirtualDisk, *http.Response, error) {
		return r.client.VirtualizationAPI.VirtualizationVirtualDisksRetrieve(ctx, id).Execute()
	}, req, resp)
}

// setOptionalFields sets optional fields on the VirtualDisk request from the resource model.
func (r *VirtualDiskResource) setOptionalFields(ctx context.Context, vdRequest *netbox.VirtualDiskRequest, plan *VirtualDiskResourceModel, state *VirtualDiskResourceModel, diags *diag.Diagnostics) {
	// Apply description and metadata fields
	utils.ApplyDescription(vdRequest, plan.Description)
	utils.ApplyTagsFromSlugs(ctx, r.client, vdRequest, plan.Tags, diags)
	utils.ApplyCustomFieldsWithMerge(ctx, vdRequest, plan.CustomFields, state.CustomFields, diags)
}

// mapVirtualDiskToState maps a Netbox VirtualDisk to the Terraform state model.
func (r *VirtualDiskResource) mapVirtualDiskToState(ctx context.Context, vd *netbox.VirtualDisk, data *VirtualDiskResourceModel, diags *diag.Diagnostics) {
	data.ID = types.StringValue(fmt.Sprintf("%d", vd.Id))
	data.Name = types.StringValue(vd.Name)

	// VirtualMachine - preserve user's input format
	data.VirtualMachine = utils.UpdateReferenceAttribute(data.VirtualMachine, vd.VirtualMachine.GetName(), "", vd.VirtualMachine.GetId())
	data.Size = utils.WholeNumberFromAPI(vd.Size, data.Size)

	// Description
	if vd.Description != nil && *vd.Description != "" {
		data.Description = types.StringValue(*vd.Description)
	} else {
		data.Description = types.StringNull()
	}

	// Handle tags (slug list) with empty-set preservation
	data.Tags = utils.PopulateTagsSlugFromAPI(ctx, len(vd.Tags) > 0, vd.Tags, data.Tags)

	// Handle custom fields using consolidated helper
	data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, data.CustomFields, vd.CustomFields, diags)
}
