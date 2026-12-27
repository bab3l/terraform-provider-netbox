// Package resources contains Terraform resource implementations for the Netbox provider.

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
	"github.com/bab3l/terraform-provider-netbox/internal/validators"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// Ensure provider defined types fully satisfy framework interfaces.
var (
	_ resource.Resource                = &VLANResource{}
	_ resource.ResourceWithImportState = &VLANResource{}
	_ resource.ResourceWithIdentity    = &VLANResource{}
)

func NewVLANResource() resource.Resource {
	return &VLANResource{}
}

// VLANResource defines the resource implementation.
type VLANResource struct {
	ownedResource
	// create sends the request that creates the VLAN. If nil, that is a POST to
	// the collection of VLANs; the resource that allocates VLANs sets another.
	create func(context.Context, netbox.WritableVLANRequest) (*netbox.VLAN, *http.Response, error)
}

// VLANResourceModel describes the resource data model.
type VLANResourceModel struct {
	ID           types.String `tfsdk:"id"`
	VID          types.Int64  `tfsdk:"vid"`
	Name         types.String `tfsdk:"name"`
	Site         types.String `tfsdk:"site"`
	Group        types.String `tfsdk:"group"`
	Tenant       types.String `tfsdk:"tenant"`
	Status       types.String `tfsdk:"status"`
	Role         types.String `tfsdk:"role"`
	Description  types.String `tfsdk:"description"`
	Comments     types.String `tfsdk:"comments"`
	Tags         types.Set    `tfsdk:"tags"`
	CustomFields types.Set    `tfsdk:"custom_fields"`
	OwnerModel
}

func (r *VLANResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_vlan"
}

func (r *VLANResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a VLAN in Netbox. VLANs (Virtual Local Area Networks) represent layer 2 broadcast domains that can be assigned to interfaces and used to organize network resources.",
		Attributes: map[string]schema.Attribute{
			"id": nbschema.IDAttribute("VLAN"),
			"vid": schema.Int64Attribute{
				MarkdownDescription: "VLAN ID (1-4094). This is the numeric identifier used on network devices. Required.",
				Required:            true,
				Validators: []validator.Int64{
					validators.ValidVLANIDInt64(),
				},
			},
			"name":   nbschema.NameAttribute("VLAN", 64),
			"site":   nbschema.ReferenceAttributeWithDiffSuppress("site", "ID or slug of the site this VLAN belongs to."),
			"group":  nbschema.ReferenceAttributeWithDiffSuppress("VLAN group", "ID or slug of the VLAN group this VLAN belongs to."),
			"tenant": nbschema.ReferenceAttributeWithDiffSuppress("tenant", "ID or slug of the tenant this VLAN belongs to."),
			"status": schema.StringAttribute{
				MarkdownDescription: "Operational status of the VLAN. Valid values: " + choices.ExtensibleList(netbox.AllowedVLANStatusValueEnumValues) + ". Defaults to `active`.",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("active"),
			},
			"role": nbschema.ReferenceAttributeWithDiffSuppress(
				"role",
				"ID or slug of the role assigned to this VLAN.",
			),
		},
	}

	// Add description and comments attributes
	maps.Copy(resp.Schema.Attributes, nbschema.CommonDescriptiveAttributes("VLAN"))

	// Add common metadata attributes (tags, custom_fields)
	resp.Schema.Attributes["tags"] = nbschema.TagsSlugAttribute()
	resp.Schema.Attributes["owner"] = ownerAttribute()
	resp.Schema.Attributes["custom_fields"] = nbschema.CustomFieldsAttribute()
}

func (r *VLANResource) IdentitySchema(ctx context.Context, req resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = nbschema.ImportIdentityWithCustomFieldsSchema()
}

