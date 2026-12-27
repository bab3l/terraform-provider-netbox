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
	_ datasource.DataSource              = &OwnerGroupDataSource{}
	_ datasource.DataSourceWithConfigure = &OwnerGroupDataSource{}
)

// NewOwnerGroupDataSource returns a new owner group data source.
func NewOwnerGroupDataSource() datasource.DataSource {
	return &OwnerGroupDataSource{}
}

// OwnerGroupDataSource defines the data source implementation.
type OwnerGroupDataSource struct {
	client *netbox.APIClient
}

// OwnerGroupDataSourceModel describes the data source data model.
type OwnerGroupDataSourceModel struct {
	ID          types.String `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	DisplayName types.String `tfsdk:"display_name"`
	Description types.String `tfsdk:"description"`
}

// Metadata returns the data source type name.
func (d *OwnerGroupDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_owner_group"
}

// Schema defines the schema for the data source.
func (d *OwnerGroupDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Use this data source to get information about an owner group in NetBox, by ID or by name. Requires NetBox 4.5 or later.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of the owner group. Either `id` or `name` must be specified.",
				Optional:            true,
				Computed:            true,
				Validators: []validator.String{
					stringvalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("name")),
				},
			},
			"name":         nbschema.DSNameAttribute("owner group"),
			"display_name": nbschema.DSComputedStringAttribute("The display name of the owner group."),
			"description":  nbschema.DSComputedStringAttribute("The description of the owner group."),
		},
	}
}

// Configure adds the provider configured client to the data source.
func (d *OwnerGroupDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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
func (d *OwnerGroupDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data OwnerGroupDataSourceModel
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
	group := d.find(ctx, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	data.ID = types.StringValue(fmt.Sprintf("%d", group.GetId()))
	data.Name = types.StringValue(group.GetName())
	data.DisplayName = types.StringValue(group.GetDisplay())
	data.Description = utils.StringFromAPI(group.HasDescription(), group.GetDescription, data.Description)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// find retrieves the owner group by ID, or searches it by name.
func (d *OwnerGroupDataSource) find(ctx context.Context, data *OwnerGroupDataSourceModel, diags *diag.Diagnostics) *netbox.OwnerGroup {
	if utils.IsSet(data.ID) {
		id, err := utils.ParseID(data.ID.ValueString())
		if err != nil {
			diags.AddAttributeError(path.Root("id"), "Invalid ID", err.Error())
			return nil
		}
		group, httpResp, err := d.client.UsersAPI.UsersOwnerGroupsRetrieve(ctx, id).Execute()
		defer utils.CloseResponseBody(httpResp)
		if err != nil {
			diags.AddError("Error reading owner group", utils.FormatAPIError(fmt.Sprintf("read owner group ID %d", id), err, httpResp))
			return nil
		}
		return group
	}

	name := data.Name.ValueString()
	list, httpResp, err := d.client.UsersAPI.UsersOwnerGroupsList(ctx).Name([]string{name}).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		diags.AddError("Error listing owner groups", utils.FormatAPIError(fmt.Sprintf("list owner groups named %q", name), err, httpResp))
		return nil
	}
	group, _ := utils.ExpectSingleResult(list.GetResults(),
		"Owner group not found", fmt.Sprintf("No owner group found with the name %q.", name),
		"Multiple owner groups found", fmt.Sprintf("Found several owner groups with the name %q. Use the ID.", name), diags)
	return group
}
