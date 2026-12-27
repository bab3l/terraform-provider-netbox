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
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Ensure provider defined types fully satisfy framework interfaces.
var (
	_ resource.ResourceWithConfigure   = &VLANTranslationPolicyResource{}
	_ resource.ResourceWithImportState = &VLANTranslationPolicyResource{}
	_ resource.ResourceWithIdentity    = &VLANTranslationPolicyResource{}
	_ resource.ResourceWithModifyPlan  = &VLANTranslationPolicyResource{}
)

const vlanTranslationPolicyObject = "VLAN translation policy"

// NewVLANTranslationPolicyResource returns a new VLAN translation policy resource.
func NewVLANTranslationPolicyResource() resource.Resource {
	return &VLANTranslationPolicyResource{}
}

// VLANTranslationPolicyResource defines the resource implementation.
type VLANTranslationPolicyResource struct {
	objectResource
}

// VLANTranslationPolicyResourceModel describes the resource data model.
type VLANTranslationPolicyResourceModel struct {
	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	Description  types.String `tfsdk:"description"`
	Comments     types.String `tfsdk:"comments"`
	Tags         types.Set    `tfsdk:"tags"`
	CustomFields types.Set    `tfsdk:"custom_fields"`
	OwnerModel
}

// Metadata returns the resource type name.
func (r *VLANTranslationPolicyResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_vlan_translation_policy"
}

// Schema defines the schema for the resource.
func (r *VLANTranslationPolicyResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a VLAN translation policy in NetBox: a set of rules that translate VLAN IDs on an interface. Add rules with `netbox_vlan_translation_rule`, and use the policy in the `vlan_translation_policy` attribute of `netbox_interface` or `netbox_vm_interface`. Requires NetBox 4.2 or later; `comments` requires NetBox 4.5, and `tags` and `custom_fields` require NetBox 4.7.1.",
		Attributes: map[string]schema.Attribute{
			"id":            nbschema.IDAttribute(vlanTranslationPolicyObject),
			"name":          nbschema.NameAttribute(vlanTranslationPolicyObject, 100),
			"tags":          nbschema.TagsSlugAttribute(),
			"owner":         ownerAttribute(),
			"custom_fields": nbschema.CustomFieldsAttribute(),
		},
	}
	maps.Copy(resp.Schema.Attributes, nbschema.CommonDescriptiveAttributes(vlanTranslationPolicyObject))
}

// ModifyPlan rejects what the server is too old for.
func (r *VLANTranslationPolicyResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	requireInPlan(ctx, r.client, req, &resp.Diagnostics,
		attributeRequirement{"name", netboxversion.VLANTranslation},
		attributeRequirement{"comments", netboxversion.VLANTranslationComments},
		attributeRequirement{"tags", netboxversion.VLANTranslationMetadata},
		attributeRequirement{"custom_fields", netboxversion.VLANTranslationMetadata},
		attributeRequirement{"owner", netboxversion.Owners},
	)
}

