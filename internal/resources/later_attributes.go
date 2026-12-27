package resources

import (
	"context"
	"slices"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	nbschema "github.com/bab3l/terraform-provider-netbox/internal/schema"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// laterAttribute is a relation that a later NetBox release added to objects the
// provider already managed. Existing configurations don't have it, but the
// objects may, so it is only sent when it is configured or removed, and a value
// that was set outside Terraform is kept.
type laterAttribute struct {
	managedAttribute
	capability netboxversion.Capability
}

func newLaterAttribute(name string, capability netboxversion.Capability) laterAttribute {
	return laterAttribute{managedAttribute{name: name, newlyRead: true}, capability}
}

func (a laterAttribute) describe(description string) string {
	return description + " Removing the attribute clears the value if Terraform set it, and keeps one that was set outside Terraform or was imported. " +
		"Requires NetBox " + a.capability.Since().String() + " or later."
}

// reference returns the schema of a reference to one object.
func (a laterAttribute) reference(description string) schema.StringAttribute {
	attribute := nbschema.ReferenceAttributeWithDiffSuppress(a.name, a.describe(description))
	attribute.Computed = true
	attribute.PlanModifiers = append(attribute.PlanModifiers, a.planModifier())
	return attribute
}

// idSet returns the schema of a set of object IDs.
func (a laterAttribute) idSet(description string) schema.SetAttribute {
	return schema.SetAttribute{
		MarkdownDescription: a.describe(description),
		ElementType:         types.Int64Type,
		Optional:            true,
		Computed:            true,
		PlanModifiers:       []planmodifier.Set{a.planModifier()},
	}
}

// requireRelease is for ModifyPlan. It refuses an attribute that is configured
// for a NetBox release without it.
func (a laterAttribute) requireRelease(ctx context.Context, client *netbox.APIClient, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return // destroy
	}
	var configured attr.Value
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(a.name), &configured)...)
	if !resp.Diagnostics.HasError() && !configured.IsNull() {
		netboxversion.Require(client, a.capability, path.Root(a.name), &resp.Diagnostics)
	}
}

// sendLater returns whether a request must mention an attribute: to set it, or to
// clear one that was removed. The state is null for Create.
func sendLater(plan, state attr.Value) bool {
	return utils.IsSet(plan) || plan.IsNull() && !state.IsNull()
}

// setReference writes a reference to a request. The state is null for Create.
func setReference(
	ctx context.Context,
	client *netbox.APIClient,
	field *netbox.NullableInt64,
	plan, state types.String,
	lookup func(context.Context, *netbox.APIClient, string) (*int64, diag.Diagnostics),
	diags *diag.Diagnostics,
) {
	switch {
	case utils.IsSet(plan):
		id, lookupDiags := lookup(ctx, client, plan.ValueString())
		diags.Append(lookupDiags...)
		field.Set(id)
	case plan.IsNull() && !state.IsNull():
		field.Set(nil)
	}
}

// setIDs writes a set of IDs to a request. The state is null for Create.
func setIDs(ctx context.Context, field *[]int64, plan, state types.Set, diags *diag.Diagnostics) {
	switch {
	case utils.IsSet(plan):
		ids := make([]int64, 0, len(plan.Elements()))
		diags.Append(plan.ElementsAs(ctx, &ids, false)...)
		slices.Sort(ids)
		*field = ids
	case plan.IsNull() && !state.IsNull():
		*field = []int64{}
	}
}

// idsFromAPI returns the IDs of related objects. No objects are null, unless the
// attribute was written as an empty set.
func idsFromAPI[T any, P interface {
	*T
	GetId() int64
}](objects []T, current types.Set) types.Set {
	if len(objects) == 0 && (!utils.IsSet(current) || len(current.Elements()) > 0) {
		return types.SetNull(types.Int64Type)
	}
	ids := make([]attr.Value, len(objects))
	for i := range objects {
		ids[i] = types.Int64Value(P(&objects[i]).GetId())
	}
	return types.SetValueMust(types.Int64Type, ids)
}
