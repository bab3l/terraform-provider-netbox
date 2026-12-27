package resources

import (
	"context"
	"fmt"
	"maps"
	"net/http"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/choices"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	nbschema "github.com/bab3l/terraform-provider-netbox/internal/schema"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Ensure provider defined types fully satisfy framework interfaces.
var (
	_ resource.ResourceWithConfigure   = &VirtualCircuitTerminationResource{}
	_ resource.ResourceWithImportState = &VirtualCircuitTerminationResource{}
	_ resource.ResourceWithIdentity    = &VirtualCircuitTerminationResource{}
	_ resource.ResourceWithModifyPlan  = &VirtualCircuitTerminationResource{}
)

const virtualCircuitTerminationObject = "virtual circuit termination"

// NewVirtualCircuitTerminationResource returns a new virtual circuit termination resource.
func NewVirtualCircuitTerminationResource() resource.Resource {
	return &VirtualCircuitTerminationResource{}
}

// VirtualCircuitTerminationResource defines the resource implementation.
type VirtualCircuitTerminationResource struct {
	objectResource
}

// VirtualCircuitTerminationResourceModel describes the resource data model.
type VirtualCircuitTerminationResourceModel struct {
	ID             types.String `tfsdk:"id"`
	VirtualCircuit types.String `tfsdk:"virtual_circuit"`
	Interface      types.String `tfsdk:"interface"`
	Role           types.String `tfsdk:"role"`
	Description    types.String `tfsdk:"description"`
	Tags           types.Set    `tfsdk:"tags"`
	CustomFields   types.Set    `tfsdk:"custom_fields"`
}

// Metadata returns the resource type name.
func (r *VirtualCircuitTerminationResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_virtual_circuit_termination"
}

// Schema defines the schema for the resource.
func (r *VirtualCircuitTerminationResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a virtual circuit termination in NetBox, which connects a virtual interface of a device to a virtual circuit. An interface can terminate one virtual circuit. Requires NetBox 4.2 or later.",
		Attributes: map[string]schema.Attribute{
			"id":              nbschema.IDAttribute(virtualCircuitTerminationObject),
			"virtual_circuit": requiredIDAttribute("ID of the virtual circuit. Required."),
			"interface":       requiredIDAttribute("ID of the device interface that the virtual circuit ends at. NetBox accepts interfaces of the types `virtual`, `lag` and `bridge`. Required."),
			"role": schema.StringAttribute{
				MarkdownDescription: "Role of the interface in the virtual circuit. Valid values: " + choices.List(netbox.AllowedVirtualCircuitTerminationRoleValueEnumValues) + ". Defaults to `peer`. Peers connect to each other, and spokes to the hubs.",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString(string(netbox.VIRTUALCIRCUITTERMINATIONROLEVALUE_PEER)),
				Validators:          []validator.String{choices.OneOf(netbox.AllowedVirtualCircuitTerminationRoleValueEnumValues)},
			},
			"tags":          nbschema.TagsSlugAttribute(),
			"custom_fields": nbschema.CustomFieldsAttribute(),
		},
	}
	maps.Copy(resp.Schema.Attributes, nbschema.DescriptionOnlyAttributes(virtualCircuitTerminationObject))
}

// ModifyPlan rejects what the server is too old for.
func (r *VirtualCircuitTerminationResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	requireInPlan(ctx, r.client, req, &resp.Diagnostics,
		attributeRequirement{"virtual_circuit", netboxversion.VirtualCircuits},
	)
}

