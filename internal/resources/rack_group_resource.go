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
	_ resource.Resource                = &RackGroupResource{}
	_ resource.ResourceWithConfigure   = &RackGroupResource{}
	_ resource.ResourceWithImportState = &RackGroupResource{}
	_ resource.ResourceWithIdentity    = &RackGroupResource{}
	_ resource.ResourceWithModifyPlan  = &RackGroupResource{}
)

// NewRackGroupResource returns a new rack group resource.
func NewRackGroupResource() resource.Resource {
	return &RackGroupResource{}
}

// RackGroupResource defines the resource implementation.
type RackGroupResource struct {
	client *netbox.APIClient
}

// RackGroupResourceModel describes the resource data model.
type RackGroupResourceModel struct {
	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	Slug         types.String `tfsdk:"slug"`
	Description  types.String `tfsdk:"description"`
	Comments     types.String `tfsdk:"comments"`
	Tags         types.Set    `tfsdk:"tags"`
	CustomFields types.Set    `tfsdk:"custom_fields"`
	OwnerModel
}

// Metadata returns the resource type name.
func (r *RackGroupResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_rack_group"
}

// Schema defines the schema for the resource.
func (r *RackGroupResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a rack group in NetBox. Rack groups organize racks independently of their location; assign one with the `group` attribute of `netbox_rack`. Requires NetBox 4.6 or later.",
		Attributes: map[string]schema.Attribute{
			"id":   nbschema.IDAttribute("rack group"),
			"name": nbschema.NameAttribute("rack group", 100),
			"slug": nbschema.SlugAttribute("rack group"),
		},
	}
	maps.Copy(resp.Schema.Attributes, nbschema.CommonDescriptiveAttributes("rack group"))
	resp.Schema.Attributes["tags"] = nbschema.TagsSlugAttribute()
	resp.Schema.Attributes["owner"] = ownerAttribute()
	resp.Schema.Attributes["custom_fields"] = nbschema.CustomFieldsAttribute()
}

// IdentitySchema defines the identity used for imports.
func (r *RackGroupResource) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = nbschema.ImportIdentityWithCustomFieldsSchema()
}

// Configure adds the provider configured client to the resource.
func (r *RackGroupResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// ModifyPlan refuses NetBox releases without rack groups.
func (r *RackGroupResource) ModifyPlan(_ context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	requireRelease(r.client, netboxversion.RackGroups, "name", req, resp)
}

// Create creates the resource and sets the initial Terraform state.
func (r *RackGroupResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data RackGroupResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	request := r.buildRequest(ctx, &data, &RackGroupResourceModel{}, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Debug(ctx, "Creating rack group", map[string]interface{}{"name": data.Name.ValueString()})
	data.setOwner(ctx, r.client, &request.Owner, types.StringNull(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	object, httpResp, err := r.client.DcimAPI.DcimRackGroupsCreate(ctx).RackGroupRequest(*request).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError("Error creating rack group", utils.FormatAPIError("create rack group", err, httpResp))
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "create rack group", httpResp, http.StatusCreated) {
		return
	}
	r.mapToState(ctx, object, &data, &resp.Diagnostics)
	utils.SetIdentityCustomFields(ctx, resp.Identity, data.ID, data.CustomFields, &resp.Diagnostics)
	data.ownerApplied(ctx, object.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Read refreshes the Terraform state with the latest data.
func (r *RackGroupResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data RackGroupResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid ID", err.Error())
		return
	}
	object, httpResp, err := r.client.DcimAPI.DcimRackGroupsRetrieve(ctx, id).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, func() { utils.RemoveMissingResource(ctx, req, resp) }) {
			return
		}
		resp.Diagnostics.AddError("Error reading rack group", utils.FormatAPIError(fmt.Sprintf("read rack group ID %d", id), err, httpResp))
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "read rack group", httpResp, http.StatusOK) {
		return
	}
	r.mapToState(ctx, object, &data, &resp.Diagnostics)
	utils.SetIdentityCustomFields(ctx, resp.Identity, data.ID, data.CustomFields, &resp.Diagnostics)
	data.ownerRead(ctx, object.Owner, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update updates the resource and sets the updated Terraform state on success.
func (r *RackGroupResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var state, plan RackGroupResourceModel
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
	tflog.Debug(ctx, "Updating rack group", map[string]interface{}{"id": id, "name": plan.Name.ValueString()})
	plan.setOwner(ctx, r.client, &request.Owner, state.Owner, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	object, httpResp, err := r.client.DcimAPI.DcimRackGroupsUpdate(ctx, id).RackGroupRequest(*request).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError("Error updating rack group", utils.FormatAPIError(fmt.Sprintf("update rack group ID %d", id), err, httpResp))
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "update rack group", httpResp, http.StatusOK) {
		return
	}
	r.mapToState(ctx, object, &plan, &resp.Diagnostics)
	utils.SetIdentityCustomFields(ctx, resp.Identity, plan.ID, plan.CustomFields, &resp.Diagnostics)
	plan.ownerApplied(ctx, object.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete deletes the resource and removes the Terraform state on success.
func (r *RackGroupResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data RackGroupResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid ID", err.Error())
		return
	}
	tflog.Debug(ctx, "Deleting rack group", map[string]interface{}{"id": id})
	httpResp, err := r.client.DcimAPI.DcimRackGroupsDestroy(ctx, id).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, nil) {
			return
		}
		resp.Diagnostics.AddError("Error deleting rack group", utils.FormatAPIError(fmt.Sprintf("delete rack group ID %d", id), err, httpResp))
		return
	}
	utils.ValidateStatusCode(&resp.Diagnostics, "delete rack group", httpResp, http.StatusNoContent)
}

// ImportState imports an existing rack group by ID or identity.
func (r *RackGroupResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importObject(ctx, "rack group", func(ctx context.Context, id int64) (*netbox.RackGroup, *http.Response, error) {
		return r.client.DcimAPI.DcimRackGroupsRetrieve(ctx, id).Execute()
	}, req, resp)
}

// buildRequest builds the request of Create, where the state is empty, or Update.
func (r *RackGroupResource) buildRequest(ctx context.Context, plan, state *RackGroupResourceModel, diags *diag.Diagnostics) *netbox.RackGroupRequest {
	request := netbox.NewRackGroupRequest(plan.Name.ValueString(), plan.Slug.ValueString())
	utils.ApplyDescription(request, plan.Description)
	utils.ApplyComments(request, plan.Comments)
	utils.ApplyTagsFromSlugs(ctx, r.client, request, plan.Tags, diags)
	utils.ApplyCustomFieldsWithMerge(ctx, request, plan.CustomFields, state.CustomFields, diags)
	return request
}

// mapToState maps a rack group from the API to the Terraform state model.
func (r *RackGroupResource) mapToState(ctx context.Context, object *netbox.RackGroup, data *RackGroupResourceModel, diags *diag.Diagnostics) {
	data.ID = types.StringValue(fmt.Sprintf("%d", object.GetId()))
	data.Name = types.StringValue(object.GetName())
	data.Slug = types.StringValue(object.GetSlug())
	data.Description = utils.StringFromAPI(object.HasDescription(), object.GetDescription, data.Description)
	data.Comments = utils.StringFromAPI(object.HasComments(), object.GetComments, data.Comments)
	data.Tags = utils.PopulateTagsSlugFilteredToOwned(ctx, object.HasTags(), object.GetTags(), data.Tags)
	data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, data.CustomFields, object.GetCustomFields(), diags)
}
