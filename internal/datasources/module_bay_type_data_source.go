package datasources

import (
	"context"
	"fmt"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	nbschema "github.com/bab3l/terraform-provider-netbox/internal/schema"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Ensure provider defined types fully satisfy framework interfaces.
var (
	_ datasource.DataSource              = &ModuleBayTypeDataSource{}
	_ datasource.DataSourceWithConfigure = &ModuleBayTypeDataSource{}
)

// NewModuleBayTypeDataSource returns a new module bay type data source.
func NewModuleBayTypeDataSource() datasource.DataSource {
	return &ModuleBayTypeDataSource{}
}

// ModuleBayTypeDataSource defines the data source implementation.
type ModuleBayTypeDataSource struct {
	client *netbox.APIClient
}

// ModuleBayTypeDataSourceModel describes the data source data model.
type ModuleBayTypeDataSourceModel struct {
	ID             types.String `tfsdk:"id"`
	Name           types.String `tfsdk:"name"`
	Slug           types.String `tfsdk:"slug"`
	DisplayName    types.String `tfsdk:"display_name"`
	Manufacturer   types.String `tfsdk:"manufacturer"`
	ManufacturerID types.String `tfsdk:"manufacturer_id"`
	Color          types.String `tfsdk:"color"`
	Description    types.String `tfsdk:"description"`
	Comments       types.String `tfsdk:"comments"`
	Tags           types.List   `tfsdk:"tags"`
	CustomFields   types.Set    `tfsdk:"custom_fields"`
	OwnerModel
}

// Metadata returns the data source type name.
func (d *ModuleBayTypeDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_module_bay_type"
}

// Schema defines the schema for the data source.
func (d *ModuleBayTypeDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Use this data source to get information about a module bay type in NetBox, by ID, slug or name. The slug and the name are only unique within a manufacturer; add `manufacturer_id` to pick one. Requires NetBox 4.7 or later.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of the module bay type. Either `id`, `slug` or `name` must be specified.",
				Optional:            true,
				Computed:            true,
				Validators: []validator.String{
					stringvalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("slug"), path.MatchRoot("name")),
				},
			},
			"name":         nbschema.DSNameAttribute("module bay type"),
			"slug":         nbschema.DSSlugAttribute("module bay type"),
			"manufacturer": nbschema.DSComputedStringAttribute("The name of the manufacturer that defines the module bay type."),
			"manufacturer_id": schema.StringAttribute{
				MarkdownDescription: "The ID of the manufacturer. Set it to narrow a search by `slug` or `name`.",
				Optional:            true,
				Computed:            true,
				Validators:          []validator.String{stringvalidator.ConflictsWith(path.MatchRoot("id"))},
			},
			"color":        nbschema.DSComputedStringAttribute("The color of the module bay type, in hexadecimal format."),
			"display_name": nbschema.DSComputedStringAttribute("The display name of the module bay type."),
			"description":  nbschema.DSComputedStringAttribute("The description of the module bay type."),
			"comments":     nbschema.DSComputedStringAttribute("Comments for the module bay type."),
			"tags": schema.ListAttribute{
				MarkdownDescription: "The slugs of the tags assigned to the module bay type.",
				Computed:            true,
				ElementType:         types.StringType,
			},
			"custom_fields": nbschema.DSCustomFieldsAttribute(),
		},
	}
	addOwnerAttributes(resp.Schema.Attributes)
}

// Configure adds the provider configured client to the data source.
func (d *ModuleBayTypeDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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
func (d *ModuleBayTypeDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data ModuleBayTypeDataSourceModel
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
	if !netboxversion.Require(d.client, netboxversion.ModuleBayTypes, lookup, &resp.Diagnostics) {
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
	data.Manufacturer, data.ManufacturerID = types.StringNull(), types.StringNull()
	if manufacturer := object.Manufacturer.Get(); manufacturer != nil {
		data.Manufacturer = types.StringValue(manufacturer.GetName())
		data.ManufacturerID = types.StringValue(fmt.Sprintf("%d", manufacturer.GetId()))
	}
	data.Color = utils.StringFromAPI(object.HasColor(), object.GetColor, data.Color)
	data.Description = utils.StringFromAPI(object.HasDescription(), object.GetDescription, data.Description)
	data.Comments = utils.StringFromAPI(object.HasComments(), object.GetComments, data.Comments)
	data.Tags = utils.PopulateTagsSlugListFromAPI(ctx, object.HasTags(), object.GetTags(), &resp.Diagnostics)
	data.CustomFields = utils.CustomFieldsSetFromAPI(ctx, object.HasCustomFields(), object.GetCustomFields(), &resp.Diagnostics)
	data.OwnerModel = ownerFromAPI(object.Owner)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// find retrieves the module bay type by ID, or searches the one that matches.
func (d *ModuleBayTypeDataSource) find(ctx context.Context, data *ModuleBayTypeDataSourceModel, diags *diag.Diagnostics) *netbox.ModuleBayType {
	if utils.IsSet(data.ID) {
		id, err := utils.ParseID(data.ID.ValueString())
		if err != nil {
			diags.AddAttributeError(path.Root("id"), "Invalid ID", err.Error())
			return nil
		}
		object, httpResp, err := d.client.DcimAPI.DcimModuleBayTypesRetrieve(ctx, id).Execute()
		defer utils.CloseResponseBody(httpResp)
		if err != nil {
			diags.AddError("Error reading module bay type", utils.FormatAPIError(fmt.Sprintf("read module bay type ID %d", id), err, httpResp))
			return nil
		}
		return object
	}

	request := d.client.DcimAPI.DcimModuleBayTypesList(ctx)
	if utils.IsSet(data.Slug) {
		request = request.Slug([]string{data.Slug.ValueString()})
	} else {
		request = request.Name([]string{data.Name.ValueString()})
	}
	if utils.IsSet(data.ManufacturerID) {
		id, err := utils.ParseID(data.ManufacturerID.ValueString())
		if err != nil {
			diags.AddAttributeError(path.Root("manufacturer_id"), "Invalid ID", err.Error())
			return nil
		}
		request = request.ManufacturerId([]*int64{&id})
	}
	list, httpResp, err := request.Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		diags.AddError("Error listing module bay types", utils.FormatAPIError("list module bay types", err, httpResp))
		return nil
	}
	object, _ := utils.ExpectSingleResult(list.GetResults(),
		"Module bay type not found", "No module bay type matches the configuration.",
		"Multiple module bay types found", "Several module bay types match the configuration. Set manufacturer_id, or use the ID.", diags)
	return object
}

// moduleBayTypeIDs returns the IDs of the module bay types of another object.
func moduleBayTypeIDs(bayTypes []netbox.BriefModuleBayType) types.Set {
	ids := make([]attr.Value, len(bayTypes))
	for i := range bayTypes {
		ids[i] = types.Int64Value(bayTypes[i].GetId())
	}
	return types.SetValueMust(types.Int64Type, ids)
}