// Create creates the resource and sets the initial Terraform state.
func (r *VirtualCircuitTerminationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data VirtualCircuitTerminationResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	terminationRequest := r.buildRequest(ctx, &data, types.Set{}, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	termination := objectRequest("create", virtualCircuitTerminationObject, http.StatusCreated,
		r.client.CircuitsAPI.CircuitsVirtualCircuitTerminationsCreate(ctx).WritableVirtualCircuitTerminationRequest(*terminationRequest).Execute, nil, &resp.Diagnostics)
	if termination == nil {
		return
	}
	r.mapToState(ctx, termination, &data, &resp.Diagnostics)
	utils.SetIdentityCustomFields(ctx, resp.Identity, data.ID, data.CustomFields, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Read refreshes the Terraform state with the latest data.
func (r *VirtualCircuitTerminationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data VirtualCircuitTerminationResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	id := objectID(data.ID, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	termination := objectRequest("read", virtualCircuitTerminationObject, http.StatusOK,
		r.client.CircuitsAPI.CircuitsVirtualCircuitTerminationsRetrieve(ctx, id).Execute, func() { resp.State.RemoveResource(ctx) }, &resp.Diagnostics)
	if termination == nil {
		return
	}
	r.mapToState(ctx, termination, &data, &resp.Diagnostics)
	utils.SetIdentityCustomFields(ctx, resp.Identity, data.ID, data.CustomFields, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update updates the resource and sets the updated Terraform state on success.
func (r *VirtualCircuitTerminationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var state, plan VirtualCircuitTerminationResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	id := objectID(plan.ID, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	terminationRequest := r.buildRequest(ctx, &plan, state.CustomFields, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	termination := objectRequest("update", virtualCircuitTerminationObject, http.StatusOK,
		r.client.CircuitsAPI.CircuitsVirtualCircuitTerminationsUpdate(ctx, id).WritableVirtualCircuitTerminationRequest(*terminationRequest).Execute, nil, &resp.Diagnostics)
	if termination == nil {
		return
	}
	r.mapToState(ctx, termination, &plan, &resp.Diagnostics)
	utils.SetIdentityCustomFields(ctx, resp.Identity, plan.ID, plan.CustomFields, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete deletes the resource and removes the Terraform state on success.
func (r *VirtualCircuitTerminationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data VirtualCircuitTerminationResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	id := objectID(data.ID, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	deleteRequest(virtualCircuitTerminationObject, r.client.CircuitsAPI.CircuitsVirtualCircuitTerminationsDestroy(ctx, id).Execute, &resp.Diagnostics)
}

// ImportState imports an existing virtual circuit termination by ID or identity.
func (r *VirtualCircuitTerminationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importObject(ctx, req, resp, func(id int64, customFields types.Set) any {
		termination := objectRequest("import", virtualCircuitTerminationObject, http.StatusOK,
			r.client.CircuitsAPI.CircuitsVirtualCircuitTerminationsRetrieve(ctx, id).Execute, nil, &resp.Diagnostics)
		if termination == nil {
			return nil
		}
		data := VirtualCircuitTerminationResourceModel{CustomFields: customFields}
		data.Tags = utils.PopulateTagsSlugFromAPI(ctx, termination.HasTags(), termination.GetTags(), data.Tags)
		r.mapToState(ctx, termination, &data, &resp.Diagnostics)
		return &data
	})
}

// buildRequest builds a create or update request. stateCustomFields are null for
// a create request.
func (r *VirtualCircuitTerminationResource) buildRequest(ctx context.Context, plan *VirtualCircuitTerminationResourceModel, stateCustomFields types.Set, diags *diag.Diagnostics) *netbox.WritableVirtualCircuitTerminationRequest {
	circuitID := referencedID("virtual_circuit", plan.VirtualCircuit, diags)
	interfaceID := referencedID("interface", plan.Interface, diags)
	terminationRequest := netbox.NewWritableVirtualCircuitTerminationRequest(circuitID, interfaceID)
	terminationRequest.SetRole(netbox.VirtualCircuitTerminationRoleValue(plan.Role.ValueString()))
	utils.ApplyDescription(terminationRequest, plan.Description)
	utils.ApplyTagsFromSlugs(ctx, r.client, terminationRequest, plan.Tags, diags)
	utils.ApplyCustomFieldsWithMerge(ctx, terminationRequest, plan.CustomFields, stateCustomFields, diags)
	return terminationRequest
}

// mapToState maps a virtual circuit termination from the API to the Terraform state model.
func (r *VirtualCircuitTerminationResource) mapToState(ctx context.Context, termination *netbox.VirtualCircuitTermination, data *VirtualCircuitTerminationResourceModel, diags *diag.Diagnostics) {
	data.ID = types.StringValue(fmt.Sprintf("%d", termination.GetId()))
	data.VirtualCircuit = utils.UpdateReferenceAttribute(data.VirtualCircuit, "", "", termination.VirtualCircuit.GetId())
	data.Interface = utils.UpdateReferenceAttribute(data.Interface, "", "", termination.Interface.GetId())
	data.Role = types.StringValue(string(termination.Role.GetValue()))
	data.Description = utils.StringFromAPI(termination.HasDescription(), termination.GetDescription, data.Description)
	data.Tags = utils.PopulateTagsSlugFilteredToOwned(ctx, termination.HasTags(), termination.GetTags(), data.Tags)
	data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, data.CustomFields, termination.GetCustomFields(), diags)
}
