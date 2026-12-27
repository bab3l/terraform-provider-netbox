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
	"github.com/bab3l/terraform-provider-netbox/internal/scope"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// Ensure provider defined types fully satisfy framework interfaces.
var (
	_ resource.Resource                = &PrefixResource{}
	_ resource.ResourceWithConfigure   = &PrefixResource{}
	_ resource.ResourceWithImportState = &PrefixResource{}
	_ resource.ResourceWithIdentity    = &PrefixResource{}
	_ resource.ResourceWithModifyPlan  = &PrefixResource{}
)

// NewPrefixResource returns a new Prefix resource.
func NewPrefixResource() resource.Resource {
	return &PrefixResource{}
}

// PrefixResource defines the resource implementation.
type PrefixResource struct {
	ownedResource
	// create sends the request that creates the prefix. If nil, that is a POST to
	// the collection of prefixes; the resource that allocates prefixes sets another.
	create func(context.Context, netbox.WritablePrefixRequest) (*netbox.Prefix, *http.Response, error)
}

// PrefixResourceModel describes the resource data model.
type PrefixResourceModel struct {
	scope.Model // site, scope_type, scope_id

	ID           types.String `tfsdk:"id"`
	Prefix       types.String `tfsdk:"prefix"`
	VRF          types.String `tfsdk:"vrf"`
	Tenant       types.String `tfsdk:"tenant"`
	VLAN         types.String `tfsdk:"vlan"`
	Status       types.String `tfsdk:"status"`
	Role         types.String `tfsdk:"role"`
	IsPool       types.Bool   `tfsdk:"is_pool"`
	MarkUtilized types.Bool   `tfsdk:"mark_utilized"`
	Description  types.String `tfsdk:"description"`
	Comments     types.String `tfsdk:"comments"`
	Tags         types.Set    `tfsdk:"tags"`
	CustomFields types.Set    `tfsdk:"custom_fields"`
	OwnerModel
}

// Metadata returns the resource type name.
func (r *PrefixResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_prefix"
}

// Schema defines the schema for the resource.
func (r *PrefixResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a prefix in Netbox. A prefix represents an IP address space (CIDR).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The unique numeric ID of the prefix.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"prefix": nbschema.PrefixAttribute("The IP prefix in CIDR notation (e.g., 192.168.1.0/24)."),
			"vrf":    nbschema.ReferenceAttributeWithDiffSuppress("VRF", "ID or name of the VRF this prefix is assigned to."),
			"tenant": nbschema.ReferenceAttributeWithDiffSuppress("tenant", "ID or slug of the tenant this prefix is assigned to."),
			"vlan":   nbschema.ReferenceAttributeWithDiffSuppress("VLAN", "ID or VID of the VLAN this prefix is assigned to."),
			"status": schema.StringAttribute{
				MarkdownDescription: "The status of the prefix. Valid values are: " + choices.ExtensibleList(netbox.AllowedPrefixStatusValueEnumValues) + ". Defaults to `active`.",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("active"),
			},
			"role": schema.StringAttribute{
				MarkdownDescription: "The name or ID of the role for this prefix.",
				Optional:            true,
			},
			"is_pool": schema.BoolAttribute{
				MarkdownDescription: "If true, all IP addresses within this prefix are considered usable. Defaults to false.",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
			},
			"mark_utilized": schema.BoolAttribute{
				MarkdownDescription: "If true, treat the prefix as fully utilized. Defaults to false.",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
			},
		},
	}

	maps.Copy(resp.Schema.Attributes, scope.ResourceAttributes("prefix"))

	// Add common descriptive attributes (description, comments)
	maps.Copy(resp.Schema.Attributes, nbschema.CommonDescriptiveAttributes("prefix"))

	// Add common metadata attributes (tags, custom_fields)
	resp.Schema.Attributes["tags"] = nbschema.TagsSlugAttribute()
	resp.Schema.Attributes["owner"] = ownerAttribute()
	resp.Schema.Attributes["custom_fields"] = nbschema.CustomFieldsAttribute()
}

