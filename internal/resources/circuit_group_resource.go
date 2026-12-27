// Package resources contains Terraform resource implementations for the Netbox provider.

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
	_ resource.Resource                = &CircuitGroupResource{}
	_ resource.ResourceWithConfigure   = &CircuitGroupResource{}
	_ resource.ResourceWithImportState = &CircuitGroupResource{}
	_ resource.ResourceWithIdentity    = &CircuitGroupResource{}
)

// NewCircuitGroupResource returns a new circuit group resource.
func NewCircuitGroupResource() resource.Resource {
	return &CircuitGroupResource{}
}

// CircuitGroupResource defines the circuit group resource implementation.
type CircuitGroupResource struct {
	ownedResource
}

// CircuitGroupResourceModel describes the circuit group resource data model.
type CircuitGroupResourceModel struct {
	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	Slug         types.String `tfsdk:"slug"`
	Description  types.String `tfsdk:"description"`
	Tenant       types.String `tfsdk:"tenant"`
	TenantID     types.String `tfsdk:"tenant_id"`
	Tags         types.Set    `tfsdk:"tags"`
	CustomFields types.Set    `tfsdk:"custom_fields"`
	OwnerModel
}

// Metadata returns the resource type name.
func (r *CircuitGroupResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_circuit_group"
}

// Schema defines the schema for the resource.
func (r *CircuitGroupResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a circuit group in Netbox. Circuit groups allow you to organize related circuits together for management and reporting purposes.",
		Attributes: map[string]schema.Attribute{
			"id":     nbschema.IDAttribute("circuit group"),
			"name":   nbschema.NameAttribute("circuit group", 100),
			"slug":   nbschema.SlugAttribute("circuit group"),
			"tenant": nbschema.ReferenceAttributeWithDiffSuppress("tenant", "ID or slug of the tenant."),
			"tenant_id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The numeric ID of the tenant.",
			},
		},
	}

	// Add description attribute
	maps.Copy(resp.Schema.Attributes, nbschema.DescriptionOnlyAttributes("circuit group"))

	// Add metadata attributes (slug list tags, custom_fields)
	resp.Schema.Attributes["tags"] = nbschema.TagsSlugAttribute()
	resp.Schema.Attributes["owner"] = ownerAttribute()
	resp.Schema.Attributes["custom_fields"] = nbschema.CustomFieldsAttribute()
}

func (r *CircuitGroupResource) IdentitySchema(ctx context.Context, req resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = nbschema.ImportIdentityWithCustomFieldsSchema()
}

