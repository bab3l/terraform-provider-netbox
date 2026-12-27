package resources

import (
	"context"
	"fmt"
	"maps"
	"net/http"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	nbschema "github.com/bab3l/terraform-provider-netbox/internal/schema"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Ensure provider defined types fully satisfy framework interfaces.
var (
	_ resource.ResourceWithConfigure   = &VLANTranslationRuleResource{}
	_ resource.ResourceWithImportState = &VLANTranslationRuleResource{}
	_ resource.ResourceWithIdentity    = &VLANTranslationRuleResource{}
	_ resource.ResourceWithModifyPlan  = &VLANTranslationRuleResource{}
)

const vlanTranslationRuleObject = "VLAN translation rule"

// NewVLANTranslationRuleResource returns a new VLAN translation rule resource.
func NewVLANTranslationRuleResource() resource.Resource {
	return &VLANTranslationRuleResource{}
}

// VLANTranslationRuleResource defines the resource implementation.
type VLANTranslationRuleResource struct {
	objectResource
}

// VLANTranslationRuleResourceModel describes the resource data model.
type VLANTranslationRuleResourceModel struct {
	ID           types.String `tfsdk:"id"`
	Policy       types.String `tfsdk:"policy"`
	LocalVID     types.Int64  `tfsdk:"local_vid"`
	RemoteVID    types.Int64  `tfsdk:"remote_vid"`
	Description  types.String `tfsdk:"description"`
	Tags         types.Set    `tfsdk:"tags"`
	CustomFields types.Set    `tfsdk:"custom_fields"`
}

// Metadata returns the resource type name.
func (r *VLANTranslationRuleResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_vlan_translation_rule"
}

// Schema defines the schema for the resource.
func (r *VLANTranslationRuleResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a rule of a VLAN translation policy in NetBox, which translates a local VLAN ID to a remote one. Both VLAN IDs must be unique within the policy. Requires NetBox 4.2 or later; `tags` and `custom_fields` require NetBox 4.7.1.",
		Attributes: map[string]schema.Attribute{
			"id":     nbschema.IDAttribute(vlanTranslationRuleObject),
			"policy": requiredIDAttribute("ID of the VLAN translation policy that the rule belongs to. Required."),
			"local_vid": schema.Int64Attribute{
				MarkdownDescription: "VLAN ID on the local side, from 1 to 4094.",
				Required:            true,
				Validators:          []validator.Int64{int64validator.Between(1, 4094)},
			},
			"remote_vid": schema.Int64Attribute{
				MarkdownDescription: "VLAN ID on the remote side, from 1 to 4094.",
				Required:            true,
				Validators:          []validator.Int64{int64validator.Between(1, 4094)},
			},
			"tags":          nbschema.TagsSlugAttribute(),
			"custom_fields": nbschema.CustomFieldsAttribute(),
		},
	}
	maps.Copy(resp.Schema.Attributes, nbschema.DescriptionOnlyAttributes(vlanTranslationRuleObject))
}

// ModifyPlan rejects what the server is too old for.
func (r *VLANTranslationRuleResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	requireInPlan(ctx, r.client, req, &resp.Diagnostics,
		attributeRequirement{"policy", netboxversion.VLANTranslation},
		attributeRequirement{"tags", netboxversion.VLANTranslationMetadata},
		attributeRequirement{"custom_fields", netboxversion.VLANTranslationMetadata},
	)
}