func (r *PrefixResource) IdentitySchema(ctx context.Context, req resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = nbschema.ImportIdentityWithCustomFieldsSchema()
}

// Configure adds the provider configured client to the resource.
func (r *PrefixResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// ModifyPlan plans the scope attributes that the configuration leaves out.
func (r *PrefixResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	r.requireOwner(ctx, req, resp)
	scope.ModifyPlan(ctx, req, resp)
}

// Create creates the resource and sets the initial Terraform state.
func (r *PrefixResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data PrefixResourceModel

	// Read Terraform plan data into the model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Create the prefix request
	prefixRequest := netbox.NewWritablePrefixRequest(data.Prefix.ValueString())

	// Set optional fields (pass nil state since this is Create)
	r.setOptionalFields(ctx, prefixRequest, &data, nil, &resp.Diagnostics)
	data.setOwner(ctx, r.client, &prefixRequest.Owner, types.StringNull(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Debug(ctx, "Creating prefix", map[string]interface{}{
		"prefix": data.Prefix.ValueString(),
	})

	// Create the prefix
	create := r.create
	if create == nil {
		create = func(ctx context.Context, request netbox.WritablePrefixRequest) (*netbox.Prefix, *http.Response, error) {
			return r.client.IpamAPI.IpamPrefixesCreate(ctx).WritablePrefixRequest(request).Execute()
		}
	}
	prefix, httpResp, err := create(ctx, *prefixRequest)
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating prefix",
			utils.FormatAPIError("create prefix", err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "create prefix", httpResp, http.StatusCreated) {
		return
	}

	// Map response to model
	r.mapPrefixToState(ctx, prefix, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Created prefix", map[string]interface{}{
		"id":     data.ID.ValueString(),
		"prefix": data.Prefix.ValueString(),
	})

	// Save data into Terraform state
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(data.ID.ValueString()), data.CustomFields, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	data.ownerApplied(ctx, prefix.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Read refreshes the Terraform state with the latest data.
func (r *PrefixResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data PrefixResourceModel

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
	tflog.Debug(ctx, "Reading prefix", map[string]interface{}{
		"id": id,
	})

	// Get the prefix from Netbox
	prefix, httpResp, err := r.client.IpamAPI.IpamPrefixesRetrieve(ctx, id).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, func() { utils.RemoveMissingResource(ctx, req, resp) }) {
			return
		}
		resp.Diagnostics.AddError(
			"Error reading prefix",
			utils.FormatAPIError(fmt.Sprintf("read prefix ID %d", id), err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "read prefix", httpResp, http.StatusOK) {
		return
	}

	// Preserve original custom_fields value from state if null or empty
	// This prevents drift when config doesn't declare custom_fields
	originalCustomFields := data.CustomFields

	// Map response to model
	r.mapPrefixToState(ctx, prefix, &data, &resp.Diagnostics)

	// Restore null/empty custom_fields to prevent unwanted updates
	if originalCustomFields.IsNull() || (!originalCustomFields.IsUnknown() && len(originalCustomFields.Elements()) == 0) {
		data.CustomFields = originalCustomFields
	}
	tflog.Debug(ctx, "Read prefix", map[string]interface{}{
		"id":     data.ID.ValueString(),
		"prefix": data.Prefix.ValueString(),
	})

	// Save updated data into Terraform state
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(data.ID.ValueString()), data.CustomFields, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	data.ownerRead(ctx, prefix.Owner, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update updates the resource and sets the updated Terraform state on success.
func (r *PrefixResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan PrefixResourceModel
	var state PrefixResourceModel

	// Read Terraform plan data into the model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Parse the ID
	data := plan
	id, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Invalid ID",
			fmt.Sprintf("Unable to parse ID %q: %s", data.ID.ValueString(), err.Error()),
		)
		return
	}

	// Create the prefix request
	prefixRequest := netbox.NewWritablePrefixRequest(data.Prefix.ValueString())

	// Set optional fields (pass state for merge-aware custom fields)
	r.setOptionalFields(ctx, prefixRequest, &data, &state, &resp.Diagnostics)
	data.setOwner(ctx, r.client, &prefixRequest.Owner, state.Owner, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Debug(ctx, "Updating prefix", map[string]interface{}{
		"id":     id,
		"prefix": data.Prefix.ValueString(),
	})

	// Update the prefix
	prefix, httpResp, err := r.client.IpamAPI.IpamPrefixesUpdate(ctx, id).WritablePrefixRequest(*prefixRequest).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating prefix",
			utils.FormatAPIError(fmt.Sprintf("update prefix ID %d", id), err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "update prefix", httpResp, http.StatusOK) {
		return
	}

	// Map response to model
	r.mapPrefixToState(ctx, prefix, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Debug(ctx, "Updated prefix", map[string]interface{}{
		"id":     data.ID.ValueString(),
		"prefix": data.Prefix.ValueString(),
	})

	// Save updated data into Terraform state
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(data.ID.ValueString()), data.CustomFields, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	data.ownerApplied(ctx, prefix.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Delete deletes the resource and removes the Terraform state on success.
func (r *PrefixResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data PrefixResourceModel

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
	tflog.Debug(ctx, "Deleting prefix", map[string]interface{}{
		"id": id,
	})

	// Delete the prefix
	httpResp, err := r.client.IpamAPI.IpamPrefixesDestroy(ctx, id).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, nil) {
			// Resource already deleted
			return
		}
		resp.Diagnostics.AddError(
			"Error deleting prefix",
			utils.FormatAPIError(fmt.Sprintf("delete prefix ID %d", id), err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "delete prefix", httpResp, http.StatusNoContent) {
		return
	}
	tflog.Debug(ctx, "Deleted prefix", map[string]interface{}{
		"id": id,
	})
}

func (r *PrefixResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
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

		prefix, httpResp, err := r.client.IpamAPI.IpamPrefixesRetrieve(ctx, id).Execute()
		defer utils.CloseResponseBody(httpResp)
		if err != nil {
			resp.Diagnostics.AddError("Error importing prefix", utils.FormatAPIError(fmt.Sprintf("read prefix ID %d", id), err, httpResp))
			return
		}
		if !utils.ValidateStatusCode(&resp.Diagnostics, "import prefix", httpResp, http.StatusOK) {
			return
		}

		var data PrefixResourceModel
		if prefix.Vrf.IsSet() && prefix.Vrf.Get() != nil && prefix.Vrf.Get().Id != 0 {
			vrf := prefix.Vrf.Get()
			data.VRF = types.StringValue(fmt.Sprintf("%d", vrf.GetId()))
		}
		if prefix.Tenant.IsSet() && prefix.Tenant.Get() != nil && prefix.Tenant.Get().Id != 0 {
			tenant := prefix.Tenant.Get()
			data.Tenant = types.StringValue(fmt.Sprintf("%d", tenant.GetId()))
		}
		if prefix.Vlan.IsSet() && prefix.Vlan.Get() != nil && prefix.Vlan.Get().Id != 0 {
			vlan := prefix.Vlan.Get()
			data.VLAN = types.StringValue(fmt.Sprintf("%d", vlan.GetId()))
		}
		if prefix.Role.IsSet() && prefix.Role.Get() != nil && prefix.Role.Get().Id != 0 {
			role := prefix.Role.Get()
			data.Role = types.StringValue(fmt.Sprintf("%d", role.GetId()))
		}
		data.Tags = utils.PopulateTagsSlugFromAPI(ctx, len(prefix.Tags) > 0, prefix.Tags, data.Tags)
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

		r.mapPrefixToState(ctx, prefix, &data, &resp.Diagnostics)
		if resp.Diagnostics.HasError() {
			return
		}
		if parsed.HasCustomFields {
			data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, data.CustomFields, prefix.GetCustomFields(), &resp.Diagnostics)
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

	importObject(ctx, "prefix", func(ctx context.Context, id int64) (*netbox.Prefix, *http.Response, error) {
		return r.client.IpamAPI.IpamPrefixesRetrieve(ctx, id).Execute()
	}, req, resp)
}

// setOptionalFields sets optional fields on the prefix request from the resource model.
// state parameter: pass nil during Create, pass state during Update for merge-aware custom_fields.
func (r *PrefixResource) setOptionalFields(ctx context.Context, prefixRequest *netbox.WritablePrefixRequest, data *PrefixResourceModel, state *PrefixResourceModel, diags *diag.Diagnostics) {
	// Scope (or its deprecated alias, site)
	data.ApplyScope(ctx, r.client, prefixRequest, diags)
	if diags.HasError() {
		return
	}

	// VRF
	if utils.IsSet(data.VRF) {
		vrf, vrfDiags := netboxlookup.LookupVRF(ctx, r.client, data.VRF.ValueString())
		diags.Append(vrfDiags...)
		if diags.HasError() {
			return
		}
		prefixRequest.Vrf = *netbox.NewNullableInt64(vrf)
	} else if data.VRF.IsNull() {
		prefixRequest.SetVrfNil()
	}

	// Tenant
	if utils.IsSet(data.Tenant) {
		tenant, tenantDiags := netboxlookup.LookupTenant(ctx, r.client, data.Tenant.ValueString())
		diags.Append(tenantDiags...)
		if diags.HasError() {
			return
		}
		prefixRequest.Tenant = *netbox.NewNullableInt64(tenant)
	} else if data.Tenant.IsNull() {
		prefixRequest.SetTenantNil()
	}

	// VLAN
	if utils.IsSet(data.VLAN) {
		vlan, vlanDiags := netboxlookup.LookupVLAN(ctx, r.client, data.VLAN.ValueString())
		diags.Append(vlanDiags...)
		if diags.HasError() {
			return
		}
		prefixRequest.Vlan = *netbox.NewNullableInt64(vlan)
	} else if data.VLAN.IsNull() {
		prefixRequest.SetVlanNil()
	}

	// Status
	if utils.IsSet(data.Status) {
		status := netbox.PrefixStatusValue(data.Status.ValueString())
		prefixRequest.Status = &status
	}

	// Role
	if utils.IsSet(data.Role) {
		role, roleDiags := netboxlookup.LookupRole(ctx, r.client, data.Role.ValueString())
		diags.Append(roleDiags...)
		if diags.HasError() {
			return
		}
		prefixRequest.Role = *netbox.NewNullableInt64(role)
	} else if data.Role.IsNull() {
		prefixRequest.SetRoleNil()
	}

	// IsPool
	if utils.IsSet(data.IsPool) {
		isPool := data.IsPool.ValueBool()
		prefixRequest.IsPool = &isPool
	}

	// MarkUtilized
	if utils.IsSet(data.MarkUtilized) {
		markUtilized := data.MarkUtilized.ValueBool()
		prefixRequest.MarkUtilized = &markUtilized
	}

	// Description
	if !data.Description.IsNull() && !data.Description.IsUnknown() {
		desc := data.Description.ValueString()
		prefixRequest.Description = &desc
	} else if data.Description.IsNull() {
		prefixRequest.SetDescription("")
	}

	// Comments
	if !data.Comments.IsNull() && !data.Comments.IsUnknown() {
		comments := data.Comments.ValueString()
		prefixRequest.Comments = &comments
	} else if data.Comments.IsNull() {
		prefixRequest.SetComments("")
	}

	// Handle tags
	utils.ApplyTagsFromSlugs(ctx, r.client, prefixRequest, data.Tags, diags)
	if diags.HasError() {
		return
	}

	// Handle custom fields with merge-aware logic
	if state != nil {
		// Update: merge plan custom fields with existing state custom fields
		utils.ApplyCustomFieldsWithMerge(ctx, prefixRequest, data.CustomFields, state.CustomFields, diags)
	} else {
		// Create: apply plan custom fields directly
		utils.ApplyCustomFields(ctx, prefixRequest, data.CustomFields, diags)
	}

	if diags.HasError() {
		return
	}
}

// mapPrefixToState maps a Netbox Prefix to the Terraform state model.
func (r *PrefixResource) mapPrefixToState(ctx context.Context, prefix *netbox.Prefix, data *PrefixResourceModel, diags *diag.Diagnostics) {
	data.ID = types.StringValue(fmt.Sprintf("%d", prefix.Id))

	// Prefix: preserve user formatting (especially for IPv6) when semantically equivalent.
	apiPrefix := prefix.Prefix
	if !data.Prefix.IsNull() && !data.Prefix.IsUnknown() {
		current := data.Prefix.ValueString()
		if utils.NormalizeIPAddress(current) == utils.NormalizeIPAddress(apiPrefix) {
			data.Prefix = types.StringValue(current)
		} else {
			data.Prefix = types.StringValue(apiPrefix)
		}
	} else {
		data.Prefix = types.StringValue(apiPrefix)
	}

	// Scope (and its deprecated alias, site)
	data.ReadScope(prefix)

	// VRF
	if prefix.Vrf.IsSet() && prefix.Vrf.Get() != nil {
		vrfObj := prefix.Vrf.Get()
		data.VRF = utils.UpdateReferenceAttribute(data.VRF, vrfObj.Name, "", vrfObj.Id)
	} else {
		data.VRF = types.StringNull()
	}

	// Tenant
	if prefix.Tenant.IsSet() && prefix.Tenant.Get() != nil {
		tenantObj := prefix.Tenant.Get()
		data.Tenant = utils.UpdateReferenceAttribute(data.Tenant, tenantObj.Name, tenantObj.Slug, tenantObj.Id)
	} else {
		data.Tenant = types.StringNull()
	}

	// VLAN
	if prefix.Vlan.IsSet() && prefix.Vlan.Get() != nil {
		vlanObj := prefix.Vlan.Get()
		data.VLAN = utils.UpdateReferenceAttribute(data.VLAN, vlanObj.Name, "", vlanObj.Id)
	} else {
		data.VLAN = types.StringNull()
	}

	// Status
	if prefix.Status != nil {
		data.Status = types.StringValue(string(prefix.Status.GetValue()))
	} else {
		data.Status = types.StringNull()
	}

	// Role
	if prefix.Role.IsSet() && prefix.Role.Get() != nil {
		roleObj := prefix.Role.Get()
		data.Role = utils.UpdateReferenceAttribute(data.Role, roleObj.Name, roleObj.Slug, roleObj.Id)
	} else {
		data.Role = types.StringNull()
	}

	// IsPool
	if prefix.IsPool != nil {
		data.IsPool = types.BoolValue(*prefix.IsPool)
	} else {
		data.IsPool = types.BoolNull()
	}

	// MarkUtilized
	if prefix.MarkUtilized != nil {
		data.MarkUtilized = types.BoolValue(*prefix.MarkUtilized)
	} else {
		data.MarkUtilized = types.BoolNull()
	}

	// Description
	if prefix.Description != nil && *prefix.Description != "" {
		data.Description = types.StringValue(*prefix.Description)
	} else {
		data.Description = types.StringNull()
	}

	// Comments
	if prefix.Comments != nil && *prefix.Comments != "" {
		data.Comments = types.StringValue(*prefix.Comments)
	} else {
		data.Comments = types.StringNull()
	}

	// Tags
	data.Tags = utils.PopulateTagsSlugFromAPI(ctx, len(prefix.Tags) > 0, prefix.Tags, data.Tags)

	// Custom fields - use filter-to-owned pattern
	data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, data.CustomFields, prefix.GetCustomFields(), diags)
}
