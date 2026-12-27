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
	_ datasource.DataSource              = &RackGroupDataSource{}
	_ datasource.DataSourceWithConfigure = &RackGroupDataSource{}
)

// NewRackGroupDataSource returns a new rack group data source.
func NewRackGroupDataSource() datasource.DataSource {
	return &RackGroupDataSource{}
}

// RackGroupDataSource defines the data source implementation.
type RackGroupDataSource struct {
	client *netbox.APIClient
}

// RackGroupDataSourceModel describes the data source data model.
type RackGroupDataSourceModel struct {
	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	Slug         types.String `tfsdk:"slug"`
	DisplayName  types.String `tfsdk:"display_name"`
	Description  types.String `tfsdk:"description"`
	Comments     types.String `tfsdk:"comments"`
	Tags         types.List   `tfsdk:"tags"`
	CustomFields types.Set    `tfsdk:"custom_fields"`
	OwnerModel
}

// Metadata returns the data source type name.
func (d *RackGroupDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_rack_group"
}

// Schema defines the schema for the data source.
func (d *RackGroupDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Use this data source to get information about a rack group in NetBox, by ID, slug or name. Requires NetBox 4.6 or later.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of the rack group. Either `id`, `slug` or `name` must be specified.",
				Optional:            true,
				Computed:            true,
				Validators: []validator.String{
					stringvalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("slug"), path.MatchRoot("name")),
				},
			},
			"name":         nbschema.DSNameAttribute("rack group"),
			"slug":         nbschema.DSSlugAttribute("rack group"),
			"display_name": nbschema.DSComputedStringAttribute("The display name of the rack group."),
			"description":  nbschema.DSComputedStringAttribute("The description of the rack group."),
			"comments":     nbschema.DSComputedStringAttribute("Comments for the rack group."),
			"tags": schema.ListAttribute{
				MarkdownDescription: "The slugs of the tags assigned to the rack group.",
				Computed:            true,
				ElementType:         types.StringType,
			},
			"custom_fields": nbschema.DSCustomFieldsAttribute(),
		},
	}
	addOwnerAttributes(resp.Schema.Attributes)
}

// Configure adds the provider configured client to the data source.
func (d *RackGroupDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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
func (d *RackGroupDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data RackGroupDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	lookup := path.Root("name")
	if utils.IsSet(data.ID) {
		lookup = path.Root("id")
	} else if utils.IsSet(data.Slug) {
		lookup = path.Root("slug")
	}
	if !netboxversion.Require(d.client, netboxversion.RackGroups, lookup, &resp.Diagnostics) {
		return
	}
	object := d.find(ctx, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	data.ID = types.StringValue(fmt.Sprintf("%d", object.GetId()))
	data.Name = types.StringValue(object.GetName())
	data.DisplayName = types.StringValue(object.GetDisplay())
	data.Slug = types.StringValue(object.GetSlug())
	data.Description = utils.StringFromAPI(object.HasDescription(), object.GetDescription, data.Description)
	data.Comments = utils.StringFromAPI(object.HasComments(), object.GetComments, data.Comments)
	data.Tags = utils.PopulateTagsSlugListFromAPI(ctx, object.HasTags(), object.GetTags(), &resp.Diagnostics)
	data.CustomFields = utils.CustomFieldsSetFromAPI(ctx, object.HasCustomFields(), object.GetCustomFields(), &resp.Diagnostics)
	data.OwnerModel = ownerFromAPI(object.Owner)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// find retrieves the rack group by ID, or searches the one that matches.
func (d *RackGroupDataSource) find(ctx context.Context, data *RackGroupDataSourceModel, diags *diag.Diagnostics) *netbox.RackGroup {
	if utils.IsSet(data.ID) {
		id, err := utils.ParseID(data.ID.ValueString())
		if err != nil {
			diags.AddAttributeError(path.Root("id"), "Invalid ID", err.Error())
			return nil
		}
		object, httpResp, err := d.client.DcimAPI.DcimRackGroupsRetrieve(ctx, id).Execute()
		defer utils.CloseResponseBody(httpResp)
		if err != nil {
			diags.AddError("Error reading rack group", utils.FormatAPIError(fmt.Sprintf("read rack group ID %d", id), err, httpResp))
			return nil
		}
		return object
	}

	request := d.client.DcimAPI.DcimRackGroupsList(ctx)
	if utils.IsSet(data.Slug) {
		request = request.Slug([]string{data.Slug.ValueString()})
	} else {
		request = request.Name([]string{data.Name.ValueString()})
	}
	list, httpResp, err := request.Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		diags.AddError("Error listing rack groups", utils.FormatAPIError("list rack groups", err, httpResp))
		return nil
	}
	object, _ := utils.ExpectSingleResult(list.GetResults(),
		"Rack group not found", "No rack group matches the configuration.",
		"Multiple rack groups found", "Several rack groups match the configuration. Use the ID.", diags)
	return object
}