// Create creates the resource and sets the initial Terraform state.
func (r *VLANTranslationPolicyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data VLANTranslationPolicyResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	policyRequest := r.buildRequest(ctx, &data, types.Set{}, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	data.setOwner(ctx, r.client, &policyRequest.Owner, types.StringNull(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	policy := objectRequest("create", vlanTranslationPolicyObject, http.StatusCreated,
		r.client.IpamAPI.IpamVlanTranslationPoliciesCreate(ctx).VLANTranslationPolicyRequest(*policyRequest).Execute, nil, &resp.Diagnostics)
	if policy == nil {
		return
	}
	r.mapToState(ctx, policy, &data, &resp.Diagnostics)
	utils.SetIdentityCustomFields(ctx, resp.Identity, data.ID, data.CustomFields, &resp.Diagnostics)
	data.ownerApplied(ctx, policy.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Read refreshes the Terraform state with the latest data.
func (r *VLANTranslationPolicyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data VLANTranslationPolicyResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	id := objectID(data.ID, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	policy := objectRequest("read", vlanTranslationPolicyObject, http.StatusOK,
		r.client.IpamAPI.IpamVlanTranslationPoliciesRetrieve(ctx, id).Execute, func() { utils.RemoveMissingResource(ctx, req, resp) }, &resp.Diagnostics)
	if policy == nil {
		return
	}
	r.mapToState(ctx, policy, &data, &resp.Diagnostics)
	utils.SetIdentityCustomFields(ctx, resp.Identity, data.ID, data.CustomFields, &resp.Diagnostics)
	data.ownerRead(ctx, policy.Owner, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update updates the resource and sets the updated Terraform state on success.
func (r *VLANTranslationPolicyResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var state, plan VLANTranslationPolicyResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	id := objectID(plan.ID, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	policyRequest := r.buildRequest(ctx, &plan, state.CustomFields, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.setOwner(ctx, r.client, &policyRequest.Owner, state.Owner, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	policy := objectRequest("update", vlanTranslationPolicyObject, http.StatusOK,
		r.client.IpamAPI.IpamVlanTranslationPoliciesUpdate(ctx, id).VLANTranslationPolicyRequest(*policyRequest).Execute, nil, &resp.Diagnostics)
	if policy == nil {
		return
	}
	r.mapToState(ctx, policy, &plan, &resp.Diagnostics)
	utils.SetIdentityCustomFields(ctx, resp.Identity, plan.ID, plan.CustomFields, &resp.Diagnostics)
	plan.ownerApplied(ctx, policy.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete deletes the resource and removes the Terraform state on success.
func (r *VLANTranslationPolicyResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data VLANTranslationPolicyResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	id := objectID(data.ID, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	deleteRequest(vlanTranslationPolicyObject, r.client.IpamAPI.IpamVlanTranslationPoliciesDestroy(ctx, id).Execute, &resp.Diagnostics)
}

// ImportState imports an existing VLAN translation policy by ID or identity.
func (r *VLANTranslationPolicyResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importObject(ctx, vlanTranslationPolicyObject, func(ctx context.Context, id int64) (*netbox.VLANTranslationPolicy, *http.Response, error) {
		return r.client.IpamAPI.IpamVlanTranslationPoliciesRetrieve(ctx, id).Execute()
	}, req, resp)
}

// buildRequest builds a create or update request. stateCustomFields are null for
// a create request. NetBox ignores the fields that its release doesn't have.
func (r *VLANTranslationPolicyResource) buildRequest(ctx context.Context, plan *VLANTranslationPolicyResourceModel, stateCustomFields types.Set, diags *diag.Diagnostics) *netbox.VLANTranslationPolicyRequest {
	policyRequest := netbox.NewVLANTranslationPolicyRequest(plan.Name.ValueString())
	utils.ApplyDescription(policyRequest, plan.Description)
	utils.ApplyComments(policyRequest, plan.Comments)
	utils.ApplyTagsFromSlugs(ctx, r.client, policyRequest, plan.Tags, diags)
	utils.ApplyCustomFieldsWithMerge(ctx, policyRequest, plan.CustomFields, stateCustomFields, diags)
	return policyRequest
}

// mapToState maps a VLAN translation policy from the API to the Terraform state model.
func (r *VLANTranslationPolicyResource) mapToState(ctx context.Context, policy *netbox.VLANTranslationPolicy, data *VLANTranslationPolicyResourceModel, diags *diag.Diagnostics) {
	data.ID = types.StringValue(fmt.Sprintf("%d", policy.GetId()))
	data.Name = types.StringValue(policy.GetName())
	data.Description = utils.StringFromAPI(policy.HasDescription(), policy.GetDescription, data.Description)
	data.Comments = utils.StringFromAPI(policy.HasComments(), policy.GetComments, data.Comments)
	data.Tags = utils.PopulateTagsSlugFilteredToOwned(ctx, policy.HasTags(), policy.GetTags(), data.Tags)
	data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, data.CustomFields, policy.GetCustomFields(), diags)
}
