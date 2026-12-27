package resources

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"strings"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	"github.com/bab3l/terraform-provider-netbox/internal/planmodifiers"
	nbschema "github.com/bab3l/terraform-provider-netbox/internal/schema"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/bab3l/terraform-provider-netbox/internal/validators"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// Ensure provider defined types fully satisfy framework interfaces.
var (
	_ resource.Resource                = &MACAddressResource{}
	_ resource.ResourceWithConfigure   = &MACAddressResource{}
	_ resource.ResourceWithImportState = &MACAddressResource{}
	_ resource.ResourceWithIdentity    = &MACAddressResource{}
)

// NewMACAddressResource returns a new MAC address resource.
func NewMACAddressResource() resource.Resource {
	return &MACAddressResource{}
}

// MACAddressResource defines the resource implementation.
type MACAddressResource struct {
	ownedResource
}

// MACAddressResourceModel describes the resource data model.
type MACAddressResourceModel struct {
	ID                 types.String `tfsdk:"id"`
	MACAddress         types.String `tfsdk:"mac_address"`
	AssignedObjectType types.String `tfsdk:"assigned_object_type"`
	AssignedObjectID   types.Int64  `tfsdk:"assigned_object_id"`
	Description        types.String `tfsdk:"description"`
	Comments           types.String `tfsdk:"comments"`
	Tags               types.Set    `tfsdk:"tags"`
	CustomFields       types.Set    `tfsdk:"custom_fields"`
	OwnerModel
}

// Metadata returns the resource type name.
func (r *MACAddressResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_mac_address"
}

// Schema defines the schema for the resource.
func (r *MACAddressResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	// NetBox refuses to move or unassign a primary MAC address, and deletes an
	// interface's MAC addresses together with the interface. A replacement
	// handles both; assigning an unassigned MAC address needs none.
	const replaceDescription = "Replaces the MAC address when it is moved to another object or unassigned."

	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a MAC address in NetBox. Since NetBox 4.2, MAC addresses are objects that are assigned to an interface or VM interface. To make one the interface's primary MAC address, add a `netbox_interface_primary_mac_address` or `netbox_vm_interface_primary_mac_address`. See the guide \"MAC addresses in provider 0.2\" for moving from the `mac_address` of interfaces. Requires NetBox 4.2 or later.",
		Attributes: map[string]schema.Attribute{
			"id": nbschema.IDAttribute("MAC address"),
			"mac_address": schema.StringAttribute{
				MarkdownDescription: "The MAC address, in the format `AA:BB:CC:DD:EE:FF` (not case-sensitive).",
				Required:            true,
				Validators:          []validator.String{validators.ValidMACAddress()},
				PlanModifiers:       []planmodifier.String{planmodifiers.IgnoreCase()},
			},
			"assigned_object_type": schema.StringAttribute{
				MarkdownDescription: "The type of the object the MAC address is assigned to: `dcim.interface` or `virtualization.vminterface`. Requires `assigned_object_id`. Moving or unassigning a MAC address replaces it.",
				Optional:            true,
				Validators: []validator.String{
					stringvalidator.OneOf(macAddressObjectTypeInterface, macAddressObjectTypeVMInterface),
					stringvalidator.AlsoRequires(path.MatchRoot("assigned_object_id")),
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplaceIf(func(_ context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
						resp.RequiresReplace = !req.StateValue.IsNull()
					}, replaceDescription, replaceDescription),
				},
			},
			"assigned_object_id": schema.Int64Attribute{
				MarkdownDescription: "The ID of the interface or VM interface the MAC address is assigned to. Requires `assigned_object_type`. Moving or unassigning a MAC address replaces it.",
				Optional:            true,
				Validators: []validator.Int64{
					int64validator.AlsoRequires(path.MatchRoot("assigned_object_type")),
				},
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.RequiresReplaceIf(func(_ context.Context, req planmodifier.Int64Request, resp *int64planmodifier.RequiresReplaceIfFuncResponse) {
						resp.RequiresReplace = !req.StateValue.IsNull()
					}, replaceDescription, replaceDescription),
				},
			},
		},
	}

	maps.Copy(resp.Schema.Attributes, nbschema.CommonDescriptiveAttributes("MAC address"))
	resp.Schema.Attributes["tags"] = nbschema.TagsSlugAttribute()
	resp.Schema.Attributes["owner"] = ownerAttribute()
	resp.Schema.Attributes["custom_fields"] = nbschema.CustomFieldsAttribute()
}

