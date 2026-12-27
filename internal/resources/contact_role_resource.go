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
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

var (
	_ resource.Resource                = &ContactRoleResource{}
	_ resource.ResourceWithImportState = &ContactRoleResource{}
	_ resource.ResourceWithIdentity    = &ContactRoleResource{}
)

func NewContactRoleResource() resource.Resource {
	return &ContactRoleResource{}
}

type ContactRoleResource struct {
	ownedResource
}

// GetClient returns the API client for testing purposes.
func (r *ContactRoleResource) GetClient() *netbox.APIClient {
	return r.client
}

type ContactRoleResourceModel struct {
	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	Slug         types.String `tfsdk:"slug"`
	Description  types.String `tfsdk:"description"`
	Tags         types.Set    `tfsdk:"tags"`
	CustomFields types.Set    `tfsdk:"custom_fields"`
	OwnerModel
}

func (r *ContactRoleResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_contact_role"
}

func (r *ContactRoleResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a contact role in Netbox. Contact roles define the function or responsibility of a contact within an organization (e.g., Technical, Administrative, Billing).",
		Attributes: map[string]schema.Attribute{
			"id":            nbschema.IDAttribute("contact role"),
			"name":          nbschema.NameAttribute("contact role", 100),
			"slug":          nbschema.SlugAttribute("contact role"),
			"description":   nbschema.DescriptionAttribute("contact role"),
			"tags":          nbschema.TagsSlugAttribute(),
			"owner":         ownerAttribute(),
			"custom_fields": nbschema.CustomFieldsAttribute(),
		},
	}

	// Add description attribute
	maps.Copy(resp.Schema.Attributes, nbschema.DescriptionOnlyAttributes("contact role"))

	// Tags and custom fields are defined directly in the schema above.
}

func (r *ContactRoleResource) IdentitySchema(ctx context.Context, req resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = nbschema.ImportIdentityWithCustomFieldsSchema()
}

func (r *ContactRoleResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *ContactRoleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data ContactRoleResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Debug(ctx, "Creating contact role", map[string]interface{}{
		"name": data.Name.ValueString(),
		"slug": data.Slug.ValueString(),
	})

	// Build the request
	contactRoleRequest := netbox.ContactRoleRequest{
		Name: data.Name.ValueString(),
		Slug: data.Slug.ValueString(),
	}

	// Apply description
	utils.ApplyDescription(&contactRoleRequest, data.Description)

	// Store plan values for filter-to-owned pattern
	planTags := data.Tags
	planCustomFields := data.CustomFields

	// Handle tags and custom_fields
	utils.ApplyTagsFromSlugs(ctx, r.client, &contactRoleRequest, data.Tags, &resp.Diagnostics)
	data.setOwner(ctx, r.client, &contactRoleRequest.Owner, types.StringNull(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	utils.ApplyCustomFields(ctx, &contactRoleRequest, data.CustomFields, &resp.Diagnostics)

	// Create via API
	contactRole, httpResp, err := r.client.TenancyAPI.TenancyContactRolesCreate(ctx).ContactRoleRequest(contactRoleRequest).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		handler := utils.CreateErrorHandler{
			ResourceType: "netbox_contact_role",
			ResourceName: "this.contact_role",
			SlugValue:    data.Slug.ValueString(),
			LookupFunc: func(lookupCtx context.Context, slug string) (string, error) {
				list, _, lookupErr := r.client.TenancyAPI.TenancyContactRolesList(lookupCtx).Slug([]string{slug}).Execute()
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
	if !utils.ValidateStatusCode(&resp.Diagnostics, "create contact role", httpResp, http.StatusCreated) {
		return
	}
	r.mapContactRoleToState(contactRole, &data)
	if resp.Diagnostics.HasError() {
		return
	}

	// Apply filter-to-owned pattern
	data.Tags = utils.PopulateTagsSlugFilteredToOwned(ctx, contactRole.HasTags(), contactRole.GetTags(), planTags)
	data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, planCustomFields, contactRole.GetCustomFields(), &resp.Diagnostics)
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(data.ID.ValueString()), data.CustomFields, &resp.Diagnostics)

	tflog.Trace(ctx, "created a contact role resource")
	data.ownerApplied(ctx, contactRole.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *ContactRoleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data ContactRoleResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	contactRoleID := data.ID.ValueString()
	contactRoleIDInt := utils.ParseIDFromString(contactRoleID)
	if contactRoleIDInt == 0 {
		resp.Diagnostics.AddError("Invalid Contact Role ID", fmt.Sprintf("Contact Role ID must be a number, got: %s", contactRoleID))
		return
	}
	contactRole, httpResp, err := r.client.TenancyAPI.TenancyContactRolesRetrieve(ctx, contactRoleIDInt).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, func() { utils.RemoveMissingResource(ctx, req, resp) }) {
			return
		}
		resp.Diagnostics.AddError("Error reading contact role", utils.FormatAPIError(fmt.Sprintf("read contact role ID %s", contactRoleID), err, httpResp))
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "read contact role", httpResp, http.StatusOK) {
		return
	}
	// Store state values before mapping
	stateTags := data.Tags
	stateCustomFields := data.CustomFields
	r.mapContactRoleToState(contactRole, &data)
	if resp.Diagnostics.HasError() {
		return
	}
	// Apply filter-to-owned pattern
	data.Tags = utils.PopulateTagsSlugFilteredToOwned(ctx, contactRole.HasTags(), contactRole.GetTags(), stateTags)
	data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, stateCustomFields, contactRole.GetCustomFields(), &resp.Diagnostics)
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(data.ID.ValueString()), data.CustomFields, &resp.Diagnostics)
	data.ownerRead(ctx, contactRole.Owner, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *ContactRoleResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var state, plan ContactRoleResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	contactRoleID := plan.ID.ValueString()
	contactRoleIDInt := utils.ParseIDFromString(contactRoleID)
	if contactRoleIDInt == 0 {
		resp.Diagnostics.AddError("Invalid Contact Role ID", fmt.Sprintf("Contact Role ID must be a number, got: %s", contactRoleID))
		return
	}
	tflog.Debug(ctx, "Updating contact role", map[string]interface{}{
		"id":   contactRoleID,
		"name": plan.Name.ValueString(),
	})

	// Build the request
	contactRoleRequest := netbox.ContactRoleRequest{
		Name: plan.Name.ValueString(),
		Slug: plan.Slug.ValueString(),
	}

	// Apply description
	utils.ApplyDescription(&contactRoleRequest, plan.Description)

	// Handle tags and custom_fields with merge-aware helpers
	utils.ApplyTagsFromSlugs(ctx, r.client, &contactRoleRequest, plan.Tags, &resp.Diagnostics)
	plan.setOwner(ctx, r.client, &contactRoleRequest.Owner, state.Owner, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	utils.ApplyCustomFieldsWithMerge(ctx, &contactRoleRequest, plan.CustomFields, state.CustomFields, &resp.Diagnostics)

	// Update via API
	contactRole, httpResp, err := r.client.TenancyAPI.TenancyContactRolesUpdate(ctx, contactRoleIDInt).ContactRoleRequest(contactRoleRequest).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError("Error updating contact role", utils.FormatAPIError(fmt.Sprintf("update contact role ID %s", contactRoleID), err, httpResp))
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "update contact role", httpResp, http.StatusOK) {
		return
	}
	r.mapContactRoleToState(contactRole, &plan)
	if resp.Diagnostics.HasError() {
		return
	}
	// Apply filter-to-owned pattern
	plan.Tags = utils.PopulateTagsSlugFilteredToOwned(ctx, contactRole.HasTags(), contactRole.GetTags(), plan.Tags)
	plan.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, plan.CustomFields, contactRole.GetCustomFields(), &resp.Diagnostics)
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(plan.ID.ValueString()), plan.CustomFields, &resp.Diagnostics)
	plan.ownerApplied(ctx, contactRole.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ContactRoleResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data ContactRoleResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	contactRoleID := data.ID.ValueString()
	contactRoleIDInt := utils.ParseIDFromString(contactRoleID)
	if contactRoleIDInt == 0 {
		resp.Diagnostics.AddError("Invalid Contact Role ID", fmt.Sprintf("Contact Role ID must be a number, got: %s", contactRoleID))
		return
	}
	tflog.Debug(ctx, "Deleting contact role", map[string]interface{}{"id": contactRoleID})
	httpResp, err := r.client.TenancyAPI.TenancyContactRolesDestroy(ctx, contactRoleIDInt).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, func() {}) {
			return
		}
		resp.Diagnostics.AddError("Error deleting contact role", utils.FormatAPIError(fmt.Sprintf("delete contact role ID %s", contactRoleID), err, httpResp))
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "delete contact role", httpResp, http.StatusNoContent) {
		return
	}
	tflog.Trace(ctx, "deleted a contact role resource")
}

