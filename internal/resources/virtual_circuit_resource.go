package resources

import (
	"context"
	"fmt"
	"maps"
	"net/http"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/choices"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxlookup"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	nbschema "github.com/bab3l/terraform-provider-netbox/internal/schema"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Ensure provider defined types fully satisfy framework interfaces.
var (
	_ resource.ResourceWithConfigure   = &VirtualCircuitResource{}
	_ resource.ResourceWithImportState = &VirtualCircuitResource{}
	_ resource.ResourceWithIdentity    = &VirtualCircuitResource{}
	_ resource.ResourceWithModifyPlan  = &VirtualCircuitResource{}
)

const virtualCircuitObject = "virtual circuit"

// NewVirtualCircuitResource returns a new virtual circuit resource.
func NewVirtualCircuitResource() resource.Resource {
	return &VirtualCircuitResource{}
}

// VirtualCircuitResource defines the resource implementation.
type VirtualCircuitResource struct {
	objectResource
}

// VirtualCircuitResourceModel describes the resource data model.
type VirtualCircuitResourceModel struct {
	ID              types.String `tfsdk:"id"`
	CID             types.String `tfsdk:"cid"`
	ProviderNetwork types.String `tfsdk:"provider_network"`
	ProviderAccount types.String `tfsdk:"provider_account"`
	Type            types.String `tfsdk:"type"`
	Status          types.String `tfsdk:"status"`
	Tenant          types.String `tfsdk:"tenant"`
	Description     types.String `tfsdk:"description"`
	Comments        types.String `tfsdk:"comments"`
	Tags            types.Set    `tfsdk:"tags"`
	CustomFields    types.Set    `tfsdk:"custom_fields"`
	OwnerModel
}

// Metadata returns the resource type name.
func (r *VirtualCircuitResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_virtual_circuit"
}

// Schema defines the schema for the resource.
func (r *VirtualCircuitResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a virtual circuit in NetBox: a connection between two or more virtual interfaces, delivered across a provider network. Connect the interfaces with `netbox_virtual_circuit_termination`. To add the circuit to a circuit group, use `netbox_circuit_group_assignment` with `member_type = \"circuits.virtualcircuit\"`. Requires NetBox 4.2 or later.",
		Attributes: map[string]schema.Attribute{
			"id": nbschema.IDAttribute(virtualCircuitObject),
			"cid": schema.StringAttribute{
				MarkdownDescription: "Circuit ID. It must be unique within the provider network, and within the provider account if there is one.",
				Required:            true,
				Validators:          []validator.String{stringvalidator.LengthBetween(1, 100)},
			},
			"provider_network": nbschema.RequiredReferenceAttribute("provider network", "ID or name of the provider network that delivers the virtual circuit. Required."),
			"provider_account": nbschema.ReferenceAttribute("provider account", "ID or account number of the provider account. It must belong to the provider of the provider network."),
			"type":             nbschema.RequiredReferenceAttribute(virtualCircuitTypeObject, "ID or slug of the virtual circuit type. Required."),
			"status":           nbschema.StatusAttribute("Operational status of the virtual circuit. Valid values: " + choices.ExtensibleList(netbox.AllowedVirtualCircuitStatusValueEnumValues) + ". Defaults to `active`."),
			"tenant":           nbschema.ReferenceAttribute("tenant", "ID, name or slug of the tenant that the virtual circuit belongs to."),
			"tags":             nbschema.TagsSlugAttribute(),
			"owner":            ownerAttribute(),
			"custom_fields":    nbschema.CustomFieldsAttribute(),
		},
	}
	maps.Copy(resp.Schema.Attributes, nbschema.CommonDescriptiveAttributes(virtualCircuitObject))
}

// ModifyPlan rejects what the server is too old for.
func (r *VirtualCircuitResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	requireInPlan(ctx, r.client, req, &resp.Diagnostics,
		attributeRequirement{"cid", netboxversion.VirtualCircuits},
		attributeRequirement{"owner", netboxversion.Owners},
	)
}

