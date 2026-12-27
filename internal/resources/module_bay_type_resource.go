package resources

import (
	"context"
	"fmt"
	"maps"
	"net/http"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxlookup"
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
	_ resource.Resource                = &ModuleBayTypeResource{}
	_ resource.ResourceWithConfigure   = &ModuleBayTypeResource{}
	_ resource.ResourceWithImportState = &ModuleBayTypeResource{}
	_ resource.ResourceWithIdentity    = &ModuleBayTypeResource{}
	_ resource.ResourceWithModifyPlan  = &ModuleBayTypeResource{}
)

// NewModuleBayTypeResource returns a new module bay type resource.
func NewModuleBayTypeResource() resource.Resource {
	return &ModuleBayTypeResource{}
}

// ModuleBayTypeResource defines the resource implementation.
type ModuleBayTypeResource struct {
	client *netbox.APIClient
}

// ModuleBayTypeResourceModel describes the resource data model.
type ModuleBayTypeResourceModel struct {
	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	Slug         types.String `tfsdk:"slug"`
	Manufacturer types.String `tfsdk:"manufacturer"`
	Color        types.String `tfsdk:"color"`
	Description  types.String `tfsdk:"description"`
	Comments     types.String `tfsdk:"comments"`
	Tags         types.Set    `tfsdk:"tags"`
	CustomFields types.Set    `tfsdk:"custom_fields"`
	OwnerModel
}

// Metadata returns the resource type name.
func (r *ModuleBayTypeResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_module_bay_type"
}

// Schema defines the schema for the resource.
func (r *ModuleBayTypeResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a module bay type in NetBox. If both a module bay and a module type have module bay types, NetBox only accepts a module of that type in the bay when they have one in common. Assign them with the `module_bay_types` attribute of `netbox_module_bay`, `netbox_module_bay_template` and `netbox_module_type`. The name and the slug are unique within a manufacturer. Requires NetBox 4.7 or later.",
		Attributes: map[string]schema.Attribute{
			"id":           nbschema.IDAttribute("module bay type"),
			"name":         nbschema.NameAttribute("module bay type", 100),
			"slug":         nbschema.SlugAttribute("module bay type"),
			"manufacturer": nbschema.ReferenceAttributeWithDiffSuppress("manufacturer", "ID or slug of the manufacturer that defines this module bay type."),
			"color":        nbschema.ColorAttribute("module bay type"),
		},
	}
	maps.Copy(resp.Schema.Attributes, nbschema.CommonDescriptiveAttributes("module bay type"))
	resp.Schema.Attributes["tags"] = nbschema.TagsSlugAttribute()
	resp.Schema.Attributes["owner"] = ownerAttribute()
	resp.Schema.Attributes["custom_fields"] = nbschema.CustomFieldsAttribute()
}

// IdentitySchema defines the identity used for imports.
func (r *ModuleBayTypeResource) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = nbschema.ImportIdentityWithCustomFieldsSchema()
}