// Configure adds the provider configured client to the resource.
func (r *CircuitGroupResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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
func (r *CircuitGroupResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data CircuitGroupResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Build the API request
	groupRequest := netbox.NewCircuitGroupRequest(
		data.Name.ValueString(),
		data.Slug.ValueString(),
	)

	// Set optional fields
	utils.ApplyDescription(groupRequest, data.Description)

	// Handle tenant
	if !data.Tenant.IsNull() && data.Tenant.ValueString() != "" {
		tenant, tenantDiags := netboxlookup.LookupTenant(ctx, r.client, data.Tenant.ValueString())
		resp.Diagnostics.Append(tenantDiags...)
		if resp.Diagnostics.HasError() {
			return
		}
		groupRequest.Tenant = *netbox.NewNullableInt64(tenant)
	}

	utils.ApplyTagsFromSlugs(ctx, r.client, groupRequest, data.Tags, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	utils.ApplyCustomFields(ctx, groupRequest, data.CustomFields, &resp.Diagnostics)
	data.setOwner(ctx, r.client, &groupRequest.Owner, types.StringNull(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Handle tenant
	group, httpResp, err := r.client.CircuitsAPI.CircuitsCircuitGroupsCreate(ctx).CircuitGroupRequest(*groupRequest).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating circuit group",
			utils.FormatAPIError("create circuit group", err, httpResp),
		)
		return
	}

	// Map response to state
	r.mapResponseToState(ctx, group, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Trace(ctx, "Created circuit group resource", map[string]interface{}{
		"id": data.ID.ValueString(),
	})
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(data.ID.ValueString()), data.CustomFields, &resp.Diagnostics)
	data.ownerApplied(ctx, group.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Read refreshes the Terraform state with the latest data.
func (r *CircuitGroupResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data CircuitGroupResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Parse ID
	idInt, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Invalid ID format",
			fmt.Sprintf("Could not parse circuit group ID '%s': %s", data.ID.ValueString(), err.Error()),
		)
		return
	}

	// Read from API
	group, httpResp, err := r.client.CircuitsAPI.CircuitsCircuitGroupsRetrieve(ctx, idInt).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, func() { utils.RemoveMissingResource(ctx, req, resp) }) {
			return
		}
		resp.Diagnostics.AddError(
			"Error reading circuit group",
			utils.FormatAPIError("read circuit group", err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "read circuit group", httpResp, http.StatusOK) {
		return
	}

	// Map response to state
	r.mapResponseToState(ctx, group, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(data.ID.ValueString()), data.CustomFields, &resp.Diagnostics)
	data.ownerRead(ctx, group.Owner, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update updates the resource and sets the updated Terraform state on success.
func (r *CircuitGroupResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var state, data CircuitGroupResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Parse ID
	idInt, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Invalid ID format",
			fmt.Sprintf("Could not parse circuit group ID '%s': %s", data.ID.ValueString(), err.Error()),
		)
		return
	}

	// Build the API request
	groupRequest := netbox.NewCircuitGroupRequest(
		data.Name.ValueString(),
		data.Slug.ValueString(),
	)

	// Set optional fields
	if !data.Description.IsNull() && data.Description.ValueString() != "" {
		groupRequest.Description = netbox.PtrString(data.Description.ValueString())
	} else {
		groupRequest.Description = netbox.PtrString("")
	}

	// Handle tenant
	if !data.Tenant.IsNull() && data.Tenant.ValueString() != "" {
		tenant, tenantDiags := netboxlookup.LookupTenant(ctx, r.client, data.Tenant.ValueString())
		resp.Diagnostics.Append(tenantDiags...)
		if resp.Diagnostics.HasError() {
			return
		}
		groupRequest.Tenant = *netbox.NewNullableInt64(tenant)
	} else if data.Tenant.IsNull() {
		groupRequest.SetTenantNil()
	}

	// Apply tags with conditional logic (use plan if set, otherwise state)
	if !data.Tags.IsNull() && !data.Tags.IsUnknown() {
		utils.ApplyTagsFromSlugs(ctx, r.client, groupRequest, data.Tags, &resp.Diagnostics)
	} else if !state.Tags.IsNull() && !state.Tags.IsUnknown() {
		utils.ApplyTagsFromSlugs(ctx, r.client, groupRequest, state.Tags, &resp.Diagnostics)
	}

	// Handle custom fields with merge-aware logic
	utils.ApplyCustomFieldsWithMerge(ctx, groupRequest, data.CustomFields, state.CustomFields, &resp.Diagnostics)

	data.setOwner(ctx, r.client, &groupRequest.Owner, state.Owner, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Updating circuit group", map[string]interface{}{
		"id":   idInt,
		"name": data.Name.ValueString(),
	})

	// Call the API
	group, httpResp, err := r.client.CircuitsAPI.CircuitsCircuitGroupsUpdate(ctx, idInt).CircuitGroupRequest(*groupRequest).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating circuit group",
			utils.FormatAPIError("update circuit group", err, httpResp),
		)
		return
	}

	// Map response to state
	r.mapResponseToState(ctx, group, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(data.ID.ValueString()), data.CustomFields, &resp.Diagnostics)
	data.ownerApplied(ctx, group.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Delete deletes the resource and removes the Terraform state on success.
func (r *CircuitGroupResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data CircuitGroupResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Parse ID
	idInt, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Invalid ID format",
			fmt.Sprintf("Could not parse circuit group ID '%s': %s", data.ID.ValueString(), err.Error()),
		)
		return
	}
	tflog.Debug(ctx, "Deleting circuit group", map[string]interface{}{
		"id": idInt,
	})

	// Call the API
	httpResp, err := r.client.CircuitsAPI.CircuitsCircuitGroupsDestroy(ctx, idInt).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, nil) {
			return
		}
		resp.Diagnostics.AddError(
			"Error deleting circuit group",
			utils.FormatAPIError("delete circuit group", err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "delete circuit group", httpResp, http.StatusNoContent) {
		return
	}
}

