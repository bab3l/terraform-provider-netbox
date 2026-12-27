package resources

import (
	"context"
	"fmt"
	"maps"
	"net/http"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	nbschema "github.com/bab3l/terraform-provider-netbox/internal/schema"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// Ensure provider defined types fully satisfy framework interfaces.
var (
	_ resource.Resource                = &ModuleTypeProfileResource{}
	_ resource.ResourceWithConfigure   = &ModuleTypeProfileResource{}
	_ resource.ResourceWithImportState = &ModuleTypeProfileResource{}
	_ resource.ResourceWithIdentity    = &ModuleTypeProfileResource{}
	_ resource.ResourceWithModifyPlan  = &ModuleTypeProfileResource{}
)

// NewModuleTypeProfileResource returns a new module type profile resource.
func NewModuleTypeProfileResource() resource.Resource {
	return &ModuleTypeProfileResource{}
}

// ModuleTypeProfileResource defines the resource implementation.
type ModuleTypeProfileResource struct {
	ownedResource
}

// ModuleTypeProfileResourceModel describes the resource data model.
type ModuleTypeProfileResourceModel struct {
	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	Schema       types.String `tfsdk:"schema"`
	Description  types.String `tfsdk:"description"`
	Comments     types.String `tfsdk:"comments"`
	Tags         types.Set    `tfsdk:"tags"`
	CustomFields types.Set    `tfsdk:"custom_fields"`
	OwnerModel
}

// Metadata returns the resource type name.
func (r *ModuleTypeProfileResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_module_type_profile"
}

// Schema defines the schema for the resource.
func (r *ModuleTypeProfileResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a module type profile in NetBox. A profile defines, with a JSON schema, which attributes the module types that use it have, such as the number of cores of a CPU. Assign it with the `profile` attribute of `netbox_module_type`. Requires NetBox 4.3 or later.",
		Attributes: map[string]schema.Attribute{
			"id":     nbschema.IDAttribute("module type profile"),
			"name":   nbschema.NameAttribute("module type profile", 100),
			"schema": profileSchemaAttribute("The JSON schema of the `attributes` that module types with this profile can have"),
		},
	}
	maps.Copy(resp.Schema.Attributes, nbschema.CommonDescriptiveAttributes("module type profile"))
	resp.Schema.Attributes["tags"] = nbschema.TagsSlugAttribute()
	resp.Schema.Attributes["owner"] = ownerAttribute()
	resp.Schema.Attributes["custom_fields"] = nbschema.CustomFieldsAttribute()
}

// IdentitySchema defines the identity used for imports.
func (r *ModuleTypeProfileResource) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = nbschema.ImportIdentityWithCustomFieldsSchema()
}

