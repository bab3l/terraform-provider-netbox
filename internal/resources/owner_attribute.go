package resources

import (
	"context"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxlookup"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// NetBox 4.5 added an owner to most objects. Every resource for such an object
// has the attribute through what is in this file:
//
//   - its struct embeds ownedResource, or its ModifyPlan calls requireOwner;
//   - its model embeds OwnerModel, and its schema has ownerAttribute;
//   - Create and Update call setOwner on the request and ownerApplied on the
//     result, and Read calls ownerRead.
//
// ImportState leaves the attribute null, and the Read that follows adds it.
var ownerManaged = newLaterAttribute("owner", netboxversion.Owners)

func ownerAttribute() schema.StringAttribute {
	return ownerManaged.reference("ID or name of the owner of the object, which `netbox_owner` manages.")
}

// ownedResource is a resource for an object that can have an owner.
type ownedResource struct {
	client *netbox.APIClient
}

// ModifyPlan refuses an owner for a NetBox release without owners.
func (r *ownedResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	r.requireOwner(ctx, req, resp)
}

// requireOwner is for resources with a ModifyPlan of their own.
func (r *ownedResource) requireOwner(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	ownerManaged.requireRelease(ctx, r.client, req, resp)
}

// OwnerModel holds the owner of an object.
type OwnerModel struct {
	Owner types.String `tfsdk:"owner"`
}

// setOwner writes the planned owner to a request. The state is null for Create.
func (m *OwnerModel) setOwner(ctx context.Context, client *netbox.APIClient, field *netbox.NullableInt64, state types.String, diags *diag.Diagnostics) {
	setReference(ctx, client, field, m.Owner, state, netboxlookup.LookupOwner, diags)
}

// ownerApplied takes the owner from the object that Create or Update returned.
func (m *OwnerModel) ownerApplied(ctx context.Context, owner netbox.NullableBriefOwner, config tfsdk.Config, private privateState, diags *diag.Diagnostics) {
	m.refreshOwner(owner)
	ownerManaged.recordApplied(ctx, config, private, diags)
}

// ownerRead takes the owner from the object that Read found. The model must
// still have the owner of the state.
func (m *OwnerModel) ownerRead(ctx context.Context, owner netbox.NullableBriefOwner, private privateState, diags *diag.Diagnostics) {
	prior := m.Owner
	m.refreshOwner(owner)
	ownerManaged.recordRead(ctx, prior, m.Owner, private, diags)
}

func (m *OwnerModel) refreshOwner(owner netbox.NullableBriefOwner) {
	o := owner.Get()
	m.Owner = utils.UpdateOptionalReferenceAttribute(m.Owner, o != nil, o.GetName(), "", o.GetId())
}
