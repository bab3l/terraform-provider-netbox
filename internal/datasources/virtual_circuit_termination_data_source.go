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

var _ datasource.DataSourceWithConfigure = &VirtualCircuitTerminationDataSource{}

const virtualCircuitTerminationObject = "virtual circuit termination"

// NewVirtualCircuitTerminationDataSource returns a new virtual circuit termination data source.
func NewVirtualCircuitTerminationDataSource() datasource.DataSource {
	return &VirtualCircuitTerminationDataSource{}
}

// VirtualCircuitTerminationDataSource defines the data source implementation.
type VirtualCircuitTerminationDataSource struct {
	objectDataSource
}

// VirtualCircuitTerminationDataSourceModel describes the data source data model.
type VirtualCircuitTerminationDataSourceModel struct {
	ID             types.String `tfsdk:"id"`
	Interface      types.String `tfsdk:"interface"`
	VirtualCircuit types.String `tfsdk:"virtual_circuit"`
	Role           types.String `tfsdk:"role"`
	Description    types.String `tfsdk:"description"`
	DisplayName    types.String `tfsdk:"display_name"`
	Tags           types.List   `tfsdk:"tags"`
	CustomFields   types.Set    `tfsdk:"custom_fields"`
}

// Metadata returns the data source type name.
func (d *VirtualCircuitTerminationDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_virtual_circuit_termination"
}

// Schema defines the schema for the data source.
func (d *VirtualCircuitTerminationDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Use this data source to get information about a virtual circuit termination in NetBox, by ID or by the interface. Requires NetBox 4.2 or later.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of the virtual circuit termination. Exactly one of `id` and `interface` must be specified.",
				Optional:            true,
				Computed:            true,
				Validators: []validator.String{
					stringvalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("interface")),
				},
			},
			"interface": schema.StringAttribute{
				MarkdownDescription: "The ID of the interface that the virtual circuit ends at. An interface has at most one termination, so it can be used to look it up.",
				Optional:            true,
				Computed:            true,
			},
			"virtual_circuit": nbschema.DSComputedStringAttribute("The ID of the virtual circuit."),
			"role":            nbschema.DSComputedStringAttribute("The role of the interface in the virtual circuit: a peer, a hub or a spoke."),
			"description":     nbschema.DSComputedStringAttribute("The description of the virtual circuit termination."),
			"display_name":    nbschema.DSComputedStringAttribute("The display name of the virtual circuit termination."),
			"tags":            tagSlugsAttribute(virtualCircuitTerminationObject),
			"custom_fields":   nbschema.DSCustomFieldsAttribute(),
		},
	}
}

// Read refreshes the Terraform state with the latest data.
func (d *VirtualCircuitTerminationDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data VirtualCircuitTerminationDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() || !d.requireLookup(netboxversion.VirtualCircuits, data.ID, "interface", &resp.Diagnostics) {
		return
	}
	termination := d.find(ctx, &data, &resp.Diagnostics)
	if termination == nil {
		return
	}

	data.ID = idString(termination.GetId())
	data.Interface = idString(termination.Interface.GetId())
	data.VirtualCircuit = idString(termination.VirtualCircuit.GetId())
	data.Role = types.StringValue(string(termination.Role.GetValue()))
	data.Description = utils.StringFromAPI(termination.HasDescription(), termination.GetDescription, data.Description)
	data.DisplayName = types.StringValue(termination.GetDisplay())
	data.Tags = utils.PopulateTagsSlugListFromAPI(ctx, termination.HasTags(), termination.GetTags(), &resp.Diagnostics)
	data.CustomFields = utils.CustomFieldsSetFromAPI(ctx, termination.HasCustomFields(), termination.GetCustomFields(), &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// find looks up the virtual circuit termination, and returns nil after an error.
func (d *VirtualCircuitTerminationDataSource) find(ctx context.Context, data *VirtualCircuitTerminationDataSourceModel, diags *diag.Diagnostics) *netbox.VirtualCircuitTermination {
	api := d.client.CircuitsAPI
	if !data.ID.IsNull() {
		id, ok := lookupID("id", data.ID, diags)
		if !ok {
			return nil
		}
		return lookupRequest(virtualCircuitTerminationObject, api.CircuitsVirtualCircuitTerminationsRetrieve(ctx, id).Execute, diags)
	}
	interfaceID, ok := lookupID("interface", data.Interface, diags)
	if !ok {
		return nil
	}
	results := lookupRequest(virtualCircuitTerminationObject,
		api.CircuitsVirtualCircuitTerminationsList(ctx).InterfaceId([]int64{interfaceID}).Execute, diags)
	if results == nil {
		return nil
	}
	return onlyMatch(virtualCircuitTerminationObject, fmt.Sprintf("interface ID %d", interfaceID), results.GetResults(), diags)
}
