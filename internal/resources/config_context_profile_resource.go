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
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// Ensure provider defined types fully satisfy framework interfaces.
var (
	_ resource.Resource                = &ConfigContextProfileResource{}
	_ resource.ResourceWithConfigure   = &ConfigContextProfileResource{}
	_ resource.ResourceWithImportState = &ConfigContextProfileResource{}
	_ resource.ResourceWithModifyPlan  = &ConfigContextProfileResource{}
)

// NewConfigContextProfileResource returns a new config context profile resource.
func NewConfigContextProfileResource() resource.Resource {
	return &ConfigContextProfileResource{}
}

// ConfigContextProfileResource defines the resource implementation.
type ConfigContextProfileResource struct {
	ownedResource
}

// ConfigContextProfileResourceModel describes the resource data model.
type ConfigContextProfileResourceModel struct {
	ID          types.String `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	Schema      types.String `tfsdk:"schema"`
	Description types.String `tfsdk:"description"`
	Comments    types.String `tfsdk:"comments"`
	Tags        types.Set    `tfsdk:"tags"`
	OwnerModel
}

// Metadata returns the resource type name.
func (r *ConfigContextProfileResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_config_context_profile"
}

// Schema defines the schema for the resource.
func (r *ConfigContextProfileResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a config context profile in NetBox. A profile defines, with a JSON schema, what the data of the config contexts that use it must look like. Assign it with the `profile` attribute of `netbox_config_context`. Requires NetBox 4.4 or later.\n\nThis resource can't synchronize the schema from a data source. If that is set up in NetBox, read the profile with the data source `netbox_config_context_profile` instead of managing it here.",
		Attributes: map[string]schema.Attribute{
			"id":     nbschema.IDAttribute("config context profile"),
			"name":   nbschema.NameAttribute("config context profile", 100),
			"schema": profileSchemaAttribute("The JSON schema for the `data` of config contexts with this profile"),
		},
	}
	maps.Copy(resp.Schema.Attributes, nbschema.CommonDescriptiveAttributes("config context profile"))
	tags := nbschema.TagsSlugAttribute()
	tags.MarkdownDescription += " Requires NetBox 4.5 or later: the API of NetBox 4.4 doesn't save tags on config context profiles."
	resp.Schema.Attributes["tags"] = tags
	resp.Schema.Attributes["owner"] = ownerAttribute()
}

// Configure adds the provider configured client to the resource.
func (r *ConfigContextProfileResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// ModifyPlan refuses NetBox releases without config context profiles, and tags
// that the release wouldn't save.
func (r *ConfigContextProfileResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	r.requireOwner(ctx, req, resp)
	requireRelease(r.client, netboxversion.ConfigContextProfiles, "name", req, resp)
	if req.Plan.Raw.IsNull() || resp.Diagnostics.HasError() {
		return
	}
	var tags types.Set
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("tags"), &tags)...)
	if tags.IsUnknown() || len(tags.Elements()) > 0 {
		netboxversion.Require(r.client, netboxversion.ConfigContextProfileTags, path.Root("tags"), &resp.Diagnostics)
	}
}

// Create creates the resource and sets the initial Terraform state.
func (r *ConfigContextProfileResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data ConfigContextProfileResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	request := r.buildRequest(ctx, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Debug(ctx, "Creating config context profile", map[string]interface{}{"name": data.Name.ValueString()})
	data.setOwner(ctx, r.client, &request.Owner, types.StringNull(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	object, httpResp, err := utils.DecodeTagSlugs(r.client.ExtrasAPI.ExtrasConfigContextProfilesCreate(ctx).ConfigContextProfileRequest(*request).Execute())
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError("Error creating config context profile", utils.FormatAPIError("create config context profile", err, httpResp))
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "create config context profile", httpResp, http.StatusCreated) {
		return
	}
	r.mapToState(ctx, object, &data, &resp.Diagnostics)
	data.ownerApplied(ctx, object.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Read refreshes the Terraform state with the latest data.
func (r *ConfigContextProfileResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data ConfigContextProfileResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid ID", err.Error())
		return
	}
	object, httpResp, err := utils.DecodeTagSlugs(r.client.ExtrasAPI.ExtrasConfigContextProfilesRetrieve(ctx, id).Execute())
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, func() { utils.RemoveMissingResource(ctx, req, resp) }) {
			return
		}
		resp.Diagnostics.AddError("Error reading config context profile", utils.FormatAPIError(fmt.Sprintf("read config context profile ID %d", id), err, httpResp))
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "read config context profile", httpResp, http.StatusOK) {
		return
	}
	r.mapToState(ctx, object, &data, &resp.Diagnostics)
	data.ownerRead(ctx, object.Owner, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update updates the resource and sets the updated Terraform state on success.
func (r *ConfigContextProfileResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state ConfigContextProfileResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := utils.ParseID(plan.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid ID", err.Error())
		return
	}
	request := r.buildRequest(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.setOwner(ctx, r.client, &request.Owner, state.Owner, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Debug(ctx, "Updating config context profile", map[string]interface{}{"id": id, "name": plan.Name.ValueString()})
	patch := netbox.PatchedConfigContextProfileRequest{AdditionalProperties: profileUpdate(request, plan.Schema, &resp.Diagnostics)}
	if resp.Diagnostics.HasError() {
		return
	}
	object, httpResp, err := utils.DecodeTagSlugs(r.client.ExtrasAPI.ExtrasConfigContextProfilesPartialUpdate(ctx, id).PatchedConfigContextProfileRequest(patch).Execute())
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError("Error updating config context profile", utils.FormatAPIError(fmt.Sprintf("update config context profile ID %d", id), err, httpResp))
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "update config context profile", httpResp, http.StatusOK) {
		return
	}
	r.mapToState(ctx, object, &plan, &resp.Diagnostics)
	plan.ownerApplied(ctx, object.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete deletes the resource and removes the Terraform state on success.
func (r *ConfigContextProfileResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data ConfigContextProfileResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid ID", err.Error())
		return
	}
	tflog.Debug(ctx, "Deleting config context profile", map[string]interface{}{"id": id})
	httpResp, err := r.client.ExtrasAPI.ExtrasConfigContextProfilesDestroy(ctx, id).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, nil) {
			return
		}
		resp.Diagnostics.AddError("Error deleting config context profile", utils.FormatAPIError(fmt.Sprintf("delete config context profile ID %d", id), err, httpResp))
		return
	}
	utils.ValidateStatusCode(&resp.Diagnostics, "delete config context profile", httpResp, http.StatusNoContent)
}

// ImportState imports an existing config context profile by ID.
func (r *ConfigContextProfileResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importObject(ctx, "config context profile", func(ctx context.Context, id int64) (*netbox.ConfigContextProfile, *http.Response, error) {
		return utils.DecodeTagSlugs(r.client.ExtrasAPI.ExtrasConfigContextProfilesRetrieve(ctx, id).Execute())
	}, req, resp)
}

// buildRequest builds the request of Create or Update.
func (r *ConfigContextProfileResource) buildRequest(ctx context.Context, plan *ConfigContextProfileResourceModel, diags *diag.Diagnostics) *netbox.ConfigContextProfileRequest {
	request := netbox.NewConfigContextProfileRequest(plan.Name.ValueString())
	request.Schema = profileSchemaForAPI(plan.Schema, diags)
	utils.ApplyDescription(request, plan.Description)
	utils.ApplyComments(request, plan.Comments)
	utils.ApplyTagsFromSlugs(ctx, r.client, request, plan.Tags, diags)
	return request
}

// mapToState maps a config context profile from the API to the Terraform state model.
func (r *ConfigContextProfileResource) mapToState(ctx context.Context, object *netbox.ConfigContextProfile, data *ConfigContextProfileResourceModel, diags *diag.Diagnostics) {
	data.ID = types.StringValue(fmt.Sprintf("%d", object.GetId()))
	data.Name = types.StringValue(object.GetName())
	data.Schema = profileSchemaFromAPI(object.Schema, data.Schema, diags)
	data.Description = utils.StringFromAPI(object.HasDescription(), object.GetDescription, data.Description)
	data.Comments = utils.StringFromAPI(object.HasComments(), object.GetComments, data.Comments)
	data.Tags = utils.PopulateTagsSlugFilteredToOwned(ctx, object.HasTags(), object.GetTags(), data.Tags)
}
