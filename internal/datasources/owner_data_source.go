package datasources

import (
	"context"
	"fmt"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	nbschema "github.com/bab3l/terraform-provider-netbox/internal/schema"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Ensure provider defined types fully satisfy framework interfaces.
var (
	_ datasource.DataSource              = &OwnerDataSource{}
	_ datasource.DataSourceWithConfigure = &OwnerDataSource{}
)

// NewOwnerDataSource returns a new owner data source.
func NewOwnerDataSource() datasource.DataSource {
	return &OwnerDataSource{}
}

// OwnerDataSource defines the data source implementation.
type OwnerDataSource struct {
	client *netbox.APIClient
}

// OwnerDataSourceModel describes the data source data model.
type OwnerDataSourceModel struct {
	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	DisplayName  types.String `tfsdk:"display_name"`
	Group        types.String `tfsdk:"group"`
	GroupID      types.String `tfsdk:"group_id"`
	Description  types.String `tfsdk:"description"`
	UserIDs      types.Set    `tfsdk:"user_ids"`
	UserGroupIDs types.Set    `tfsdk:"user_group_ids"`
}

// Metadata returns the data source type name.
func (d *OwnerDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_owner"
}

// Schema defines the schema for the data source.
func (d *OwnerDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Use this data source to get information about an owner in NetBox, by ID or by name. Requires NetBox 4.5 or later.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of the owner. Either `id` or `name` must be specified.",
				Optional:            true,
				Computed:            true,
				Validators: []validator.String{
					stringvalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("name")),
				},
			},
			"name":         nbschema.DSNameAttribute("owner"),
			"display_name": nbschema.DSComputedStringAttribute("The display name of the owner."),
			"group":        nbschema.DSComputedStringAttribute("The name of the owner group."),
			"group_id":     nbschema.DSComputedStringAttribute("The ID of the owner group."),
			"description":  nbschema.DSComputedStringAttribute("The description of the owner."),
			"user_ids": schema.SetAttribute{
				MarkdownDescription: "The IDs of the users that are members of the owner.",
				Computed:            true,
				ElementType:         types.Int64Type,
			},
			"user_group_ids": schema.SetAttribute{
				MarkdownDescription: "The IDs of the user groups that are members of the owner.",
				Computed:            true,
				ElementType:         types.Int64Type,
			},
		},
	}
}

// Configure adds the provider configured client to the data source.
func (d *OwnerDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	client, ok := req.ProviderData.(*netbox.APIClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Data Source Configure Type",
			fmt.Sprintf("Expected *netbox.APIClient, got: %T. Please report this issue to the provider developers.", req.ProviderData),
		)
		return
	}
	d.client = client
}

// Read refreshes the Terraform state with the latest data.
func (d *OwnerDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data OwnerDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	lookup := path.Root("name")
	if utils.IsSet(data.ID) {
		lookup = path.Root("id")
	}
	if !netboxversion.Require(d.client, netboxversion.Owners, lookup, &resp.Diagnostics) {
		return
	}
	owner := d.find(ctx, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	data.ID = types.StringValue(fmt.Sprintf("%d", owner.GetId()))
	data.Name = types.StringValue(owner.GetName())
	data.DisplayName = types.StringValue(owner.GetDisplay())
	data.Group, data.GroupID = types.StringNull(), types.StringNull()
	if group := owner.Group.Get(); group != nil {
		data.Group = types.StringValue(group.GetName())
		data.GroupID = types.StringValue(fmt.Sprintf("%d", group.GetId()))
	}
	data.Description = utils.StringFromAPI(owner.HasDescription(), owner.GetDescription, data.Description)

	users := make([]int64, 0, len(owner.Users))
	for _, user := range owner.Users {
		users = append(users, user.GetId())
	}
	groups := make([]int64, 0, len(owner.UserGroups))
	for _, group := range owner.UserGroups {
		groups = append(groups, group.GetId())
	}
	var diags diag.Diagnostics
	data.UserIDs, diags = types.SetValueFrom(ctx, types.Int64Type, users)
	resp.Diagnostics.Append(diags...)
	data.UserGroupIDs, diags = types.SetValueFrom(ctx, types.Int64Type, groups)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// find retrieves the owner by ID, or searches it by name.
func (d *OwnerDataSource) find(ctx context.Context, data *OwnerDataSourceModel, diags *diag.Diagnostics) *netbox.Owner {
	if utils.IsSet(data.ID) {
		id, err := utils.ParseID(data.ID.ValueString())
		if err != nil {
			diags.AddAttributeError(path.Root("id"), "Invalid ID", err.Error())
			return nil
		}
		owner, httpResp, err := d.client.UsersAPI.UsersOwnersRetrieve(ctx, id).Execute()
		defer utils.CloseResponseBody(httpResp)
		if err != nil {
			diags.AddError("Error reading owner", utils.FormatAPIError(fmt.Sprintf("read owner ID %d", id), err, httpResp))
			return nil
		}
		return owner
	}

	name := data.Name.ValueString()
	list, httpResp, err := d.client.UsersAPI.UsersOwnersList(ctx).Name([]string{name}).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		diags.AddError("Error listing owners", utils.FormatAPIError(fmt.Sprintf("list owners named %q", name), err, httpResp))
		return nil
	}
	owner, _ := utils.ExpectSingleResult(list.GetResults(),
		"Owner not found", fmt.Sprintf("No owner found with the name %q.", name),
		"Multiple owners found", fmt.Sprintf("Found several owners with the name %q. Use the ID.", name), diags)
	return owner
}
