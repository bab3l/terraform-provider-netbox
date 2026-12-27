package resources

import (
	"context"
	"fmt"
	"net/http"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxlookup"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	nbschema "github.com/bab3l/terraform-provider-netbox/internal/schema"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// Ensure provider defined types fully satisfy framework interfaces.
var (
	_ resource.Resource                = &OwnerResource{}
	_ resource.ResourceWithConfigure   = &OwnerResource{}
	_ resource.ResourceWithImportState = &OwnerResource{}
	_ resource.ResourceWithModifyPlan  = &OwnerResource{}
)

// NewOwnerResource returns a new owner resource.
func NewOwnerResource() resource.Resource {
	return &OwnerResource{}
}

// OwnerResource defines the resource implementation.
type OwnerResource struct {
	client *netbox.APIClient
}

// OwnerResourceModel describes the resource data model.
type OwnerResourceModel struct {
	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	Group        types.String `tfsdk:"group"`
	Description  types.String `tfsdk:"description"`
	UserIDs      types.Set    `tfsdk:"user_ids"`
	UserGroupIDs types.Set    `tfsdk:"user_group_ids"`
}

// Metadata returns the resource type name.
func (r *OwnerResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_owner"
}

// Schema defines the schema for the resource.
func (r *OwnerResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages an owner in NetBox. An owner is a set of users and user groups that is responsible for objects in NetBox. NetBox doesn't delete an owner that objects still refer to. Requires NetBox 4.5 or later.",
		Attributes: map[string]schema.Attribute{
			"id":          nbschema.IDAttribute("owner"),
			"name":        nbschema.NameAttribute("owner", 100),
			"group":       nbschema.ReferenceAttributeWithDiffSuppress("owner group", "ID or name of the owner group this owner belongs to."),
			"description": nbschema.DescriptionAttribute("owner"),
			"user_ids": schema.SetAttribute{
				MarkdownDescription: "The IDs of the users that are members of this owner.",
				Optional:            true,
				ElementType:         types.Int64Type,
			},
			"user_group_ids": schema.SetAttribute{
				MarkdownDescription: "The IDs of the user groups that are members of this owner.",
				Optional:            true,
				ElementType:         types.Int64Type,
			},
		},
	}
}

// Configure adds the provider configured client to the resource.
func (r *OwnerResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// ModifyPlan refuses NetBox releases without owners.
func (r *OwnerResource) ModifyPlan(_ context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	requireRelease(r.client, netboxversion.Owners, "name", req, resp)
}

// Create creates the resource and sets the initial Terraform state.
func (r *OwnerResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data OwnerResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	ownerRequest := r.buildRequest(ctx, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Debug(ctx, "Creating owner", map[string]interface{}{"name": data.Name.ValueString()})
	owner, httpResp, err := r.client.UsersAPI.UsersOwnersCreate(ctx).OwnerRequest(*ownerRequest).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError("Error creating owner", utils.FormatAPIError("create owner", err, httpResp))
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "create owner", httpResp, http.StatusCreated) {
		return
	}
	r.mapToState(owner, &data)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Read refreshes the Terraform state with the latest data.
func (r *OwnerResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data OwnerResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid ID", err.Error())
		return
	}
	owner, httpResp, err := r.client.UsersAPI.UsersOwnersRetrieve(ctx, id).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, func() { utils.RemoveMissingResource(ctx, req, resp) }) {
			return
		}
		resp.Diagnostics.AddError("Error reading owner", utils.FormatAPIError(fmt.Sprintf("read owner ID %d", id), err, httpResp))
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "read owner", httpResp, http.StatusOK) {
		return
	}
	r.mapToState(owner, &data)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update updates the resource and sets the updated Terraform state on success.
