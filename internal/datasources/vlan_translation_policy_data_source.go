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

var _ datasource.DataSourceWithConfigure = &VLANTranslationPolicyDataSource{}

const vlanTranslationPolicyObject = "VLAN translation policy"

// NewVLANTranslationPolicyDataSource returns a new VLAN translation policy data source.
func NewVLANTranslationPolicyDataSource() datasource.DataSource {
	return &VLANTranslationPolicyDataSource{}
}

// VLANTranslationPolicyDataSource defines the data source implementation.
type VLANTranslationPolicyDataSource struct {
	objectDataSource
}

// VLANTranslationPolicyDataSourceModel describes the data source data model.
type VLANTranslationPolicyDataSourceModel struct {
	ID           types.String                     `tfsdk:"id"`
	Name         types.String                     `tfsdk:"name"`
	Rules        []vlanTranslationPolicyRuleModel `tfsdk:"rules"`
	Description  types.String                     `tfsdk:"description"`
	Comments     types.String                     `tfsdk:"comments"`
	DisplayName  types.String                     `tfsdk:"display_name"`
	Tags         types.List                       `tfsdk:"tags"`
	CustomFields types.Set                        `tfsdk:"custom_fields"`
	OwnerModel
}

// vlanTranslationPolicyRuleModel describes a rule in the data source's rules.
type vlanTranslationPolicyRuleModel struct {
	ID          types.String `tfsdk:"id"`
	LocalVID    types.Int64  `tfsdk:"local_vid"`
	RemoteVID   types.Int64  `tfsdk:"remote_vid"`
	Description types.String `tfsdk:"description"`
}

// Metadata returns the data source type name.
func (d *VLANTranslationPolicyDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_vlan_translation_policy"
}

// Schema defines the schema for the data source.
func (d *VLANTranslationPolicyDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Use this data source to get information about a VLAN translation policy in NetBox and its rules, by ID or name. Requires NetBox 4.2 or later.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of the VLAN translation policy. Exactly one of `id` and `name` must be specified.",
				Optional:            true,
				Computed:            true,
				Validators: []validator.String{
					stringvalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("name")),
				},
			},
			"name": nbschema.DSNameAttribute(vlanTranslationPolicyObject),
			"rules": schema.ListNestedAttribute{
				MarkdownDescription: "The rules of the VLAN translation policy, ordered by local VLAN ID.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":          nbschema.DSComputedStringAttribute("The ID of the rule."),
						"local_vid":   nbschema.DSComputedInt64Attribute("The VLAN ID on the local side."),
						"remote_vid":  nbschema.DSComputedInt64Attribute("The VLAN ID on the remote side."),
						"description": nbschema.DSComputedStringAttribute("The description of the rule."),
					},
				},
			},
			"description":   nbschema.DSComputedStringAttribute("The description of the VLAN translation policy."),
			"comments":      nbschema.DSComputedStringAttribute("Comments for the VLAN translation policy (NetBox 4.5 and later)."),
			"display_name":  nbschema.DSComputedStringAttribute("The display name of the VLAN translation policy."),
			"tags":          tagSlugsAttribute(vlanTranslationPolicyObject),
			"custom_fields": nbschema.DSCustomFieldsAttribute(),
		},
	}
	addOwnerAttributes(resp.Schema.Attributes)
}

// Read refreshes the Terraform state with the latest data.
func (d *VLANTranslationPolicyDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data VLANTranslationPolicyDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() || !d.requireLookup(netboxversion.VLANTranslation, data.ID, "name", &resp.Diagnostics) {
		return
	}
	policy := d.find(ctx, &data, &resp.Diagnostics)
	if policy == nil {
		return
	}

	data.ID = idString(policy.GetId())
	data.Name = types.StringValue(policy.GetName())
	data.Rules = []vlanTranslationPolicyRuleModel{}
	for _, rule := range policy.GetRules() {
		data.Rules = append(data.Rules, vlanTranslationPolicyRuleModel{
			ID:          idString(rule.GetId()),
			LocalVID:    types.Int64Value(int64(rule.GetLocalVid())),
			RemoteVID:   types.Int64Value(int64(rule.GetRemoteVid())),
			Description: utils.StringFromAPI(rule.HasDescription(), rule.GetDescription, types.StringNull()),
		})
	}
	data.Description = utils.StringFromAPI(policy.HasDescription(), policy.GetDescription, data.Description)
	data.Comments = utils.StringFromAPI(policy.HasComments(), policy.GetComments, data.Comments)
	data.DisplayName = types.StringValue(policy.GetDisplay())
	data.Tags = utils.PopulateTagsSlugListFromAPI(ctx, policy.HasTags(), policy.GetTags(), &resp.Diagnostics)
	data.CustomFields = utils.CustomFieldsSetFromAPI(ctx, policy.HasCustomFields(), policy.GetCustomFields(), &resp.Diagnostics)
	data.OwnerModel = ownerFromAPI(policy.Owner)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// find looks up the VLAN translation policy, and returns nil after an error.
func (d *VLANTranslationPolicyDataSource) find(ctx context.Context, data *VLANTranslationPolicyDataSourceModel, diags *diag.Diagnostics) *netbox.VLANTranslationPolicy {
	api := d.client.IpamAPI
	if !data.ID.IsNull() {
		id, ok := lookupID("id", data.ID, diags)
		if !ok {
			return nil
		}
		return lookupRequest(vlanTranslationPolicyObject, api.IpamVlanTranslationPoliciesRetrieve(ctx, id).Execute, diags)
	}
	name := data.Name.ValueString()
	results := lookupRequest(vlanTranslationPolicyObject, api.IpamVlanTranslationPoliciesList(ctx).Name([]string{name}).Execute, diags)
	if results == nil {
		return nil
	}
	return onlyMatch(vlanTranslationPolicyObject, fmt.Sprintf("name %q", name), results.GetResults(), diags)
}

// vlanTranslationPolicyID returns the ID of an interface's policy, if it has one.
func vlanTranslationPolicyID(policy *netbox.BriefVLANTranslationPolicy) types.String {
	if policy == nil {
		return types.StringNull()
	}
	return idString(policy.GetId())
}
