// Package resources contains Terraform resource implementations for the Netbox provider.

package resources

import (
	"context"
	"fmt"
	"maps"
	"net/http"

	"github.com/bab3l/go-netbox"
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
	_ resource.Resource                = &VLANGroupResource{}
	_ resource.ResourceWithImportState = &VLANGroupResource{}
	_ resource.ResourceWithIdentity    = &VLANGroupResource{}
)

func NewVLANGroupResource() resource.Resource {
	return &VLANGroupResource{}
}

// VLANGroupResource defines the resource implementation.
type VLANGroupResource struct {
	ownedResource
}

// VLANGroupResourceModel describes the resource data model.
type VLANGroupResourceModel struct {
	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	Slug         types.String `tfsdk:"slug"`
	ScopeType    types.String `tfsdk:"scope_type"`
	ScopeID      types.String `tfsdk:"scope_id"`
	VidRanges    types.Set    `tfsdk:"vid_ranges"`
	Description  types.String `tfsdk:"description"`
	Tags         types.Set    `tfsdk:"tags"`
	CustomFields types.Set    `tfsdk:"custom_fields"`
	OwnerModel
}

func (r *VLANGroupResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_vlan_group"
}

func (r *VLANGroupResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a VLAN Group in Netbox. VLAN Groups are used to organize VLANs and ensure VLAN ID uniqueness within a specific scope such as a site, location, or region.",
		Attributes: map[string]schema.Attribute{
			"id":          nbschema.IDAttribute("VLAN Group"),
			"name":        nbschema.NameAttribute("VLAN Group", 100),
			"slug":        nbschema.SlugAttribute("VLAN Group"),
			"description": nbschema.DescriptionAttribute("VLAN Group"),
			"scope_type": schema.StringAttribute{
				MarkdownDescription: "The type of object to scope this VLAN Group to. Valid values: `dcim.site`, `dcim.sitegroup`, `dcim.region`, `dcim.location`, `dcim.rack`, `virtualization.clustergroup`, `virtualization.cluster`.",
				Optional:            true,
			},
			"scope_id": schema.StringAttribute{
				MarkdownDescription: "The ID of the object to scope this VLAN Group to. Must be used together with `scope_type`.",
				Optional:            true,
			},
		},
	}

	resp.Schema.Attributes["vid_ranges"] = vlanGroupRangesAttribute()

	// Add description attribute
	maps.Copy(resp.Schema.Attributes, nbschema.DescriptionOnlyAttributes("VLAN Group"))

	// Add common metadata attributes (tags, custom_fields)
	resp.Schema.Attributes["tags"] = nbschema.TagsSlugAttribute()
	resp.Schema.Attributes["owner"] = ownerAttribute()
	resp.Schema.Attributes["custom_fields"] = nbschema.CustomFieldsAttribute()
}

func (r *VLANGroupResource) IdentitySchema(ctx context.Context, req resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = nbschema.ImportIdentityWithCustomFieldsSchema()
}

