package resources

import (
	"context"
	"fmt"
	"net/http"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	nbschema "github.com/bab3l/terraform-provider-netbox/internal/schema"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// Ensure provider defined types fully satisfy framework interfaces.
var (
	_ resource.Resource                = &OwnerGroupResource{}
	_ resource.ResourceWithConfigure   = &OwnerGroupResource{}
	_ resource.ResourceWithImportState = &OwnerGroupResource{}
	_ resource.ResourceWithModifyPlan  = &OwnerGroupResource{}
)

// NewOwnerGroupResource returns a new owner group resource.
func NewOwnerGroupResource() resource.Resource {
	return &OwnerGroupResource{}
}

// OwnerGroupResource defines the resource implementation.
type OwnerGroupResource struct {
	client *netbox.APIClient
}

// OwnerGroupResourceModel describes the resource data model.
type OwnerGroupResourceModel struct {
	ID          types.String `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	Description types.String `tfsdk:"description"`
}

// Metadata returns the resource type name.
func (r *OwnerGroupResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_owner_group"
}

// Schema defines the schema for the resource.
func (r *OwnerGroupResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages an owner group in NetBox. Owner groups organize owners (`netbox_owner`). NetBox doesn't delete a group that still has owners. Requires NetBox 4.5 or later.",
		Attributes: map[string]schema.Attribute{
			"id":          nbschema.IDAttribute("owner group"),
			"name":        nbschema.NameAttribute("owner group", 100),
			"description": nbschema.DescriptionAttribute("owner group"),
		},
	}
}

// Configure adds the provider configured client to the resource.
func (r *OwnerGroupResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// ModifyPlan refuses NetBox releases without owner groups.
func (r *OwnerGroupResource) ModifyPlan(_ context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	requireRelease(r.client, netboxversion.Owners, "name", req, resp)
}

// Create creates the resource and sets the initial Terraform state.
func (r *OwnerGroupResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data OwnerGroupResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Debug(ctx, "Creating owner group", map[string]interface{}{"name": data.Name.ValueString()})
	group, httpResp, err := r.client.UsersAPI.UsersOwnerGroupsCreate(ctx).OwnerGroupRequest(*r.buildRequest(&data)).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError("Error creating owner group", utils.FormatAPIError("create owner group", err, httpResp))
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "create owner group", httpResp, http.StatusCreated) {
		return
	}
	r.mapToState(group, &data)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Read refreshes the Terraform state with the latest data.
func (r *OwnerGroupResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data OwnerGroupResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid ID", err.Error())
		return
	}
	group, httpResp, err := r.client.UsersAPI.UsersOwnerGroupsRetrieve(ctx, id).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, func() { utils.RemoveMissingResource(ctx, req, resp) }) {
			return
		}
		resp.Diagnostics.AddError("Error reading owner group", utils.FormatAPIError(fmt.Sprintf("read owner group ID %d", id), err, httpResp))
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "read owner group", httpResp, http.StatusOK) {
		return
	}
	r.mapToState(group, &data)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update updates the resource and sets the updated Terraform state on success.
func (r *OwnerGroupResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data OwnerGroupResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid ID", err.Error())
		return
	}
	tflog.Debug(ctx, "Updating owner group", map[string]interface{}{"id": id, "name": data.Name.ValueString()})
	group, httpResp, err := r.client.UsersAPI.UsersOwnerGroupsUpdate(ctx, id).OwnerGroupRequest(*r.buildRequest(&data)).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError("Error updating owner group", utils.FormatAPIError(fmt.Sprintf("update owner group ID %d", id), err, httpResp))
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "update owner group", httpResp, http.StatusOK) {
		return
	}
	r.mapToState(group, &data)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Delete deletes the resource and removes the Terraform state on success.
func (r *OwnerGroupResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data OwnerGroupResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid ID", err.Error())
		return
	}
	tflog.Debug(ctx, "Deleting owner group", map[string]interface{}{"id": id})
	httpResp, err := r.client.UsersAPI.UsersOwnerGroupsDestroy(ctx, id).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, nil) {
			return
		}
		resp.Diagnostics.AddError("Error deleting owner group", utils.FormatAPIError(fmt.Sprintf("delete owner group ID %d", id), err, httpResp))
		return
	}
	utils.ValidateStatusCode(&resp.Diagnostics, "delete owner group", httpResp, http.StatusNoContent)
}

// ImportState imports an existing owner group by ID.
func (r *OwnerGroupResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	utils.ImportStatePassthroughIDWithValidation(ctx, req, resp, path.Root("id"), true)
}

func (r *OwnerGroupResource) buildRequest(plan *OwnerGroupResourceModel) *netbox.OwnerGroupRequest {
	request := netbox.NewOwnerGroupRequest(plan.Name.ValueString())
	utils.ApplyDescription(request, plan.Description)
	return request
}

func (r *OwnerGroupResource) mapToState(group *netbox.OwnerGroup, data *OwnerGroupResourceModel) {
	data.ID = types.StringValue(fmt.Sprintf("%d", group.GetId()))
	data.Name = types.StringValue(group.GetName())
	data.Description = utils.StringFromAPI(group.HasDescription(), group.GetDescription, data.Description)
}
