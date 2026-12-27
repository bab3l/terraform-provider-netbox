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
	_ resource.ResourceWithConfigure   = &VirtualCircuitTypeResource{}
	_ resource.ResourceWithImportState = &VirtualCircuitTypeResource{}
	_ resource.ResourceWithIdentity    = &VirtualCircuitTypeResource{}
	_ resource.ResourceWithModifyPlan  = &VirtualCircuitTypeResource{}
)

const virtualCircuitTypeObject = "virtual circuit type"

// NewVirtualCircuitTypeResource returns a new virtual circuit type resource.
func NewVirtualCircuitTypeResource() resource.Resource {
	return &VirtualCircuitTypeResource{}
}

// VirtualCircuitTypeResource defines the resource implementation.
type VirtualCircuitTypeResource struct {
	objectResource
}

// VirtualCircuitTypeResourceModel describes the resource data model.
type VirtualCircuitTypeResourceModel struct {
	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	Slug         types.String `tfsdk:"slug"`
	Color        types.String `tfsdk:"color"`
	Description  types.String `tfsdk:"description"`
	Tags         types.Set    `tfsdk:"tags"`
	CustomFields types.Set    `tfsdk:"custom_fields"`
	OwnerModel
}

// Metadata returns the resource type name.
func (r *VirtualCircuitTypeResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_virtual_circuit_type"
}

// Schema defines the schema for the resource.
func (r *VirtualCircuitTypeResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a virtual circuit type in NetBox. Virtual circuit types classify virtual circuits, for example as EVPN or VPLS. Requires NetBox 4.2 or later.",
		Attributes: map[string]schema.Attribute{
			"id":            nbschema.IDAttribute(virtualCircuitTypeObject),
			"name":          nbschema.NameAttribute(virtualCircuitTypeObject, 100),
			"slug":          nbschema.SlugAttribute(virtualCircuitTypeObject),
			"color":         nbschema.ColorAttribute(virtualCircuitTypeObject),
			"tags":          nbschema.TagsSlugAttribute(),
			"owner":         ownerAttribute(),
			"custom_fields": nbschema.CustomFieldsAttribute(),
		},
	}
	maps.Copy(resp.Schema.Attributes, nbschema.DescriptionOnlyAttributes(virtualCircuitTypeObject))
}

// ModifyPlan rejects the resource for a server without virtual circuits.
func (r *VirtualCircuitTypeResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	requireInPlan(ctx, r.client, req, &resp.Diagnostics, attributeRequirement{"name", netboxversion.VirtualCircuits}, attributeRequirement{"owner", netboxversion.Owners})
}

