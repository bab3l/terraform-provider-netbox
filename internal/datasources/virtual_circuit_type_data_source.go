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

var _ datasource.DataSourceWithConfigure = &VirtualCircuitTypeDataSource{}

const virtualCircuitTypeObject = "virtual circuit type"

// NewVirtualCircuitTypeDataSource returns a new virtual circuit type data source.
func NewVirtualCircuitTypeDataSource() datasource.DataSource {
	return &VirtualCircuitTypeDataSource{}
}

// VirtualCircuitTypeDataSource defines the data source implementation.
type VirtualCircuitTypeDataSource struct {
	objectDataSource
}

// VirtualCircuitTypeDataSourceModel describes the data source data model.
type VirtualCircuitTypeDataSourceModel struct {
	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	Slug         types.String `tfsdk:"slug"`
	Color        types.String `tfsdk:"color"`
	Description  types.String `tfsdk:"description"`
	DisplayName  types.String `tfsdk:"display_name"`
	Tags         types.List   `tfsdk:"tags"`
	CustomFields types.Set    `tfsdk:"custom_fields"`
	OwnerModel
}

// Metadata returns the data source type name.
func (d *VirtualCircuitTypeDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_virtual_circuit_type"
}

// Schema defines the schema for the data source.
func (d *VirtualCircuitTypeDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Use this data source to get information about a virtual circuit type in NetBox, by ID, name or slug. Requires NetBox 4.2 or later.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of the virtual circuit type. Exactly one of `id`, `name` and `slug` must be specified.",
				Optional:            true,
				Computed:            true,
				Validators: []validator.String{
					stringvalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("name"), path.MatchRoot("slug")),
				},
			},
			"name":          nbschema.DSNameAttribute(virtualCircuitTypeObject),
			"slug":          nbschema.DSSlugAttribute(virtualCircuitTypeObject),
			"color":         nbschema.DSComputedStringAttribute("The color of the virtual circuit type, as 6 hexadecimal digits."),
			"description":   nbschema.DSComputedStringAttribute("The description of the virtual circuit type."),
			"display_name":  nbschema.DSComputedStringAttribute("The display name of the virtual circuit type."),
			"tags":          tagSlugsAttribute(virtualCircuitTypeObject),
			"custom_fields": nbschema.DSCustomFieldsAttribute(),
		},
	}
	addOwnerAttributes(resp.Schema.Attributes)
}

// Read refreshes the Terraform state with the latest data.
func (d *VirtualCircuitTypeDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data VirtualCircuitTypeDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	other := "name"
	if !data.Slug.IsNull() {
		other = "slug"
	}
	if !d.requireLookup(netboxversion.VirtualCircuits, data.ID, other, &resp.Diagnostics) {
		return
	}
	circuitType := d.find(ctx, &data, &resp.Diagnostics)
	if circuitType == nil {
		return
	}

	data.ID = idString(circuitType.GetId())
	data.Name = types.StringValue(circuitType.GetName())
	data.Slug = types.StringValue(circuitType.GetSlug())
	data.Color = utils.StringFromAPI(circuitType.HasColor(), circuitType.GetColor, data.Color)
	data.Description = utils.StringFromAPI(circuitType.HasDescription(), circuitType.GetDescription, data.Description)
	data.DisplayName = types.StringValue(circuitType.GetDisplay())
	data.Tags = utils.PopulateTagsSlugListFromAPI(ctx, circuitType.HasTags(), circuitType.GetTags(), &resp.Diagnostics)
	data.CustomFields = utils.CustomFieldsSetFromAPI(ctx, circuitType.HasCustomFields(), circuitType.GetCustomFields(), &resp.Diagnostics)
	data.OwnerModel = ownerFromAPI(circuitType.Owner)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// find looks up the virtual circuit type, and returns nil after an error.
func (d *VirtualCircuitTypeDataSource) find(ctx context.Context, data *VirtualCircuitTypeDataSourceModel, diags *diag.Diagnostics) *netbox.VirtualCircuitType {
	api := d.client.CircuitsAPI
	if !data.ID.IsNull() {
		id, ok := lookupID("id", data.ID, diags)
		if !ok {
			return nil
		}
		return lookupRequest(virtualCircuitTypeObject, api.CircuitsVirtualCircuitTypesRetrieve(ctx, id).Execute, diags)
	}
	list, search := api.CircuitsVirtualCircuitTypesList(ctx), ""
	if !data.Slug.IsNull() {
		list, search = list.Slug([]string{data.Slug.ValueString()}), fmt.Sprintf("slug %q", data.Slug.ValueString())
	} else {
		list, search = list.Name([]string{data.Name.ValueString()}), fmt.Sprintf("name %q", data.Name.ValueString())
	}
	results := lookupRequest(virtualCircuitTypeObject, list.Execute, diags)
	if results == nil {
		return nil
	}
	return onlyMatch(virtualCircuitTypeObject, search, results.GetResults(), diags)
}
