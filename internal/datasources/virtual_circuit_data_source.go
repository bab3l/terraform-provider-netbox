package datasources

import (
	"context"
	"fmt"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxlookup"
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

var _ datasource.DataSourceWithConfigure = &VirtualCircuitDataSource{}

const virtualCircuitObject = "virtual circuit"

// NewVirtualCircuitDataSource returns a new virtual circuit data source.
func NewVirtualCircuitDataSource() datasource.DataSource {
	return &VirtualCircuitDataSource{}
}

// VirtualCircuitDataSource defines the data source implementation.
type VirtualCircuitDataSource struct {
	objectDataSource
}

// VirtualCircuitDataSourceModel describes the data source data model.
type VirtualCircuitDataSourceModel struct {
	ID              types.String `tfsdk:"id"`
	CID             types.String `tfsdk:"cid"`
	ProviderNetwork types.String `tfsdk:"provider_network"`
	ProviderAccount types.String `tfsdk:"provider_account"`
	Type            types.String `tfsdk:"type"`
	Status          types.String `tfsdk:"status"`
	Tenant          types.String `tfsdk:"tenant"`
	Description     types.String `tfsdk:"description"`
	Comments        types.String `tfsdk:"comments"`
	DisplayName     types.String `tfsdk:"display_name"`
	Tags            types.List   `tfsdk:"tags"`
	CustomFields    types.Set    `tfsdk:"custom_fields"`
	OwnerModel
}

// Metadata returns the data source type name.
func (d *VirtualCircuitDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_virtual_circuit"
}

// Schema defines the schema for the data source.
func (d *VirtualCircuitDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Use this data source to get information about a virtual circuit in NetBox, by ID or by circuit ID. Circuit IDs are unique within a provider network; add `provider_network` if several have the same one. Requires NetBox 4.2 or later.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of the virtual circuit. Exactly one of `id` and `cid` must be specified.",
				Optional:            true,
				Computed:            true,
				Validators: []validator.String{
					stringvalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("cid")),
				},
			},
			"cid": schema.StringAttribute{
				MarkdownDescription: "The circuit ID. Use to look up by circuit ID.",
				Optional:            true,
				Computed:            true,
			},
			"provider_network": schema.StringAttribute{
				MarkdownDescription: "The ID of the provider network. Set it to an ID or a name to narrow a search by `cid`.",
				Optional:            true,
				Computed:            true,
				Validators:          []validator.String{stringvalidator.AlsoRequires(path.MatchRoot("cid"))},
			},
			"provider_account": nbschema.DSComputedStringAttribute("The ID of the provider account."),
			"type":             nbschema.DSComputedStringAttribute("The ID of the virtual circuit type."),
			"status":           nbschema.DSComputedStringAttribute("The operational status of the virtual circuit."),
			"tenant":           nbschema.DSComputedStringAttribute("The ID of the tenant."),
			"description":      nbschema.DSComputedStringAttribute("The description of the virtual circuit."),
			"comments":         nbschema.DSComputedStringAttribute("Comments for the virtual circuit."),
			"display_name":     nbschema.DSComputedStringAttribute("The display name of the virtual circuit."),
			"tags":             tagSlugsAttribute(virtualCircuitObject),
			"custom_fields":    nbschema.DSCustomFieldsAttribute(),
		},
	}
	addOwnerAttributes(resp.Schema.Attributes)
}

// Read refreshes the Terraform state with the latest data.
func (d *VirtualCircuitDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data VirtualCircuitDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() || !d.requireLookup(netboxversion.VirtualCircuits, data.ID, "cid", &resp.Diagnostics) {
		return
	}
	circuit := d.find(ctx, &data, &resp.Diagnostics)
	if circuit == nil {
		return
	}

	data.ID = idString(circuit.GetId())
	data.CID = types.StringValue(circuit.GetCid())
	data.ProviderNetwork = utils.UpdateReferenceAttribute(data.ProviderNetwork, circuit.ProviderNetwork.GetName(), "", circuit.ProviderNetwork.GetId())
	data.Type = idString(circuit.Type.GetId())
	data.Status = types.StringValue(string(circuit.Status.GetValue()))
	if account := circuit.ProviderAccount.Get(); account != nil {
		data.ProviderAccount = idString(account.GetId())
	}
	if tenant := circuit.Tenant.Get(); tenant != nil {
		data.Tenant = idString(tenant.GetId())
	}
	data.Description = utils.StringFromAPI(circuit.HasDescription(), circuit.GetDescription, data.Description)
	data.Comments = utils.StringFromAPI(circuit.HasComments(), circuit.GetComments, data.Comments)
	data.DisplayName = types.StringValue(circuit.GetDisplay())
	data.Tags = utils.PopulateTagsSlugListFromAPI(ctx, circuit.HasTags(), circuit.GetTags(), &resp.Diagnostics)
	data.CustomFields = utils.CustomFieldsSetFromAPI(ctx, circuit.HasCustomFields(), circuit.GetCustomFields(), &resp.Diagnostics)
	data.OwnerModel = ownerFromAPI(circuit.Owner)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// find looks up the virtual circuit, and returns nil after an error.
func (d *VirtualCircuitDataSource) find(ctx context.Context, data *VirtualCircuitDataSourceModel, diags *diag.Diagnostics) *netbox.VirtualCircuit {
	api := d.client.CircuitsAPI
	if !data.ID.IsNull() {
		id, ok := lookupID("id", data.ID, diags)
		if !ok {
			return nil
		}
		return lookupRequest(virtualCircuitObject, api.CircuitsVirtualCircuitsRetrieve(ctx, id).Execute, diags)
	}
	list := api.CircuitsVirtualCircuitsList(ctx).Cid([]string{data.CID.ValueString()})
	search := fmt.Sprintf("circuit ID %q", data.CID.ValueString())
	if !data.ProviderNetwork.IsNull() {
		networkID, lookupDiags := netboxlookup.LookupProviderNetwork(ctx, d.client, data.ProviderNetwork.ValueString())
		diags.Append(lookupDiags...)
		if networkID == nil {
			return nil
		}
		list = list.ProviderNetworkId([]int64{*networkID})
		search += fmt.Sprintf(" in provider network %q", data.ProviderNetwork.ValueString())
	}
	results := lookupRequest(virtualCircuitObject, list.Execute, diags)
	if results == nil {
		return nil
	}
	return onlyMatch(virtualCircuitObject, search, results.GetResults(), diags)
}