func (r *ContactRoleResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if parsed, ok := utils.ParseImportIdentityCustomFields(ctx, req.Identity, &resp.Diagnostics); ok {
		if resp.Diagnostics.HasError() {
			return
		}
		if parsed.ID == "" {
			resp.Diagnostics.AddError("Invalid import identity", "Identity id must be provided")
			return
		}

		contactRoleIDInt := utils.ParseIDFromString(parsed.ID)
		if contactRoleIDInt == 0 {
			resp.Diagnostics.AddError("Invalid Contact Role ID", fmt.Sprintf("Contact Role ID must be a number, got: %s", parsed.ID))
			return
		}

		contactRole, httpResp, err := r.client.TenancyAPI.TenancyContactRolesRetrieve(ctx, contactRoleIDInt).Execute()
		defer utils.CloseResponseBody(httpResp)
		if err != nil {
			resp.Diagnostics.AddError("Error importing contact role", utils.FormatAPIError(fmt.Sprintf("read contact role ID %s", parsed.ID), err, httpResp))
			return
		}
		if !utils.ValidateStatusCode(&resp.Diagnostics, "import contact role", httpResp, http.StatusOK) {
			return
		}

		var data ContactRoleResourceModel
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

		r.mapContactRoleToState(contactRole, &data)
		if resp.Diagnostics.HasError() {
			return
		}
		data.Tags = utils.PopulateTagsSlugFromAPI(ctx, contactRole.HasTags(), contactRole.GetTags(), data.Tags)

		if parsed.HasCustomFields {
			data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, data.CustomFields, contactRole.GetCustomFields(), &resp.Diagnostics)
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

	importObject(ctx, "contact role", func(ctx context.Context, id int64) (*netbox.ContactRole, *http.Response, error) {
		return r.client.TenancyAPI.TenancyContactRolesRetrieve(ctx, id).Execute()
	}, req, resp)
}

// mapContactRoleToState maps API response to Terraform state.
func (r *ContactRoleResource) mapContactRoleToState(contactRole *netbox.ContactRole, data *ContactRoleResourceModel) {
	data.ID = types.StringValue(fmt.Sprintf("%d", contactRole.GetId()))
	data.Name = types.StringValue(contactRole.GetName())
	data.Slug = types.StringValue(contactRole.GetSlug())
	data.Description = utils.StringFromAPI(contactRole.HasDescription(), contactRole.GetDescription, data.Description)

	// Tags and custom fields are now handled in Create/Read/Update methods using filter-to-owned pattern
}
