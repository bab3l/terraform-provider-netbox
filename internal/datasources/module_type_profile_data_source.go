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
	_ datasource.DataSource              = &ModuleTypeProfileDataSource{}
	_ datasource.DataSourceWithConfigure = &ModuleTypeProfileDataSource{}
)

// NewModuleTypeProfileDataSource returns a new module type profile data source.
func NewModuleTypeProfileDataSource() datasource.DataSource {
	return &ModuleTypeProfileDataSource{}
}

// ModuleTypeProfileDataSource defines the data source implementation.
type ModuleTypeProfileDataSource struct {
	client *netbox.APIClient
}

// ModuleTypeProfileDataSourceModel describes the data source data model.
type ModuleTypeProfileDataSourceModel struct {
	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	Schema       types.String `tfsdk:"schema"`
	DisplayName  types.String `tfsdk:"display_name"`
	Description  types.String `tfsdk:"description"`
	Comments     types.String `tfsdk:"comments"`
	Tags         types.List   `tfsdk:"tags"`
	CustomFields types.Set    `tfsdk:"custom_fields"`
	OwnerModel
}

// Metadata returns the data source type name.
func (d *ModuleTypeProfileDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_module_type_profile"
}

// Schema defines the schema for the data source.
func (d *ModuleTypeProfileDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Use this data source to get information about a module type profile in NetBox, by ID or name. Requires NetBox 4.3 or later.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of the module type profile. Either `id` or `name` must be specified.",
				Optional:            true,
				Computed:            true,
				Validators: []validator.String{
					stringvalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("name")),
				},
			},
			"name":         nbschema.DSNameAttribute("module type profile"),
			"schema":       nbschema.DSComputedStringAttribute("The JSON schema of the attributes that module types with this profile can have."),
			"display_name": nbschema.DSComputedStringAttribute("The display name of the module type profile."),
			"description":  nbschema.DSComputedStringAttribute("The description of the module type profile."),
			"comments":     nbschema.DSComputedStringAttribute("Comments for the module type profile."),
			"tags": schema.ListAttribute{
				MarkdownDescription: "The slugs of the tags assigned to the module type profile.",
				Computed:            true,
				ElementType:         types.StringType,
			},
			"custom_fields": nbschema.DSCustomFieldsAttribute(),
		},
	}
	addOwnerAttributes(resp.Schema.Attributes)
}

// Configure adds the provider configured client to the data source.
func (d *ModuleTypeProfileDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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
func (d *ModuleTypeProfileDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data ModuleTypeProfileDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	lookup := path.Root("name")
	if utils.IsSet(data.ID) {
		lookup = path.Root("id")
	}
	if !netboxversion.Require(d.client, netboxversion.ModuleTypeProfiles, lookup, &resp.Diagnostics) {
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
	data.Tags = utils.PopulateTagsSlugListFromAPI(ctx, object.HasTags(), object.GetTags(), &resp.Diagnostics)
	data.CustomFields = utils.CustomFieldsSetFromAPI(ctx, object.HasCustomFields(), object.GetCustomFields(), &resp.Diagnostics)
	data.OwnerModel = ownerFromAPI(object.Owner)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// find retrieves the module type profile by ID, or searches the one that matches.
func (d *ModuleTypeProfileDataSource) find(ctx context.Context, data *ModuleTypeProfileDataSourceModel, diags *diag.Diagnostics) *netbox.ModuleTypeProfile {
	if utils.IsSet(data.ID) {
		id, err := utils.ParseID(data.ID.ValueString())
		if err != nil {
			diags.AddAttributeError(path.Root("id"), "Invalid ID", err.Error())
			return nil
		}
		object, httpResp, err := d.client.DcimAPI.DcimModuleTypeProfilesRetrieve(ctx, id).Execute()
		defer utils.CloseResponseBody(httpResp)
		if err != nil {
			diags.AddError("Error reading module type profile", utils.FormatAPIError(fmt.Sprintf("read module type profile ID %d", id), err, httpResp))
			return nil
		}
		return object
	}

	list, httpResp, err := d.client.DcimAPI.DcimModuleTypeProfilesList(ctx).Name([]string{data.Name.ValueString()}).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		diags.AddError("Error listing module type profiles", utils.FormatAPIError("list module type profiles", err, httpResp))
		return nil
	}
	object, _ := utils.ExpectSingleResult(list.GetResults(),
		"Module type profile not found", "No module type profile matches the configuration.",
		"Multiple module type profiles found", "Several module type profiles match the configuration. Use the ID.", diags)
	return object
}

// jsonFromAPI returns a JSON value from NetBox as text, or null for none.
func jsonFromAPI(attribute string, value any, diags *diag.Diagnostics) types.String {
	result, err := utils.JSONFromAPI(value, types.StringNull())
	if err != nil {
		diags.AddAttributeError(path.Root(attribute), "Invalid JSON from NetBox", err.Error())
	}
	return result
}