func (r *OwnerResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data OwnerResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid ID", err.Error())
		return
	}
	ownerRequest := r.buildRequest(ctx, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Debug(ctx, "Updating owner", map[string]interface{}{"id": id, "name": data.Name.ValueString()})
	owner, httpResp, err := r.client.UsersAPI.UsersOwnersUpdate(ctx, id).OwnerRequest(*ownerRequest).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError("Error updating owner", utils.FormatAPIError(fmt.Sprintf("update owner ID %d", id), err, httpResp))
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "update owner", httpResp, http.StatusOK) {
		return
	}
	r.mapToState(owner, &data)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Delete deletes the resource and removes the Terraform state on success.
func (r *OwnerResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data OwnerResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid ID", err.Error())
		return
	}
	tflog.Debug(ctx, "Deleting owner", map[string]interface{}{"id": id})
	httpResp, err := r.client.UsersAPI.UsersOwnersDestroy(ctx, id).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, nil) {
			return
		}
		resp.Diagnostics.AddError("Error deleting owner", utils.FormatAPIError(fmt.Sprintf("delete owner ID %d", id), err, httpResp))
		return
	}
	utils.ValidateStatusCode(&resp.Diagnostics, "delete owner", httpResp, http.StatusNoContent)
}

// ImportState imports an existing owner by ID.
func (r *OwnerResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	utils.ImportStatePassthroughIDWithValidation(ctx, req, resp, path.Root("id"), true)
}

func (r *OwnerResource) buildRequest(ctx context.Context, plan *OwnerResourceModel, diags *diag.Diagnostics) *netbox.OwnerRequest {
	// NetBox requires the group, which may be null.
	request := netbox.NewOwnerRequest(plan.Name.ValueString(), *netbox.NewNullableInt64(nil))
	if utils.IsSet(plan.Group) {
		group, groupDiags := netboxlookup.LookupOwnerGroup(ctx, r.client, plan.Group.ValueString())
		diags.Append(groupDiags...)
		if diags.HasError() {
			return nil
		}
		request.Group.Set(group)
	}
	utils.ApplyDescription(request, plan.Description)
	request.Users = memberIDs(ctx, plan.UserIDs, diags)
	request.UserGroups = memberIDs(ctx, plan.UserGroupIDs, diags)
	return request
}

func (r *OwnerResource) mapToState(owner *netbox.Owner, data *OwnerResourceModel) {
	data.ID = types.StringValue(fmt.Sprintf("%d", owner.GetId()))
	data.Name = types.StringValue(owner.GetName())
	group := owner.Group.Get()
	data.Group = utils.UpdateOptionalReferenceAttribute(data.Group, group != nil, group.GetName(), "", group.GetId())
	data.Description = utils.StringFromAPI(owner.HasDescription(), owner.GetDescription, data.Description)

	users := make([]attr.Value, 0, len(owner.Users))
	for _, user := range owner.Users {
		users = append(users, types.Int64Value(user.GetId()))
	}
	data.UserIDs = memberSet(users, data.UserIDs)
	groups := make([]attr.Value, 0, len(owner.UserGroups))
	for _, userGroup := range owner.UserGroups {
		groups = append(groups, types.Int64Value(userGroup.GetId()))
	}
	data.UserGroupIDs = memberSet(groups, data.UserGroupIDs)
}

// memberIDs returns the IDs for a request. It is never nil, because a request
// without the field leaves the members as they are.
func memberIDs(ctx context.Context, members types.Set, diags *diag.Diagnostics) []int64 {
	ids := []int64{}
	if utils.IsSet(members) {
		diags.Append(members.ElementsAs(ctx, &ids, false)...)
	}
	return ids
}

// memberSet returns the members for the state. Without any it is null, unless
// the configuration has an empty set.
func memberSet(members []attr.Value, current types.Set) types.Set {
	if len(members) == 0 && (!utils.IsSet(current) || len(current.Elements()) > 0) {
		return types.SetNull(types.Int64Type)
	}
	return types.SetValueMust(types.Int64Type, members)
}