// Create creates the resource and sets the initial Terraform state.
func (r *VirtualCircuitTypeResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data VirtualCircuitTypeResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	typeRequest := r.buildRequest(ctx, &data, types.Set{}, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	data.setOwner(ctx, r.client, &typeRequest.Owner, types.StringNull(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	circuitType := objectRequest("create", virtualCircuitTypeObject, http.StatusCreated,
		r.client.CircuitsAPI.CircuitsVirtualCircuitTypesCreate(ctx).VirtualCircuitTypeRequest(*typeRequest).Execute, nil, &resp.Diagnostics)
	if circuitType == nil {
		return
	}
	r.mapToState(ctx, circuitType, &data, &resp.Diagnostics)
	utils.SetIdentityCustomFields(ctx, resp.Identity, data.ID, data.CustomFields, &resp.Diagnostics)
	data.ownerApplied(ctx, circuitType.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Read refreshes the Terraform state with the latest data.
func (r *VirtualCircuitTypeResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data VirtualCircuitTypeResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	id := objectID(data.ID, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	circuitType := objectRequest("read", virtualCircuitTypeObject, http.StatusOK,
		r.client.CircuitsAPI.CircuitsVirtualCircuitTypesRetrieve(ctx, id).Execute, func() { utils.RemoveMissingResource(ctx, req, resp) }, &resp.Diagnostics)
	if circuitType == nil {
		return
	}
	r.mapToState(ctx, circuitType, &data, &resp.Diagnostics)
	utils.SetIdentityCustomFields(ctx, resp.Identity, data.ID, data.CustomFields, &resp.Diagnostics)
	data.ownerRead(ctx, circuitType.Owner, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update updates the resource and sets the updated Terraform state on success.
func (r *VirtualCircuitTypeResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var state, plan VirtualCircuitTypeResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	id := objectID(plan.ID, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	typeRequest := r.buildRequest(ctx, &plan, state.CustomFields, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.setOwner(ctx, r.client, &typeRequest.Owner, state.Owner, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	circuitType := objectRequest("update", virtualCircuitTypeObject, http.StatusOK,
		r.client.CircuitsAPI.CircuitsVirtualCircuitTypesUpdate(ctx, id).VirtualCircuitTypeRequest(*typeRequest).Execute, nil, &resp.Diagnostics)
	if circuitType == nil {
		return
	}
	r.mapToState(ctx, circuitType, &plan, &resp.Diagnostics)
	utils.SetIdentityCustomFields(ctx, resp.Identity, plan.ID, plan.CustomFields, &resp.Diagnostics)
	plan.ownerApplied(ctx, circuitType.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete deletes the resource and removes the Terraform state on success.
func (r *VirtualCircuitTypeResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data VirtualCircuitTypeResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	id := objectID(data.ID, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	deleteRequest(virtualCircuitTypeObject, r.client.CircuitsAPI.CircuitsVirtualCircuitTypesDestroy(ctx, id).Execute, &resp.Diagnostics)
}

// ImportState imports an existing virtual circuit type by ID or identity.
func (r *VirtualCircuitTypeResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importObject(ctx, virtualCircuitTypeObject, func(ctx context.Context, id int64) (*netbox.VirtualCircuitType, *http.Response, error) {
		return r.client.CircuitsAPI.CircuitsVirtualCircuitTypesRetrieve(ctx, id).Execute()
	}, req, resp)
}

// buildRequest builds a create or update request. stateCustomFields are null for
// a create request.
func (r *VirtualCircuitTypeResource) buildRequest(ctx context.Context, plan *VirtualCircuitTypeResourceModel, stateCustomFields types.Set, diags *diag.Diagnostics) *netbox.VirtualCircuitTypeRequest {
	typeRequest := netbox.NewVirtualCircuitTypeRequest(plan.Name.ValueString(), plan.Slug.ValueString())
	typeRequest.SetColor(plan.Color.ValueString()) // An empty string clears it.
	utils.ApplyDescription(typeRequest, plan.Description)
	utils.ApplyTagsFromSlugs(ctx, r.client, typeRequest, plan.Tags, diags)
	utils.ApplyCustomFieldsWithMerge(ctx, typeRequest, plan.CustomFields, stateCustomFields, diags)
	return typeRequest
}

// mapToState maps a virtual circuit type from the API to the Terraform state model.
func (r *VirtualCircuitTypeResource) mapToState(ctx context.Context, circuitType *netbox.VirtualCircuitType, data *VirtualCircuitTypeResourceModel, diags *diag.Diagnostics) {
	data.ID = types.StringValue(fmt.Sprintf("%d", circuitType.GetId()))
	data.Name = types.StringValue(circuitType.GetName())
	data.Slug = types.StringValue(circuitType.GetSlug())
	data.Color = utils.StringFromAPI(circuitType.HasColor(), circuitType.GetColor, data.Color)
	data.Description = utils.StringFromAPI(circuitType.HasDescription(), circuitType.GetDescription, data.Description)
	data.Tags = utils.PopulateTagsSlugFilteredToOwned(ctx, circuitType.HasTags(), circuitType.GetTags(), data.Tags)
	data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, data.CustomFields, circuitType.GetCustomFields(), diags)
}