func (r *VLANResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *VLANResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data VLANResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Debug(ctx, "Creating VLAN", map[string]interface{}{
		"vid":  data.VID.ValueInt64(),
		"name": data.Name.ValueString(),
	})

	// Convert VID to int32 with overflow check
	vid, err := utils.SafeInt32FromValue(data.VID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid VLAN ID", fmt.Sprintf("VID overflow: %s", err))
		return
	}

	// Prepare the VLAN request
	vlanRequest := netbox.WritableVLANRequest{
		Vid:  vid,
		Name: data.Name.ValueString(),
	}

	// Set optional fields (pass nil state since this is Create)
	r.setOptionalFields(ctx, &vlanRequest, &data, nil, &resp.Diagnostics)
	data.setOwner(ctx, r.client, &vlanRequest.Owner, types.StringNull(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Create the VLAN via API
	create := r.create
	if create == nil {
		create = func(ctx context.Context, request netbox.WritableVLANRequest) (*netbox.VLAN, *http.Response, error) {
			return r.client.IpamAPI.IpamVlansCreate(ctx).WritableVLANRequest(request).Execute()
		}
	}
	vlan, httpResp, err := create(ctx, vlanRequest)
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		handler := utils.CreateErrorHandler{
			ResourceType: "netbox_vlan",
			ResourceName: "this.vlan",
			SlugValue:    "",
			LookupFunc:   nil,
		}
		handler.HandleCreateError(ctx, err, httpResp, &resp.Diagnostics)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "create VLAN", httpResp, http.StatusCreated) {
		return
	}
	tflog.Debug(ctx, "Created VLAN", map[string]interface{}{
		"id":   vlan.GetId(),
		"vid":  vlan.GetVid(),
		"name": vlan.GetName(),
	})

	// Map response back to state
	r.mapVLANToState(ctx, vlan, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(data.ID.ValueString()), data.CustomFields, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	data.ownerApplied(ctx, vlan.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *VLANResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data VLANResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Parse the ID
	vlanID := data.ID.ValueString()
	var id int64
	id, err := utils.ParseID(vlanID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid VLAN ID", fmt.Sprintf("VLAN ID must be a number, got: %s", vlanID))
		return
	}
	tflog.Debug(ctx, "Reading VLAN", map[string]interface{}{
		"id": id,
	})

	// Read the VLAN via API
	vlan, httpResp, err := r.client.IpamAPI.IpamVlansRetrieve(ctx, id).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, func() {
			tflog.Debug(ctx, "VLAN not found, removing from state", map[string]interface{}{
				"id": id,
			})
			utils.RemoveMissingResource(ctx, req, resp)
		}) {
			return
		}
		resp.Diagnostics.AddError(
			"Error reading VLAN",
			utils.FormatAPIError(fmt.Sprintf("read VLAN ID %d", id), err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "read VLAN", httpResp, http.StatusOK) {
		return
	}
	tflog.Debug(ctx, "Read VLAN", map[string]interface{}{
		"id":   vlan.GetId(),
		"vid":  vlan.GetVid(),
		"name": vlan.GetName(),
	})

	// Preserve original custom_fields value from state if null or empty
	originalCustomFields := data.CustomFields

	// Map response back to state
	r.mapVLANToState(ctx, vlan, &data, &resp.Diagnostics)

	// Restore null/empty custom_fields to prevent unwanted updates
	if originalCustomFields.IsNull() || (!originalCustomFields.IsUnknown() && len(originalCustomFields.Elements()) == 0) {
		data.CustomFields = originalCustomFields
	}
	if resp.Diagnostics.HasError() {
		return
	}
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(data.ID.ValueString()), data.CustomFields, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	data.ownerRead(ctx, vlan.Owner, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *VLANResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan VLANResourceModel
	var state VLANResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Parse the ID
	data := plan
	vlanID := data.ID.ValueString()
	var id int64
	id, err := utils.ParseID(vlanID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid VLAN ID", fmt.Sprintf("VLAN ID must be a number, got: %s", vlanID))
		return
	}
	tflog.Debug(ctx, "Updating VLAN", map[string]interface{}{
		"id":   id,
		"vid":  data.VID.ValueInt64(),
		"name": data.Name.ValueString(),
	})

	// Convert VID to int32 with overflow check
	vid, err := utils.SafeInt32FromValue(data.VID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid VLAN ID", fmt.Sprintf("VID overflow: %s", err))
		return
	}

	// Prepare the VLAN request
	vlanRequest := netbox.WritableVLANRequest{
		Vid:  vid,
		Name: data.Name.ValueString(),
	}

	// Set optional fields (pass state for merge-aware custom fields)
	r.setOptionalFields(ctx, &vlanRequest, &data, &state, &resp.Diagnostics)
	data.setOwner(ctx, r.client, &vlanRequest.Owner, state.Owner, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Update the VLAN via API
	// PUT would reset qinq_svlan, which NetBox rejects for a customer VLAN; see
	// partialUpdate.
	patch := netbox.PatchedWritableVLANRequest{AdditionalProperties: partialUpdate(&vlanRequest, &resp.Diagnostics)}
	if resp.Diagnostics.HasError() {
		return
	}
	vlan, httpResp, err := r.client.IpamAPI.IpamVlansPartialUpdate(ctx, id).PatchedWritableVLANRequest(patch).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating VLAN",
			utils.FormatAPIError(fmt.Sprintf("update VLAN ID %d", id), err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "update VLAN", httpResp, http.StatusOK) {
		return
	}
	tflog.Debug(ctx, "Updated VLAN", map[string]interface{}{
		"id":   vlan.GetId(),
		"vid":  vlan.GetVid(),
		"name": vlan.GetName(),
	})

	// Map response back to state
	r.mapVLANToState(ctx, vlan, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(data.ID.ValueString()), data.CustomFields, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	data.ownerApplied(ctx, vlan.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *VLANResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data VLANResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Parse the ID
	vlanID := data.ID.ValueString()
	var id int64
	id, err := utils.ParseID(vlanID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid VLAN ID", fmt.Sprintf("VLAN ID must be a number, got: %s", vlanID))
		return
	}
	tflog.Debug(ctx, "Deleting VLAN", map[string]interface{}{
		"id":   id,
		"vid":  data.VID.ValueInt64(),
		"name": data.Name.ValueString(),
	})

	// Delete the VLAN via API
	httpResp, err := r.client.IpamAPI.IpamVlansDestroy(ctx, id).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, func() {
			tflog.Debug(ctx, "VLAN already deleted", map[string]interface{}{
				"id": id,
			})
		}) {
			return
		}
		resp.Diagnostics.AddError(
			"Error deleting VLAN",
			utils.FormatAPIError(fmt.Sprintf("delete VLAN ID %d", id), err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "delete VLAN", httpResp, http.StatusNoContent) {
		return
	}
	tflog.Debug(ctx, "Deleted VLAN", map[string]interface{}{
		"id": id,
	})
}

func (r *VLANResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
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
			resp.Diagnostics.AddError("Invalid VLAN ID", fmt.Sprintf("VLAN ID must be a number, got: %s", parsed.ID))
			return
		}

		vlan, httpResp, err := r.client.IpamAPI.IpamVlansRetrieve(ctx, id).Execute()
		defer utils.CloseResponseBody(httpResp)
		if err != nil {
			resp.Diagnostics.AddError("Error importing VLAN", utils.FormatAPIError(fmt.Sprintf("read VLAN ID %d", id), err, httpResp))
			return
		}
		if !utils.ValidateStatusCode(&resp.Diagnostics, "read VLAN", httpResp, http.StatusOK) {
			return
		}

		var data VLANResourceModel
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

		r.mapVLANToState(ctx, vlan, &data, &resp.Diagnostics)
		if resp.Diagnostics.HasError() {
			return
		}

		if parsed.HasCustomFields {
			data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, data.CustomFields, vlan.GetCustomFields(), &resp.Diagnostics)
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

	importObject(ctx, "vlan", func(ctx context.Context, id int64) (*netbox.VLAN, *http.Response, error) {
		return r.client.IpamAPI.IpamVlansRetrieve(ctx, id).Execute()
	}, req, resp)
}

// setOptionalFields sets optional fields on the VLAN request from the resource model.
// state parameter: pass nil during Create, pass state during Update for merge-aware custom_fields

func (r *VLANResource) setOptionalFields(ctx context.Context, vlanRequest *netbox.WritableVLANRequest, data *VLANResourceModel, state *VLANResourceModel, diags *diag.Diagnostics) {
	// Site
	if utils.IsSet(data.Site) {
		site, siteDiags := netboxlookup.LookupSite(ctx, r.client, data.Site.ValueString())
		diags.Append(siteDiags...)
		if diags.HasError() {
			return
		}
		vlanRequest.Site = *netbox.NewNullableInt64(site)
	} else if data.Site.IsNull() {
		vlanRequest.SetSiteNil()
	}

	// Group
	if utils.IsSet(data.Group) {
		group, groupDiags := netboxlookup.LookupVLANGroup(ctx, r.client, data.Group.ValueString())
		diags.Append(groupDiags...)
		if diags.HasError() {
			return
		}
		vlanRequest.Group = *netbox.NewNullableInt64(group)
	} else if data.Group.IsNull() {
		vlanRequest.SetGroupNil()
	}

	// Tenant
	if utils.IsSet(data.Tenant) {
		tenant, tenantDiags := netboxlookup.LookupTenant(ctx, r.client, data.Tenant.ValueString())
		diags.Append(tenantDiags...)
		if diags.HasError() {
			return
		}
		vlanRequest.Tenant = *netbox.NewNullableInt64(tenant)
	} else if data.Tenant.IsNull() {
		vlanRequest.SetTenantNil()
	}

	// Status - Optional+Computed field: always set value (defaults to "active")
	statusValue := "active" // default
	if !data.Status.IsNull() && !data.Status.IsUnknown() {
		statusValue = data.Status.ValueString()
	}
	status := netbox.VLANStatusValue(statusValue)
	vlanRequest.Status = &status

	// Role
	if utils.IsSet(data.Role) {
		role, roleDiags := netboxlookup.LookupRole(ctx, r.client, data.Role.ValueString())
		diags.Append(roleDiags...)
		if diags.HasError() {
			return
		}
		vlanRequest.Role = *netbox.NewNullableInt64(role)
	} else if data.Role.IsNull() {
		vlanRequest.SetRoleNil()
	}

	// Set common fields (description, comments, tags)
	utils.ApplyDescriptiveFields(vlanRequest, data.Description, data.Comments)
	utils.ApplyTagsFromSlugs(ctx, r.client, vlanRequest, data.Tags, diags)
	if diags.HasError() {
		return
	}

	// Handle custom fields with merge-aware logic
	if state != nil {
		// Update: merge plan custom fields with existing state custom fields
		utils.ApplyCustomFieldsWithMerge(ctx, vlanRequest, data.CustomFields, state.CustomFields, diags)
	} else {
		// Create: apply plan custom fields directly
		utils.ApplyCustomFields(ctx, vlanRequest, data.CustomFields, diags)
	}

	if diags.HasError() {
		return
	}
}

// mapVLANToState maps a VLAN API response to the resource model.
func (r *VLANResource) mapVLANToState(ctx context.Context, vlan *netbox.VLAN, data *VLANResourceModel, diags *diag.Diagnostics) {
	data.ID = types.StringValue(fmt.Sprintf("%d", vlan.GetId()))
	data.VID = types.Int64Value(int64(vlan.GetVid()))
	data.Name = types.StringValue(vlan.GetName())

	// Site
	if vlan.HasSite() && vlan.Site.Get() != nil {
		data.Site = utils.UpdateReferenceAttribute(data.Site, vlan.Site.Get().Name, vlan.Site.Get().Slug, vlan.Site.Get().Id)
	} else {
		data.Site = types.StringNull()
	}

	// Group - preserve user's input format
	if vlan.HasGroup() && vlan.Group.Get() != nil {
		group := vlan.Group.Get()
		data.Group = utils.UpdateReferenceAttribute(data.Group, group.GetName(), group.GetSlug(), group.GetId())
	} else {
		data.Group = types.StringNull()
	}

	// Tenant
	if vlan.HasTenant() && vlan.Tenant.Get() != nil {
		data.Tenant = utils.UpdateReferenceAttribute(data.Tenant, vlan.Tenant.Get().Name, vlan.Tenant.Get().Slug, vlan.Tenant.Get().Id)
	} else {
		data.Tenant = types.StringNull()
	}

	// Status - always set since it's computed (defaults to "active")
	if vlan.HasStatus() {
		data.Status = types.StringValue(string(vlan.Status.GetValue()))
	} else {
		data.Status = types.StringValue("active")
	}

	// Role - preserve user's input format
	if vlan.HasRole() && vlan.Role.Get() != nil {
		role := vlan.Role.Get()
		data.Role = utils.UpdateReferenceAttribute(data.Role, role.GetName(), role.GetSlug(), role.GetId())
	} else {
		data.Role = types.StringNull()
	}

	// Description
	if desc, ok := vlan.GetDescriptionOk(); ok && desc != nil && *desc != "" {
		data.Description = types.StringValue(*desc)
	} else {
		data.Description = types.StringNull()
	}

	// Comments
	if comments, ok := vlan.GetCommentsOk(); ok && comments != nil && *comments != "" {
		data.Comments = types.StringValue(*comments)
	} else {
		data.Comments = types.StringNull()
	}

	// Handle tags (slug list) with empty-set preservation
	data.Tags = utils.PopulateTagsSlugFromAPI(ctx, vlan.HasTags(), vlan.GetTags(), data.Tags)

	// Handle custom fields using filter-to-owned pattern
	data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, data.CustomFields, vlan.GetCustomFields(), diags)
}