// Create creates the resource and sets the initial Terraform state.
func (r *VLANTranslationRuleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data VLANTranslationRuleResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	ruleRequest := r.buildRequest(ctx, &data, types.Set{}, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	rule := objectRequest("create", vlanTranslationRuleObject, http.StatusCreated,
		r.client.IpamAPI.IpamVlanTranslationRulesCreate(ctx).VLANTranslationRuleRequest(*ruleRequest).Execute, nil, &resp.Diagnostics)
	if rule == nil {
		return
	}
	r.mapToState(ctx, rule, &data, &resp.Diagnostics)
	utils.SetIdentityCustomFields(ctx, resp.Identity, data.ID, data.CustomFields, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Read refreshes the Terraform state with the latest data.
func (r *VLANTranslationRuleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data VLANTranslationRuleResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	id := objectID(data.ID, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	rule := objectRequest("read", vlanTranslationRuleObject, http.StatusOK,
		r.client.IpamAPI.IpamVlanTranslationRulesRetrieve(ctx, id).Execute, func() { resp.State.RemoveResource(ctx) }, &resp.Diagnostics)
	if rule == nil {
		return
	}
	r.mapToState(ctx, rule, &data, &resp.Diagnostics)
	utils.SetIdentityCustomFields(ctx, resp.Identity, data.ID, data.CustomFields, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update updates the resource and sets the updated Terraform state on success.
func (r *VLANTranslationRuleResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var state, plan VLANTranslationRuleResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	id := objectID(plan.ID, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	ruleRequest := r.buildRequest(ctx, &plan, state.CustomFields, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	rule := objectRequest("update", vlanTranslationRuleObject, http.StatusOK,
		r.client.IpamAPI.IpamVlanTranslationRulesUpdate(ctx, id).VLANTranslationRuleRequest(*ruleRequest).Execute, nil, &resp.Diagnostics)
	if rule == nil {
		return
	}
	r.mapToState(ctx, rule, &plan, &resp.Diagnostics)
	utils.SetIdentityCustomFields(ctx, resp.Identity, plan.ID, plan.CustomFields, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete deletes the resource and removes the Terraform state on success.
func (r *VLANTranslationRuleResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data VLANTranslationRuleResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	id := objectID(data.ID, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	deleteRequest(vlanTranslationRuleObject, r.client.IpamAPI.IpamVlanTranslationRulesDestroy(ctx, id).Execute, &resp.Diagnostics)
}

// ImportState imports an existing VLAN translation rule by ID or identity.
func (r *VLANTranslationRuleResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importObject(ctx, req, resp, func(id int64, customFields types.Set) any {
		rule := objectRequest("import", vlanTranslationRuleObject, http.StatusOK,
			r.client.IpamAPI.IpamVlanTranslationRulesRetrieve(ctx, id).Execute, nil, &resp.Diagnostics)
		if rule == nil {
			return nil
		}
		data := VLANTranslationRuleResourceModel{CustomFields: customFields}
		data.Tags = utils.PopulateTagsSlugFromAPI(ctx, rule.HasTags(), rule.GetTags(), data.Tags)
		r.mapToState(ctx, rule, &data, &resp.Diagnostics)
		return &data
	})
}

// buildRequest builds a create or update request. stateCustomFields are null for
// a create request. NetBox ignores the fields that its release doesn't have.
func (r *VLANTranslationRuleResource) buildRequest(ctx context.Context, plan *VLANTranslationRuleResourceModel, stateCustomFields types.Set, diags *diag.Diagnostics) *netbox.VLANTranslationRuleRequest {
	policyID := referencedID("policy", plan.Policy, diags)
	ruleRequest := netbox.NewVLANTranslationRuleRequest(policyID, utils.Int32Value(plan.LocalVID), utils.Int32Value(plan.RemoteVID))
	utils.ApplyDescription(ruleRequest, plan.Description)
	utils.ApplyTagsFromSlugs(ctx, r.client, ruleRequest, plan.Tags, diags)
	utils.ApplyCustomFieldsWithMerge(ctx, ruleRequest, plan.CustomFields, stateCustomFields, diags)
	return ruleRequest
}

// mapToState maps a VLAN translation rule from the API to the Terraform state model.
func (r *VLANTranslationRuleResource) mapToState(ctx context.Context, rule *netbox.VLANTranslationRule, data *VLANTranslationRuleResourceModel, diags *diag.Diagnostics) {
	data.ID = types.StringValue(fmt.Sprintf("%d", rule.GetId()))
	data.Policy = utils.UpdateReferenceAttribute(data.Policy, "", "", rule.GetPolicy())
	data.LocalVID = types.Int64Value(int64(rule.GetLocalVid()))
	data.RemoteVID = types.Int64Value(int64(rule.GetRemoteVid()))
	data.Description = utils.StringFromAPI(rule.HasDescription(), rule.GetDescription, data.Description)
	data.Tags = utils.PopulateTagsSlugFilteredToOwned(ctx, rule.HasTags(), rule.GetTags(), data.Tags)
	data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, data.CustomFields, rule.GetCustomFields(), diags)
}
