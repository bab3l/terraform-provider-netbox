package datasources

import (
	"context"
	"fmt"
	"time"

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
	_ datasource.DataSource              = &ConfigContextProfileDataSource{}
	_ datasource.DataSourceWithConfigure = &ConfigContextProfileDataSource{}
)

// NewConfigContextProfileDataSource returns a new config context profile data source.
func NewConfigContextProfileDataSource() datasource.DataSource {
	return &ConfigContextProfileDataSource{}
}

// ConfigContextProfileDataSource defines the data source implementation.
type ConfigContextProfileDataSource struct {
	client *netbox.APIClient
}

// ConfigContextProfileDataSourceModel describes the data source data model.
type ConfigContextProfileDataSourceModel struct {
	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	Schema       types.String `tfsdk:"schema"`
	DisplayName  types.String `tfsdk:"display_name"`
	Description  types.String `tfsdk:"description"`
	Comments     types.String `tfsdk:"comments"`
	DataSource   types.String `tfsdk:"data_source"`
	DataSourceID types.Int64  `tfsdk:"data_source_id"`
	DataPath     types.String `tfsdk:"data_path"`
	DataSynced   types.String `tfsdk:"data_synced"`
	Tags         types.List   `tfsdk:"tags"`
	OwnerModel
}

// Metadata returns the data source type name.
func (d *ConfigContextProfileDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_config_context_profile"
}

// Schema defines the schema for the data source.
func (d *ConfigContextProfileDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Use this data source to get information about a config context profile in NetBox, by ID or name. Requires NetBox 4.4 or later.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of the config context profile. Either `id` or `name` must be specified.",
				Optional:            true,
				Computed:            true,
				Validators: []validator.String{
					stringvalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("name")),
				},
			},
			"name":           nbschema.DSNameAttribute("config context profile"),
			"schema":         nbschema.DSComputedStringAttribute("The JSON schema for the data of config contexts with this profile."),
			"display_name":   nbschema.DSComputedStringAttribute("The display name of the config context profile."),
			"description":    nbschema.DSComputedStringAttribute("The description of the config context profile."),
			"comments":       nbschema.DSComputedStringAttribute("Comments for the config context profile."),
			"data_source":    nbschema.DSComputedStringAttribute("The name of the data source that the schema is synchronized from."),
			"data_source_id": nbschema.DSComputedInt64Attribute("The ID of the data source that the schema is synchronized from."),
			"data_path":      nbschema.DSComputedStringAttribute("The path of the file with the schema in the data source."),
			"data_synced":    nbschema.DSComputedStringAttribute("When the schema was last synchronized."),
			"tags": schema.ListAttribute{
				MarkdownDescription: "The slugs of the tags assigned to the config context profile.",
				Computed:            true,
				ElementType:         types.StringType,
			},
		},
	}
	addOwnerAttributes(resp.Schema.Attributes)
}

// Configure adds the provider configured client to the data source.
func (d *ConfigContextProfileDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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
func (d *ConfigContextProfileDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data ConfigContextProfileDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	lookup := path.Root("name")
	if utils.IsSet(data.ID) {
		lookup = path.Root("id")
	}
	if !netboxversion.Require(d.client, netboxversion.ConfigContextProfiles, lookup, &resp.Diagnostics) {
		return
	}
	object := d.find(ctx, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	data.ID = types.StringValue(fmt.Sprintf("%d", object.GetId()))
	data.Name = types.StringValue(object.GetName())
	data.DisplayName = types.StringValue(object.GetDisplay())
	data.Schema = jsonFromAPI("schema", object.Schema, &resp.Diagnostics)
	data.Description = utils.StringFromAPI(object.HasDescription(), object.GetDescription, data.Description)
	data.Comments = utils.StringFromAPI(object.HasComments(), object.GetComments, data.Comments)
	data.DataSource, data.DataSourceID, data.DataSynced = types.StringNull(), types.Int64Null(), types.StringNull()
	if source := object.DataSource; source != nil {
		data.DataSource = types.StringValue(source.GetName())
		data.DataSourceID = types.Int64Value(source.GetId())
	}
	data.DataPath = utils.StringFromAPI(true, object.GetDataPath, data.DataPath)
	if synced := object.DataSynced.Get(); synced != nil {
		data.DataSynced = types.StringValue(synced.Format(time.RFC3339))
	}
	data.Tags = utils.PopulateTagsSlugListFromAPI(ctx, object.HasTags(), object.GetTags(), &resp.Diagnostics)
	data.OwnerModel = ownerFromAPI(object.Owner)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// find retrieves the config context profile by ID, or searches the one that matches.
func (d *ConfigContextProfileDataSource) find(ctx context.Context, data *ConfigContextProfileDataSourceModel, diags *diag.Diagnostics) *netbox.ConfigContextProfile {
	if utils.IsSet(data.ID) {
		id, err := utils.ParseID(data.ID.ValueString())
		if err != nil {
			diags.AddAttributeError(path.Root("id"), "Invalid ID", err.Error())
			return nil
		}
		object, httpResp, err := utils.DecodeTagSlugs(d.client.ExtrasAPI.ExtrasConfigContextProfilesRetrieve(ctx, id).Execute())
		defer utils.CloseResponseBody(httpResp)
		if err != nil {
			diags.AddError("Error reading config context profile", utils.FormatAPIError(fmt.Sprintf("read config context profile ID %d", id), err, httpResp))
			return nil
		}
		return object
	}

	list, httpResp, err := utils.DecodeTagSlugs(d.client.ExtrasAPI.ExtrasConfigContextProfilesList(ctx).Name([]string{data.Name.ValueString()}).Execute())
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		diags.AddError("Error listing config context profiles", utils.FormatAPIError("list config context profiles", err, httpResp))
		return nil
	}
	object, _ := utils.ExpectSingleResult(list.GetResults(),
		"Config context profile not found", "No config context profile matches the configuration.",
		"Multiple config context profiles found", "Several config context profiles match the configuration. Use the ID.", diags)
	return object
}