func (r *VLANGroupResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *VLANGroupResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data VLANGroupResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Debug(ctx, "Creating VLAN Group", map[string]interface{}{
		"name": data.Name.ValueString(),
		"slug": data.Slug.ValueString(),
	})

	// Prepare the VLAN Group request
	vlanGroupRequest := netbox.VLANGroupRequest{
		Name: data.Name.ValueString(),
		Slug: data.Slug.ValueString(),
	}

	// Set optional fields
	r.setOptionalFields(ctx, &vlanGroupRequest, &data, &resp.Diagnostics)
	data.setOwner(ctx, r.client, &vlanGroupRequest.Owner, types.StringNull(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	writeVLANGroupRanges(&vlanGroupRequest, data.VidRanges, types.SetNull(types.StringType))

	// Create the VLAN Group via API
	vlanGroup, httpResp, err := r.client.IpamAPI.IpamVlanGroupsCreate(ctx).VLANGroupRequest(vlanGroupRequest).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		handler := utils.CreateErrorHandler{
			ResourceType: "netbox_vlan_group",
			ResourceName: "this.vlan_group",
			SlugValue:    data.Slug.ValueString(),
			LookupFunc: func(lookupCtx context.Context, slug string) (string, error) {
				list, _, lookupErr := r.client.IpamAPI.IpamVlanGroupsList(lookupCtx).Slug([]string{slug}).Execute()
				if lookupErr != nil {
					return "", lookupErr
				}
				if list != nil && len(list.Results) > 0 {
					return fmt.Sprintf("%d", list.Results[0].GetId()), nil
				}
				return "", nil
			},
		}
		handler.HandleCreateError(ctx, err, httpResp, &resp.Diagnostics)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "create VLAN Group", httpResp, http.StatusCreated) {
		return
	}
	tflog.Debug(ctx, "Created VLAN Group", map[string]interface{}{
		"id":   vlanGroup.GetId(),
		"name": vlanGroup.GetName(),
	})

	// Map response back to state
	r.mapVLANGroupToState(ctx, vlanGroup, &data, &resp.Diagnostics)
	data.VidRanges = r.appliedRanges(ctx, vlanGroup.GetId(), data.VidRanges)
	vlanGroupRangesManaged.recordApplied(ctx, req.Config, resp.Private, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(data.ID.ValueString()), data.CustomFields, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	data.ownerApplied(ctx, vlanGroup.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *VLANGroupResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data VLANGroupResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Parse the ID
	vlanGroupID := data.ID.ValueString()
	var id int64
	id, err := utils.ParseID(vlanGroupID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid VLAN Group ID", fmt.Sprintf("VLAN Group ID must be a number, got: %s", vlanGroupID))
		return
	}
	tflog.Debug(ctx, "Reading VLAN Group", map[string]interface{}{
		"id": id,
	})

	// Read the VLAN Group via API
	vlanGroup, httpResp, err := r.client.IpamAPI.IpamVlanGroupsRetrieve(ctx, id).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, func() {
			tflog.Debug(ctx, "VLAN Group not found, removing from state", map[string]interface{}{
				"id": id,
			})
			utils.RemoveMissingResource(ctx, req, resp)
		}) {
			return
		}
		resp.Diagnostics.AddError(
			"Error reading VLAN Group",
			utils.FormatAPIError(fmt.Sprintf("read VLAN Group ID %d", id), err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "read VLAN Group", httpResp, http.StatusOK) {
		return
	}
	tflog.Debug(ctx, "Read VLAN Group", map[string]interface{}{
		"id":   vlanGroup.GetId(),
		"name": vlanGroup.GetName(),
	})

	// Map response back to state
	prior := data.VidRanges
	r.mapVLANGroupToState(ctx, vlanGroup, &data, &resp.Diagnostics)
	data.VidRanges = vlanGroupRangesFromAPI(vlanGroup.VidRanges, prior)
	vlanGroupRangesManaged.recordRead(ctx, prior, data.VidRanges, resp.Private, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(data.ID.ValueString()), data.CustomFields, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	data.ownerRead(ctx, vlanGroup.Owner, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *VLANGroupResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var state, plan VLANGroupResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Parse the ID
	vlanGroupID := plan.ID.ValueString()
	var id int64
	id, err := utils.ParseID(vlanGroupID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid VLAN Group ID", fmt.Sprintf("VLAN Group ID must be a number, got: %s", vlanGroupID))
		return
	}
	tflog.Debug(ctx, "Updating VLAN Group", map[string]interface{}{
		"id":   id,
		"name": plan.Name.ValueString(),
	})

	// Prepare the VLAN Group request
	vlanGroupRequest := netbox.VLANGroupRequest{
		Name: plan.Name.ValueString(),
		Slug: plan.Slug.ValueString(),
	}

	// Set optional fields
	r.setOptionalFieldsWithMerge(ctx, &vlanGroupRequest, &plan, &state, &resp.Diagnostics)
	plan.setOwner(ctx, r.client, &vlanGroupRequest.Owner, state.Owner, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	writeVLANGroupRanges(&vlanGroupRequest, plan.VidRanges, state.VidRanges)

	// Update the VLAN Group via API
	vlanGroup, httpResp, err := r.client.IpamAPI.IpamVlanGroupsUpdate(ctx, id).VLANGroupRequest(vlanGroupRequest).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating VLAN Group",
			utils.FormatAPIError(fmt.Sprintf("update VLAN Group ID %d", id), err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "update VLAN Group", httpResp, http.StatusOK) {
		return
	}
	tflog.Debug(ctx, "Updated VLAN Group", map[string]interface{}{
		"id":   vlanGroup.GetId(),
		"name": vlanGroup.GetName(),
	})

	// Map response back to state
	r.mapVLANGroupToState(ctx, vlanGroup, &plan, &resp.Diagnostics)
	plan.VidRanges = r.appliedRanges(ctx, vlanGroup.GetId(), plan.VidRanges)
	vlanGroupRangesManaged.recordApplied(ctx, req.Config, resp.Private, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(plan.ID.ValueString()), plan.CustomFields, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ownerApplied(ctx, vlanGroup.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *VLANGroupResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data VLANGroupResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Parse the ID
	vlanGroupID := data.ID.ValueString()
	var id int64
	id, err := utils.ParseID(vlanGroupID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid VLAN Group ID", fmt.Sprintf("VLAN Group ID must be a number, got: %s", vlanGroupID))
		return
	}
	tflog.Debug(ctx, "Deleting VLAN Group", map[string]interface{}{
		"id":   id,
		"name": data.Name.ValueString(),
	})

	// Delete the VLAN Group via API
	httpResp, err := r.client.IpamAPI.IpamVlanGroupsDestroy(ctx, id).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, func() {
			tflog.Debug(ctx, "VLAN Group already deleted", map[string]interface{}{
				"id": id,
			})
		}) {
			return
		}
		resp.Diagnostics.AddError(
			"Error deleting VLAN Group",
			utils.FormatAPIError(fmt.Sprintf("delete VLAN Group ID %d", id), err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "delete VLAN Group", httpResp, http.StatusNoContent) {
		return
	}
	tflog.Debug(ctx, "Deleted VLAN Group", map[string]interface{}{
		"id": id,
	})
}

func (r *VLANGroupResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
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
			resp.Diagnostics.AddError("Invalid VLAN Group ID", fmt.Sprintf("VLAN Group ID must be a number, got: %s", parsed.ID))
			return
		}

		vlanGroup, httpResp, err := r.client.IpamAPI.IpamVlanGroupsRetrieve(ctx, id).Execute()
		defer utils.CloseResponseBody(httpResp)
		if err != nil {
			resp.Diagnostics.AddError("Error importing VLAN Group", utils.FormatAPIError(fmt.Sprintf("read VLAN Group ID %d", id), err, httpResp))
			return
		}
		if !utils.ValidateStatusCode(&resp.Diagnostics, "read VLAN Group", httpResp, http.StatusOK) {
			return
		}

		var data VLANGroupResourceModel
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

		r.mapVLANGroupToState(ctx, vlanGroup, &data, &resp.Diagnostics)
		data.VidRanges = types.SetNull(types.StringType) // Read adds it, and records that Terraform didn't set it.
		if resp.Diagnostics.HasError() {
			return
		}

		if parsed.HasCustomFields {
			data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, data.CustomFields, vlanGroup.GetCustomFields(), &resp.Diagnostics)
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

	importObject(ctx, "vlan group", func(ctx context.Context, id int64) (*netbox.VLANGroup, *http.Response, error) {
		return r.client.IpamAPI.IpamVlanGroupsRetrieve(ctx, id).Execute()
	}, req, resp)
}

// setOptionalFieldsWithMerge sets optional fields with custom fields merge support for Update operations.
func (r *VLANGroupResource) setOptionalFieldsWithMerge(ctx context.Context, vlanGroupRequest *netbox.VLANGroupRequest, plan *VLANGroupResourceModel, state *VLANGroupResourceModel, diags *diag.Diagnostics) {
	// Description
	utils.ApplyDescription(vlanGroupRequest, plan.Description)

	// Scope type
	if utils.IsSet(plan.ScopeType) {
		scopeType := plan.ScopeType.ValueString()
		vlanGroupRequest.ScopeType = *netbox.NewNullableString(&scopeType)
	} else if plan.ScopeType.IsNull() {
		vlanGroupRequest.SetScopeTypeNil()
	}

	// Scope ID
	if utils.IsSet(plan.ScopeID) {
		scopeID, err := utils.ParseID(plan.ScopeID.ValueString())
		if err != nil {
			diags.AddError("Invalid Scope ID", fmt.Sprintf("Scope ID must be a number, got: %s", plan.ScopeID.ValueString()))
			return
		}
		vlanGroupRequest.ScopeId = *netbox.NewNullableInt64(&scopeID)
	} else if plan.ScopeID.IsNull() {
		vlanGroupRequest.SetScopeIdNil()
	}

	// Apply tags (if specified in plan)
	if utils.IsSet(plan.Tags) {
		utils.ApplyTagsFromSlugs(ctx, r.client, vlanGroupRequest, plan.Tags, diags)
	} else if utils.IsSet(state.Tags) {
		utils.ApplyTagsFromSlugs(ctx, r.client, vlanGroupRequest, state.Tags, diags)
	}
	if diags.HasError() {
		return
	}

	// Apply custom fields with merge-aware logic
	utils.ApplyCustomFieldsWithMerge(ctx, vlanGroupRequest, plan.CustomFields, state.CustomFields, diags)
}

func (r *VLANGroupResource) setOptionalFields(ctx context.Context, vlanGroupRequest *netbox.VLANGroupRequest, data *VLANGroupResourceModel, diags *diag.Diagnostics) {
	// Description
	vlanGroupRequest.Description = utils.StringPtr(data.Description)

	// Scope type
	if utils.IsSet(data.ScopeType) {
		scopeType := data.ScopeType.ValueString()
		vlanGroupRequest.ScopeType = *netbox.NewNullableString(&scopeType)
	}

	// Scope ID
	if utils.IsSet(data.ScopeID) {
		scopeID, err := utils.ParseID(data.ScopeID.ValueString())
		if err != nil {
			diags.AddError("Invalid Scope ID", fmt.Sprintf("Scope ID must be a number, got: %s", data.ScopeID.ValueString()))
			return
		}
		vlanGroupRequest.ScopeId = *netbox.NewNullableInt64(&scopeID)
	}

	// Apply metadata fields (tags, custom_fields)
	utils.ApplyTagsFromSlugs(ctx, r.client, vlanGroupRequest, data.Tags, diags)
	utils.ApplyCustomFields(ctx, vlanGroupRequest, data.CustomFields, diags)
}

// mapVLANGroupToState maps a VLANGroup API response to the resource model.
func (r *VLANGroupResource) mapVLANGroupToState(ctx context.Context, vlanGroup *netbox.VLANGroup, data *VLANGroupResourceModel, diags *diag.Diagnostics) {
	data.ID = types.StringValue(fmt.Sprintf("%d", vlanGroup.GetId()))
	data.Name = types.StringValue(vlanGroup.GetName())
	data.Slug = types.StringValue(vlanGroup.GetSlug())

	// Scope type
	if scopeType, ok := vlanGroup.GetScopeTypeOk(); ok && scopeType != nil && *scopeType != "" {
		data.ScopeType = types.StringValue(*scopeType)
	} else {
		data.ScopeType = types.StringNull()
	}

	// Scope ID
	if vlanGroup.HasScopeId() && vlanGroup.ScopeId.Get() != nil {
		data.ScopeID = utils.WholeNumberFromAPI(*vlanGroup.ScopeId.Get(), data.ScopeID)
	} else {
		data.ScopeID = types.StringNull()
	}

	// Description
	if desc, ok := vlanGroup.GetDescriptionOk(); ok && desc != nil && *desc != "" {
		data.Description = types.StringValue(*desc)
	} else {
		data.Description = types.StringNull()
	}

	// Handle tags (slug list) with empty-set preservation
	data.Tags = utils.PopulateTagsSlugFromAPI(ctx, vlanGroup.HasTags(), vlanGroup.GetTags(), data.Tags)

	// Handle custom fields using filtered-to-owned helper (preserves state pattern)
	data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, data.CustomFields, vlanGroup.GetCustomFields(), diags)
}