// Create creates the resource and sets the initial Terraform state.
func (r *VirtualCircuitResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data VirtualCircuitResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	circuitRequest := r.buildRequest(ctx, &data, types.Set{}, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	data.setOwner(ctx, r.client, &circuitRequest.Owner, types.StringNull(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	circuit := objectRequest("create", virtualCircuitObject, http.StatusCreated,
		r.client.CircuitsAPI.CircuitsVirtualCircuitsCreate(ctx).WritableVirtualCircuitRequest(*circuitRequest).Execute, nil, &resp.Diagnostics)
	if circuit == nil {
		return
	}
	r.mapToState(ctx, circuit, &data, &resp.Diagnostics)
	utils.SetIdentityCustomFields(ctx, resp.Identity, data.ID, data.CustomFields, &resp.Diagnostics)
	data.ownerApplied(ctx, circuit.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Read refreshes the Terraform state with the latest data.
func (r *VirtualCircuitResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data VirtualCircuitResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	id := objectID(data.ID, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	circuit := objectRequest("read", virtualCircuitObject, http.StatusOK,
		r.client.CircuitsAPI.CircuitsVirtualCircuitsRetrieve(ctx, id).Execute, func() { utils.RemoveMissingResource(ctx, req, resp) }, &resp.Diagnostics)
	if circuit == nil {
		return
	}
	r.mapToState(ctx, circuit, &data, &resp.Diagnostics)
	utils.SetIdentityCustomFields(ctx, resp.Identity, data.ID, data.CustomFields, &resp.Diagnostics)
	data.ownerRead(ctx, circuit.Owner, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update updates the resource and sets the updated Terraform state on success.
func (r *VirtualCircuitResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var state, plan VirtualCircuitResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	id := objectID(plan.ID, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	circuitRequest := r.buildRequest(ctx, &plan, state.CustomFields, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.setOwner(ctx, r.client, &circuitRequest.Owner, state.Owner, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	circuit := objectRequest("update", virtualCircuitObject, http.StatusOK,
		r.client.CircuitsAPI.CircuitsVirtualCircuitsUpdate(ctx, id).WritableVirtualCircuitRequest(*circuitRequest).Execute, nil, &resp.Diagnostics)
	if circuit == nil {
		return
	}
	r.mapToState(ctx, circuit, &plan, &resp.Diagnostics)
	utils.SetIdentityCustomFields(ctx, resp.Identity, plan.ID, plan.CustomFields, &resp.Diagnostics)
	plan.ownerApplied(ctx, circuit.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete deletes the resource and removes the Terraform state on success.
func (r *VirtualCircuitResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data VirtualCircuitResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	id := objectID(data.ID, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	deleteRequest(virtualCircuitObject, r.client.CircuitsAPI.CircuitsVirtualCircuitsDestroy(ctx, id).Execute, &resp.Diagnostics)
}

// ImportState imports an existing virtual circuit by ID or identity.
func (r *VirtualCircuitResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importObject(ctx, virtualCircuitObject, func(ctx context.Context, id int64) (*netbox.VirtualCircuit, *http.Response, error) {
		return r.client.CircuitsAPI.CircuitsVirtualCircuitsRetrieve(ctx, id).Execute()
	}, req, resp)
}

// buildRequest builds a create or update request. stateCustomFields are null for
// a create request.
func (r *VirtualCircuitResource) buildRequest(ctx context.Context, plan *VirtualCircuitResourceModel, stateCustomFields types.Set, diags *diag.Diagnostics) *netbox.WritableVirtualCircuitRequest {
	networkID, lookupDiags := netboxlookup.LookupProviderNetwork(ctx, r.client, plan.ProviderNetwork.ValueString())
	diags.Append(lookupDiags...)
	typeID, lookupDiags := netboxlookup.LookupVirtualCircuitType(ctx, r.client, plan.Type.ValueString())
	diags.Append(lookupDiags...)
	if diags.HasError() {
		return nil
	}
	circuitRequest := netbox.NewWritableVirtualCircuitRequest(plan.CID.ValueString(), *networkID, *typeID)
	circuitRequest.SetStatus(netbox.VirtualCircuitStatusValue(plan.Status.ValueString()))

	circuitRequest.SetProviderAccountNil()
	if !plan.ProviderAccount.IsNull() {
		accountID := r.lookupAccount(ctx, *networkID, plan.ProviderAccount.ValueString(), diags)
		if diags.HasError() {
			return nil
		}
		circuitRequest.SetProviderAccount(accountID)
	}
	circuitRequest.SetTenantNil()
	if !plan.Tenant.IsNull() {
		tenantID, lookupDiags := netboxlookup.LookupTenant(ctx, r.client, plan.Tenant.ValueString())
		diags.Append(lookupDiags...)
		if diags.HasError() {
			return nil
		}
		circuitRequest.SetTenant(*tenantID)
	}

	utils.ApplyDescription(circuitRequest, plan.Description)
	utils.ApplyComments(circuitRequest, plan.Comments)
	utils.ApplyTagsFromSlugs(ctx, r.client, circuitRequest, plan.Tags, diags)
	utils.ApplyCustomFieldsWithMerge(ctx, circuitRequest, plan.CustomFields, stateCustomFields, diags)
	return circuitRequest
}

// lookupAccount returns the ID of a provider account. Account numbers are only
// unique within a provider, which here is the one of the provider network.
func (r *VirtualCircuitResource) lookupAccount(ctx context.Context, networkID int64, account string, diags *diag.Diagnostics) int64 {
	network := objectRequest("read", "provider network", http.StatusOK,
		r.client.CircuitsAPI.CircuitsProviderNetworksRetrieve(ctx, networkID).Execute, nil, diags)
	if network == nil {
		return 0
	}
	provider := network.GetProvider()
	id, lookupDiags := netboxlookup.LookupProviderAccount(ctx, r.client, provider.GetId(), account)
	diags.Append(lookupDiags...)
	if id == nil {
		return 0
	}
	return *id
}

// mapToState maps a virtual circuit from the API to the Terraform state model.
func (r *VirtualCircuitResource) mapToState(ctx context.Context, circuit *netbox.VirtualCircuit, data *VirtualCircuitResourceModel, diags *diag.Diagnostics) {
	data.ID = types.StringValue(fmt.Sprintf("%d", circuit.GetId()))
	data.CID = types.StringValue(circuit.GetCid())
	network := circuit.GetProviderNetwork()
	data.ProviderNetwork = utils.UpdateReferenceAttribute(data.ProviderNetwork, network.GetName(), "", network.GetId())
	circuitType := circuit.GetType()
	data.Type = utils.UpdateReferenceAttribute(data.Type, "", circuitType.GetSlug(), circuitType.GetId())
	data.Status = types.StringValue(string(circuit.Status.GetValue()))
	if account := circuit.ProviderAccount.Get(); account != nil {
		data.ProviderAccount = utils.UpdateReferenceAttribute(data.ProviderAccount, account.GetAccount(), "", account.GetId())
	} else {
		data.ProviderAccount = types.StringNull()
	}
	if tenant := circuit.Tenant.Get(); tenant != nil {
		data.Tenant = utils.UpdateReferenceAttribute(data.Tenant, tenant.GetName(), tenant.GetSlug(), tenant.GetId())
	} else {
		data.Tenant = types.StringNull()
	}
	data.Description = utils.StringFromAPI(circuit.HasDescription(), circuit.GetDescription, data.Description)
	data.Comments = utils.StringFromAPI(circuit.HasComments(), circuit.GetComments, data.Comments)
	data.Tags = utils.PopulateTagsSlugFilteredToOwned(ctx, circuit.HasTags(), circuit.GetTags(), data.Tags)
	data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, data.CustomFields, circuit.GetCustomFields(), diags)
}