// IdentitySchema defines the identity used for imports.
func (r *MACAddressResource) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = nbschema.ImportIdentityWithCustomFieldsSchema()
}

// Configure adds the provider configured client to the resource.
func (r *MACAddressResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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
func (r *MACAddressResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data MACAddressResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !netboxversion.Require(r.client, netboxversion.MACAddressObjects, path.Root("mac_address"), &resp.Diagnostics) {
		return
	}

	macRequest := r.buildRequest(ctx, &data, nil, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Debug(ctx, "Creating MAC address", map[string]interface{}{"mac_address": data.MACAddress.ValueString()})
	data.setOwner(ctx, r.client, &macRequest.Owner, types.StringNull(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	mac, httpResp, err := r.client.DcimAPI.DcimMacAddressesCreate(ctx).MACAddressRequest(*macRequest).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError("Error creating MAC address", utils.FormatAPIError("create MAC address", err, httpResp))
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "create MAC address", httpResp, http.StatusCreated) {
		return
	}

	r.mapToState(ctx, mac, &data, &resp.Diagnostics)
	utils.SetIdentityCustomFields(ctx, resp.Identity, data.ID, data.CustomFields, &resp.Diagnostics)
	data.ownerApplied(ctx, mac.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Read refreshes the Terraform state with the latest data.
func (r *MACAddressResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data MACAddressResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid ID", err.Error())
		return
	}
	mac, httpResp, err := r.client.DcimAPI.DcimMacAddressesRetrieve(ctx, id).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, func() { utils.RemoveMissingResource(ctx, req, resp) }) {
			return
		}
		resp.Diagnostics.AddError("Error reading MAC address", utils.FormatAPIError(fmt.Sprintf("read MAC address ID %d", id), err, httpResp))
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "read MAC address", httpResp, http.StatusOK) {
		return
	}

	// Custom fields that aren't managed here stay out of the state.
	originalCustomFields := data.CustomFields
	r.mapToState(ctx, mac, &data, &resp.Diagnostics)
	if originalCustomFields.IsNull() || len(originalCustomFields.Elements()) == 0 {
		data.CustomFields = originalCustomFields
	}
	utils.SetIdentityCustomFields(ctx, resp.Identity, data.ID, data.CustomFields, &resp.Diagnostics)
	data.ownerRead(ctx, mac.Owner, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update updates the resource and sets the updated Terraform state on success.
func (r *MACAddressResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var state, plan MACAddressResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := utils.ParseID(plan.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid ID", err.Error())
		return
	}

	macRequest := r.buildRequest(ctx, &plan, &state, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Debug(ctx, "Updating MAC address", map[string]interface{}{"id": id, "mac_address": plan.MACAddress.ValueString()})
	plan.setOwner(ctx, r.client, &macRequest.Owner, state.Owner, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	mac, httpResp, err := r.client.DcimAPI.DcimMacAddressesUpdate(ctx, id).MACAddressRequest(*macRequest).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError("Error updating MAC address", utils.FormatAPIError(fmt.Sprintf("update MAC address ID %d", id), err, httpResp))
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "update MAC address", httpResp, http.StatusOK) {
		return
	}

	r.mapToState(ctx, mac, &plan, &resp.Diagnostics)
	utils.SetIdentityCustomFields(ctx, resp.Identity, plan.ID, plan.CustomFields, &resp.Diagnostics)
	plan.ownerApplied(ctx, mac.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete deletes the resource and removes the Terraform state on success.
func (r *MACAddressResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data MACAddressResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid ID", err.Error())
		return
	}
	tflog.Debug(ctx, "Deleting MAC address", map[string]interface{}{"id": id})
	httpResp, err := r.client.DcimAPI.DcimMacAddressesDestroy(ctx, id).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, nil) {
			return
		}
		resp.Diagnostics.AddError("Error deleting MAC address", utils.FormatAPIError(fmt.Sprintf("delete MAC address ID %d", id), err, httpResp))
		return
	}
	utils.ValidateStatusCode(&resp.Diagnostics, "delete MAC address", httpResp, http.StatusNoContent)
}

// ImportState imports an existing MAC address by ID or identity.
func (r *MACAddressResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parsed, ok := utils.ParseImportIdentityCustomFields(ctx, req.Identity, &resp.Diagnostics)
	if !ok {
		importObject(ctx, "mac address", func(ctx context.Context, id int64) (*netbox.MACAddress, *http.Response, error) {
			return r.client.DcimAPI.DcimMacAddressesRetrieve(ctx, id).Execute()
		}, req, resp)
		return
	}
	if resp.Diagnostics.HasError() {
		return
	}
	if parsed.ID == "" {
		resp.Diagnostics.AddError("Invalid import identity", "Identity id must be provided")
		return
	}
	id, err := utils.ParseID(parsed.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid ID", err.Error())
		return
	}
	mac, httpResp, err := r.client.DcimAPI.DcimMacAddressesRetrieve(ctx, id).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError("Error importing MAC address", utils.FormatAPIError(fmt.Sprintf("read MAC address ID %d", id), err, httpResp))
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "import MAC address", httpResp, http.StatusOK) {
		return
	}

	var data MACAddressResourceModel
	data.Tags = utils.PopulateTagsSlugFromAPI(ctx, mac.HasTags(), mac.GetTags(), data.Tags)
	elemType := utils.GetCustomFieldsAttributeType().ElemType
	data.CustomFields = types.SetNull(elemType)
	if parsed.HasCustomFields {
		if len(parsed.CustomFields) == 0 {
			data.CustomFields = types.SetValueMust(elemType, []attr.Value{})
		} else {
			ownedSet, setDiags := types.SetValueFrom(ctx, elemType, parsed.CustomFields)
			resp.Diagnostics.Append(setDiags...)
			if resp.Diagnostics.HasError() {
				return
			}
			data.CustomFields = ownedSet
		}
	}
	r.mapToState(ctx, mac, &data, &resp.Diagnostics)
	if !parsed.HasCustomFields {
		data.CustomFields = types.SetNull(elemType)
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
}

// buildRequest builds the create request, or the update request if state is set.
func (r *MACAddressResource) buildRequest(ctx context.Context, plan, state *MACAddressResourceModel, diags *diag.Diagnostics) *netbox.MACAddressRequest {
	macRequest := netbox.NewMACAddressRequest(plan.MACAddress.ValueString())

	// Unassigning replaces the resource, so an update never has to clear these.
	if utils.IsSet(plan.AssignedObjectType) && utils.IsSet(plan.AssignedObjectID) {
		macRequest.SetAssignedObjectType(plan.AssignedObjectType.ValueString())
		macRequest.SetAssignedObjectId(plan.AssignedObjectID.ValueInt64())
	}

	utils.ApplyDescription(macRequest, plan.Description)
	utils.ApplyComments(macRequest, plan.Comments)
	utils.ApplyTagsFromSlugs(ctx, r.client, macRequest, plan.Tags, diags)
	if state != nil {
		utils.ApplyCustomFieldsWithMerge(ctx, macRequest, plan.CustomFields, state.CustomFields, diags)
	} else {
		utils.ApplyCustomFields(ctx, macRequest, plan.CustomFields, diags)
	}
	return macRequest
}

// mapToState maps a MAC address from the API to the Terraform state model.
func (r *MACAddressResource) mapToState(ctx context.Context, mac *netbox.MACAddress, data *MACAddressResourceModel, diags *diag.Diagnostics) {
	data.ID = types.StringValue(fmt.Sprintf("%d", mac.GetId()))

	// NetBox returns upper case; keep the configured spelling.
	if !strings.EqualFold(data.MACAddress.ValueString(), mac.GetMacAddress()) {
		data.MACAddress = types.StringValue(mac.GetMacAddress())
	}

	data.AssignedObjectType = types.StringPointerValue(mac.AssignedObjectType.Get())
	data.AssignedObjectID = types.Int64PointerValue(mac.AssignedObjectId.Get())
	data.Description = utils.StringFromAPI(mac.HasDescription(), mac.GetDescription, data.Description)
	data.Comments = utils.StringFromAPI(mac.HasComments(), mac.GetComments, data.Comments)
	data.Tags = utils.PopulateTagsSlugFilteredToOwned(ctx, mac.HasTags(), mac.GetTags(), data.Tags)
	data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, data.CustomFields, mac.GetCustomFields(), diags)
}
