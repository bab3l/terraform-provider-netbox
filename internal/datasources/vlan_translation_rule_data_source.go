package datasources

import (
	"context"
	"fmt"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxlookup"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	nbschema "github.com/bab3l/terraform-provider-netbox/internal/schema"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ datasource.DataSourceWithConfigure = &VLANTranslationRuleDataSource{}

const vlanTranslationRuleObject = "VLAN translation rule"

// NewVLANTranslationRuleDataSource returns a new VLAN translation rule data source.
func NewVLANTranslationRuleDataSource() datasource.DataSource {
	return &VLANTranslationRuleDataSource{}
}

// VLANTranslationRuleDataSource defines the data source implementation.
type VLANTranslationRuleDataSource struct {
	objectDataSource
}

// VLANTranslationRuleDataSourceModel describes the data source data model.
type VLANTranslationRuleDataSourceModel struct {
	ID           types.String `tfsdk:"id"`
	Policy       types.String `tfsdk:"policy"`
	LocalVID     types.Int64  `tfsdk:"local_vid"`
	RemoteVID    types.Int64  `tfsdk:"remote_vid"`
	Description  types.String `tfsdk:"description"`
	DisplayName  types.String `tfsdk:"display_name"`
	Tags         types.List   `tfsdk:"tags"`
	CustomFields types.Set    `tfsdk:"custom_fields"`
}

// Metadata returns the data source type name.
func (d *VLANTranslationRuleDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_vlan_translation_rule"
}

// Schema defines the schema for the data source.
func (d *VLANTranslationRuleDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	vid := func(side string) schema.Int64Attribute {
		return schema.Int64Attribute{
			MarkdownDescription: "The VLAN ID on the " + side + " side. Set it with `policy` to look up a rule.",
			Optional:            true,
			Computed:            true,
			Validators: []validator.Int64{
				int64validator.Between(1, 4094),
				int64validator.AlsoRequires(path.MatchRoot("policy")),
			},
		}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Use this data source to get information about a rule of a VLAN translation policy in NetBox, by ID or by the policy and a VLAN ID. Requires NetBox 4.2 or later.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of the VLAN translation rule. Either `id`, or `policy` with `local_vid`, `remote_vid` or both must be specified.",
				Optional:            true,
				Computed:            true,
				Validators: []validator.String{
					stringvalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("policy")),
					stringvalidator.AtLeastOneOf(path.MatchRoot("id"), path.MatchRoot("local_vid"), path.MatchRoot("remote_vid")),
				},
			},
			"policy": schema.StringAttribute{
				MarkdownDescription: "The ID of the VLAN translation policy. Set it to an ID or a name to look up a rule.",
				Optional:            true,
				Computed:            true,
			},
			"local_vid":     vid("local"),
			"remote_vid":    vid("remote"),
			"description":   nbschema.DSComputedStringAttribute("The description of the VLAN translation rule."),
			"display_name":  nbschema.DSComputedStringAttribute("The display name of the VLAN translation rule."),
			"tags":          tagSlugsAttribute(vlanTranslationRuleObject),
			"custom_fields": nbschema.DSCustomFieldsAttribute(),
		},
	}
}

// Read refreshes the Terraform state with the latest data.
func (d *VLANTranslationRuleDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data VLANTranslationRuleDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() || !d.requireLookup(netboxversion.VLANTranslation, data.ID, "policy", &resp.Diagnostics) {
		return
	}
	rule := d.find(ctx, &data, &resp.Diagnostics)
	if rule == nil {
		return
	}

	data.ID = idString(rule.GetId())
	if data.Policy.IsNull() { // Otherwise the rule was searched in this policy.
		data.Policy = idString(rule.GetPolicy())
	}
	data.LocalVID = types.Int64Value(int64(rule.GetLocalVid()))
	data.RemoteVID = types.Int64Value(int64(rule.GetRemoteVid()))
	data.Description = utils.StringFromAPI(rule.HasDescription(), rule.GetDescription, data.Description)
	data.DisplayName = types.StringValue(rule.GetDisplay())
	data.Tags = utils.PopulateTagsSlugListFromAPI(ctx, rule.HasTags(), rule.GetTags(), &resp.Diagnostics)
	data.CustomFields = utils.CustomFieldsSetFromAPI(ctx, rule.HasCustomFields(), rule.GetCustomFields(), &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// find looks up the VLAN translation rule, and returns nil after an error.
func (d *VLANTranslationRuleDataSource) find(ctx context.Context, data *VLANTranslationRuleDataSourceModel, diags *diag.Diagnostics) *netbox.VLANTranslationRule {
	api := d.client.IpamAPI
	if !data.ID.IsNull() {
		id, ok := lookupID("id", data.ID, diags)
		if !ok {
			return nil
		}
		return lookupRequest(vlanTranslationRuleObject, api.IpamVlanTranslationRulesRetrieve(ctx, id).Execute, diags)
	}
	policyID, lookupDiags := netboxlookup.LookupVLANTranslationPolicy(ctx, d.client, data.Policy.ValueString())
	diags.Append(lookupDiags...)
	if policyID == nil {
		return nil
	}
	list := api.IpamVlanTranslationRulesList(ctx).PolicyId([]int64{*policyID})
	search := fmt.Sprintf("policy %q", data.Policy.ValueString())
	if !data.LocalVID.IsNull() {
		list = list.LocalVid([]int32{utils.Int32Value(data.LocalVID)})
		search += fmt.Sprintf(", local VLAN ID %d", data.LocalVID.ValueInt64())
	}
	if !data.RemoteVID.IsNull() {
		list = list.RemoteVid([]int32{utils.Int32Value(data.RemoteVID)})
		search += fmt.Sprintf(", remote VLAN ID %d", data.RemoteVID.ValueInt64())
	}
	results := lookupRequest(vlanTranslationRuleObject, list.Execute, diags)
	if results == nil {
		return nil
	}
	return onlyMatch(vlanTranslationRuleObject, search, results.GetResults(), diags)
}