// Configure adds the provider configured client to the resource.
func (r *ModuleTypeProfileResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// ModifyPlan refuses NetBox releases without module type profiles.
func (r *ModuleTypeProfileResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	r.requireOwner(ctx, req, resp)
	requireRelease(r.client, netboxversion.ModuleTypeProfiles, "name", req, resp)
}

// Create creates the resource and sets the initial Terraform state.
func (r *ModuleTypeProfileResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data ModuleTypeProfileResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	request := r.buildRequest(ctx, &data, &ModuleTypeProfileResourceModel{}, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Debug(ctx, "Creating module type profile", map[string]interface{}{"name": data.Name.ValueString()})
	data.setOwner(ctx, r.client, &request.Owner, types.StringNull(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	object, httpResp, err := r.client.DcimAPI.DcimModuleTypeProfilesCreate(ctx).ModuleTypeProfileRequest(*request).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError("Error creating module type profile", utils.FormatAPIError("create module type profile", err, httpResp))
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "create module type profile", httpResp, http.StatusCreated) {
		return
	}
	r.mapToState(ctx, object, &data, &resp.Diagnostics)
	utils.SetIdentityCustomFields(ctx, resp.Identity, data.ID, data.CustomFields, &resp.Diagnostics)
	data.ownerApplied(ctx, object.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Read refreshes the Terraform state with the latest data.
func (r *ModuleTypeProfileResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data ModuleTypeProfileResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid ID", err.Error())
		return
	}
	object, httpResp, err := r.client.DcimAPI.DcimModuleTypeProfilesRetrieve(ctx, id).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, func() { utils.RemoveMissingResource(ctx, req, resp) }) {
			return
		}
		resp.Diagnostics.AddError("Error reading module type profile", utils.FormatAPIError(fmt.Sprintf("read module type profile ID %d", id), err, httpResp))
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "read module type profile", httpResp, http.StatusOK) {
		return
	}
	r.mapToState(ctx, object, &data, &resp.Diagnostics)
	utils.SetIdentityCustomFields(ctx, resp.Identity, data.ID, data.CustomFields, &resp.Diagnostics)
	data.ownerRead(ctx, object.Owner, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update updates the resource and sets the updated Terraform state on success.
func (r *ModuleTypeProfileResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var state, plan ModuleTypeProfileResourceModel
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
	request := r.buildRequest(ctx, &plan, &state, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Debug(ctx, "Updating module type profile", map[string]interface{}{"id": id, "name": plan.Name.ValueString()})
	patch := netbox.PatchedModuleTypeProfileRequest{AdditionalProperties: profileUpdate(request, plan.Schema, &resp.Diagnostics)}
	if resp.Diagnostics.HasError() {
		return
	}
	plan.setOwner(ctx, r.client, &patch.Owner, state.Owner, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	object, httpResp, err := r.client.DcimAPI.DcimModuleTypeProfilesPartialUpdate(ctx, id).PatchedModuleTypeProfileRequest(patch).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError("Error updating module type profile", utils.FormatAPIError(fmt.Sprintf("update module type profile ID %d", id), err, httpResp))
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "update module type profile", httpResp, http.StatusOK) {
		return
	}
	r.mapToState(ctx, object, &plan, &resp.Diagnostics)
	utils.SetIdentityCustomFields(ctx, resp.Identity, plan.ID, plan.CustomFields, &resp.Diagnostics)
	plan.ownerApplied(ctx, object.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete deletes the resource and removes the Terraform state on success.
func (r *ModuleTypeProfileResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data ModuleTypeProfileResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid ID", err.Error())
		return
	}
	tflog.Debug(ctx, "Deleting module type profile", map[string]interface{}{"id": id})
	httpResp, err := r.client.DcimAPI.DcimModuleTypeProfilesDestroy(ctx, id).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, nil) {
			return
		}
		resp.Diagnostics.AddError("Error deleting module type profile", utils.FormatAPIError(fmt.Sprintf("delete module type profile ID %d", id), err, httpResp))
		return
	}
	utils.ValidateStatusCode(&resp.Diagnostics, "delete module type profile", httpResp, http.StatusNoContent)
}

// ImportState imports an existing module type profile by ID or identity.
func (r *ModuleTypeProfileResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importObject(ctx, "module type profile", func(ctx context.Context, id int64) (*netbox.ModuleTypeProfile, *http.Response, error) {
		return r.client.DcimAPI.DcimModuleTypeProfilesRetrieve(ctx, id).Execute()
	}, req, resp)
}

// buildRequest builds the request of Create, where the state is empty, or Update.
func (r *ModuleTypeProfileResource) buildRequest(ctx context.Context, plan, state *ModuleTypeProfileResourceModel, diags *diag.Diagnostics) *netbox.ModuleTypeProfileRequest {
	request := netbox.NewModuleTypeProfileRequest(plan.Name.ValueString())
	request.Schema = profileSchemaForAPI(plan.Schema, diags)
	utils.ApplyDescription(request, plan.Description)
	utils.ApplyComments(request, plan.Comments)
	utils.ApplyTagsFromSlugs(ctx, r.client, request, plan.Tags, diags)
	utils.ApplyCustomFieldsWithMerge(ctx, request, plan.CustomFields, state.CustomFields, diags)
	return request
}

// mapToState maps a module type profile from the API to the Terraform state model.
func (r *ModuleTypeProfileResource) mapToState(ctx context.Context, object *netbox.ModuleTypeProfile, data *ModuleTypeProfileResourceModel, diags *diag.Diagnostics) {
	data.ID = types.StringValue(fmt.Sprintf("%d", object.GetId()))
	data.Name = types.StringValue(object.GetName())
	data.Schema = profileSchemaFromAPI(object.Schema, data.Schema, diags)
	data.Description = utils.StringFromAPI(object.HasDescription(), object.GetDescription, data.Description)
	data.Comments = utils.StringFromAPI(object.HasComments(), object.GetComments, data.Comments)
	data.Tags = utils.PopulateTagsSlugFilteredToOwned(ctx, object.HasTags(), object.GetTags(), data.Tags)
	data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, data.CustomFields, object.GetCustomFields(), diags)
}