// ImportState imports the resource state from an existing Netbox object.
func (r *CircuitGroupResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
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
			resp.Diagnostics.AddError(
				"Invalid circuit group ID",
				fmt.Sprintf("Circuit group ID must be a number, got: %s", parsed.ID),
			)
			return
		}

		group, httpResp, err := r.client.CircuitsAPI.CircuitsCircuitGroupsRetrieve(ctx, id).Execute()
		defer utils.CloseResponseBody(httpResp)
		if err != nil {
			resp.Diagnostics.AddError(
				"Error importing circuit group",
				utils.FormatAPIError("read circuit group", err, httpResp),
			)
			return
		}

		var data CircuitGroupResourceModel
		data.Tags = utils.PopulateTagsSlugFromAPI(ctx, group.HasTags(), group.GetTags(), data.Tags)
		if group.HasTenant() && group.Tenant.IsSet() && group.Tenant.Get() != nil {
			tenant := group.Tenant.Get()
			data.Tenant = types.StringValue(fmt.Sprintf("%d", tenant.GetId()))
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

		r.mapResponseToState(ctx, group, &data, &resp.Diagnostics)
		if resp.Diagnostics.HasError() {
			return
		}
		if parsed.HasCustomFields {
			data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, data.CustomFields, group.GetCustomFields(), &resp.Diagnostics)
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

	importObject(ctx, "circuit group", func(ctx context.Context, id int64) (*netbox.CircuitGroup, *http.Response, error) {
		return r.client.CircuitsAPI.CircuitsCircuitGroupsRetrieve(ctx, id).Execute()
	}, req, resp)
}

// mapResponseToState maps a CircuitGroup API response to the Terraform state model.
func (r *CircuitGroupResource) mapResponseToState(ctx context.Context, group *netbox.CircuitGroup, data *CircuitGroupResourceModel, diags *diag.Diagnostics) {
	data.ID = types.StringValue(fmt.Sprintf("%d", group.GetId()))
	data.Name = types.StringValue(group.GetName())

	data.Slug = types.StringValue(group.GetSlug())

	// Description
	if group.HasDescription() && group.GetDescription() != "" {
		data.Description = types.StringValue(group.GetDescription())
	} else {
		data.Description = types.StringNull()
	}

	// Tenant
	if group.HasTenant() && group.Tenant.IsSet() && group.Tenant.Get() != nil {
		tenant := group.Tenant.Get()
		data.TenantID = types.StringValue(fmt.Sprintf("%d", tenant.GetId()))
		data.Tenant = utils.UpdateReferenceAttribute(data.Tenant, tenant.GetName(), tenant.GetSlug(), tenant.GetId())
	} else {
		data.Tenant = types.StringNull()
		data.TenantID = types.StringNull()
	}

	// Tags (slug list)
	data.Tags = utils.PopulateTagsSlugFilteredToOwned(ctx, group.HasTags(), group.GetTags(), data.Tags)
	if diags.HasError() {
		return
	}

	if group.HasCustomFields() {
		data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, data.CustomFields, group.GetCustomFields(), diags)
	}
}