// Configure adds the provider configured client to the resource.
func (r *ModuleBayTypeResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// ModifyPlan refuses NetBox releases without module bay types.
func (r *ModuleBayTypeResource) ModifyPlan(_ context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	requireRelease(r.client, netboxversion.ModuleBayTypes, "name", req, resp)
}

// Create creates the resource and sets the initial Terraform state.
func (r *ModuleBayTypeResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data ModuleBayTypeResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	request := r.buildRequest(ctx, &data, &ModuleBayTypeResourceModel{}, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Debug(ctx, "Creating module bay type", map[string]interface{}{"name": data.Name.ValueString()})
	data.setOwner(ctx, r.client, &request.Owner, types.StringNull(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	object, httpResp, err := r.client.DcimAPI.DcimModuleBayTypesCreate(ctx).ModuleBayTypeRequest(*request).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError("Error creating module bay type", utils.FormatAPIError("create module bay type", err, httpResp))
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "create module bay type", httpResp, http.StatusCreated) {
		return
	}
	r.mapToState(ctx, object, &data, &resp.Diagnostics)
	utils.SetIdentityCustomFields(ctx, resp.Identity, data.ID, data.CustomFields, &resp.Diagnostics)
	data.ownerApplied(ctx, object.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Read refreshes the Terraform state with the latest data.
func (r *ModuleBayTypeResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data ModuleBayTypeResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid ID", err.Error())
		return
	}
	object, httpResp, err := r.client.DcimAPI.DcimModuleBayTypesRetrieve(ctx, id).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, func() { utils.RemoveMissingResource(ctx, req, resp) }) {
			return
		}
		resp.Diagnostics.AddError("Error reading module bay type", utils.FormatAPIError(fmt.Sprintf("read module bay type ID %d", id), err, httpResp))
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "read module bay type", httpResp, http.StatusOK) {
		return
	}
	r.mapToState(ctx, object, &data, &resp.Diagnostics)
	utils.SetIdentityCustomFields(ctx, resp.Identity, data.ID, data.CustomFields, &resp.Diagnostics)
	data.ownerRead(ctx, object.Owner, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update updates the resource and sets the updated Terraform state on success.
func (r *ModuleBayTypeResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var state, plan ModuleBayTypeResourceModel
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
	tflog.Debug(ctx, "Updating module bay type", map[string]interface{}{"id": id, "name": plan.Name.ValueString()})
	plan.setOwner(ctx, r.client, &request.Owner, state.Owner, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	object, httpResp, err := r.client.DcimAPI.DcimModuleBayTypesUpdate(ctx, id).ModuleBayTypeRequest(*request).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError("Error updating module bay type", utils.FormatAPIError(fmt.Sprintf("update module bay type ID %d", id), err, httpResp))
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "update module bay type", httpResp, http.StatusOK) {
		return
	}
	r.mapToState(ctx, object, &plan, &resp.Diagnostics)
	utils.SetIdentityCustomFields(ctx, resp.Identity, plan.ID, plan.CustomFields, &resp.Diagnostics)
	plan.ownerApplied(ctx, object.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete deletes the resource and removes the Terraform state on success.
func (r *ModuleBayTypeResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data ModuleBayTypeResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid ID", err.Error())
		return
	}
	tflog.Debug(ctx, "Deleting module bay type", map[string]interface{}{"id": id})
	httpResp, err := r.client.DcimAPI.DcimModuleBayTypesDestroy(ctx, id).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, nil) {
			return
		}
		resp.Diagnostics.AddError("Error deleting module bay type", utils.FormatAPIError(fmt.Sprintf("delete module bay type ID %d", id), err, httpResp))
		return
	}
	utils.ValidateStatusCode(&resp.Diagnostics, "delete module bay type", httpResp, http.StatusNoContent)
}

// ImportState imports an existing module bay type by ID or identity.
func (r *ModuleBayTypeResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importObject(ctx, "module bay type", func(ctx context.Context, id int64) (*netbox.ModuleBayType, *http.Response, error) {
		return r.client.DcimAPI.DcimModuleBayTypesRetrieve(ctx, id).Execute()
	}, req, resp)
}

// buildRequest builds the request of Create, where the state is empty, or Update.
func (r *ModuleBayTypeResource) buildRequest(ctx context.Context, plan, state *ModuleBayTypeResourceModel, diags *diag.Diagnostics) *netbox.ModuleBayTypeRequest {
	request := netbox.NewModuleBayTypeRequest(plan.Name.ValueString(), plan.Slug.ValueString())
	setReference(ctx, r.client, &request.Manufacturer, plan.Manufacturer, state.Manufacturer, netboxlookup.LookupManufacturer, diags)
	switch {
	case utils.IsSet(plan.Color):
		request.SetColor(plan.Color.ValueString())
	case !state.Color.IsNull():
		request.SetColor("")
	}
	utils.ApplyDescription(request, plan.Description)
	utils.ApplyComments(request, plan.Comments)
	utils.ApplyTagsFromSlugs(ctx, r.client, request, plan.Tags, diags)
	utils.ApplyCustomFieldsWithMerge(ctx, request, plan.CustomFields, state.CustomFields, diags)
	return request
}

// mapToState maps a module bay type from the API to the Terraform state model.
func (r *ModuleBayTypeResource) mapToState(ctx context.Context, object *netbox.ModuleBayType, data *ModuleBayTypeResourceModel, diags *diag.Diagnostics) {
	data.ID = types.StringValue(fmt.Sprintf("%d", object.GetId()))
	data.Name = types.StringValue(object.GetName())
	data.Slug = types.StringValue(object.GetSlug())
	manufacturer := object.Manufacturer.Get()
	data.Manufacturer = utils.UpdateOptionalReferenceAttribute(data.Manufacturer, manufacturer != nil, manufacturer.GetName(), manufacturer.GetSlug(), manufacturer.GetId())
	data.Color = utils.StringFromAPI(object.HasColor(), object.GetColor, data.Color)
	data.Description = utils.StringFromAPI(object.HasDescription(), object.GetDescription, data.Description)
	data.Comments = utils.StringFromAPI(object.HasComments(), object.GetComments, data.Comments)
	data.Tags = utils.PopulateTagsSlugFilteredToOwned(ctx, object.HasTags(), object.GetTags(), data.Tags)
	data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, data.CustomFields, object.GetCustomFields(), diags)
}
