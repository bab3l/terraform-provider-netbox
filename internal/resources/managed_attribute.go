package resources

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// managedAttribute is an optional attribute whose value in NetBox may
// come from Terraform or from elsewhere. The state holds it in both cases. Only
// the first may be cleared when the configuration doesn't have the attribute, so
// the private state records whether the last apply had it configured.
//
// Nothing is recorded in state written by v0.2.0 or older and after an import,
// until the resource is updated. Terraform discards private state planned
// without a change, so a plan can't record it.
type managedAttribute struct {
	name string
	// newlyRead is for an attribute that v0.2.0 and older never read from
	// NetBox. What their state has was configured.
	newlyRead bool
	// inheritedFrom is a reference that decides the value while it is set.
	inheritedFrom string
	// reset is what a removed attribute becomes, instead of null.
	reset attr.Value
	// warning is shown when a value is kept because nothing is recorded.
	warning string
}

const (
	managedTrue  = "true"
	managedFalse = "false"
)

// privateState is the private state of any request or response.
type privateState interface {
	GetKey(ctx context.Context, key string) ([]byte, diag.Diagnostics)
	SetKey(ctx context.Context, key string, value []byte) diag.Diagnostics
}

func (a managedAttribute) key() string { return a.name + "_managed" }

func (a managedAttribute) set(ctx context.Context, private privateState, managed bool, diags *diag.Diagnostics) {
	value := managedFalse
	if managed {
		value = managedTrue
	}
	diags.Append(private.SetKey(ctx, a.key(), []byte(value))...)
}

// recordApplied is for Create and Update.
func (a managedAttribute) recordApplied(ctx context.Context, config tfsdk.Config, private privateState, diags *diag.Diagnostics) {
	var configured attr.Value
	diags.Append(config.GetAttribute(ctx, path.Root(a.name), &configured)...)
	if diags.HasError() {
		return
	}
	a.set(ctx, private, !configured.IsNull(), diags)
}

// recordRead is for Read, which found current where the state had prior. Once
// the value is gone from NetBox, whatever is set there next isn't Terraform's,
// unless an apply sets it again.
func (a managedAttribute) recordRead(ctx context.Context, prior, current attr.Value, private privateState, diags *diag.Diagnostics) {
	managed, getDiags := private.GetKey(ctx, a.key())
	diags.Append(getDiags...)
	switch {
	case current.IsNull():
		if string(managed) == managedTrue {
			a.set(ctx, private, false, diags)
		}
	case managed == nil && a.newlyRead:
		a.set(ctx, private, !prior.IsNull(), diags)
	}
}

// isManaged returns whether Terraform is known to have set the value.
func (a managedAttribute) isManaged(ctx context.Context, private privateState, diags *diag.Diagnostics) bool {
	managed, getDiags := private.GetKey(ctx, a.key())
	diags.Append(getDiags...)
	return string(managed) == managedTrue
}

// planModifier plans null, or the reset value, when the attribute was removed
// from the configuration and Terraform had set it. Otherwise it keeps the current
// value. That includes null: if it became unknown, a change that another plan
// modifier takes back, such as the formatting of JSON, would still plan an
// update.
func (a managedAttribute) planModifier() clearRemoved { return clearRemoved{a} }

type clearRemoved struct{ attribute managedAttribute }

func (clearRemoved) Description(context.Context) string {
	return "Clears or resets the value when it is removed from the configuration, unless it was set outside Terraform."
}

func (m clearRemoved) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m clearRemoved) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.ConfigValue.IsNull() || req.State.Raw.IsNull() || m.inherited(ctx, req.Config, &resp.Diagnostics) {
		return
	}
	reset, hasReset := m.attribute.reset.(types.String)
	if hasReset && req.StateValue.IsNull() {
		return // An update may set it.
	}
	if m.attribute.isManaged(ctx, req.Private, &resp.Diagnostics) {
		resp.PlanValue = types.StringNull()
		if hasReset {
			resp.PlanValue = reset
		}
		return
	}
	resp.PlanValue = req.StateValue
	if m.attribute.warning == "" || req.StateValue.IsNull() {
		return
	}
	if recorded, _ := req.Private.GetKey(ctx, m.attribute.key()); recorded == nil {
		resp.Diagnostics.AddAttributeWarning(req.Path, m.attribute.name+" is not in the configuration and is kept", m.attribute.warning)
	}
}

func (m clearRemoved) PlanModifyBool(ctx context.Context, req planmodifier.BoolRequest, resp *planmodifier.BoolResponse) {
	if !req.ConfigValue.IsNull() || req.State.Raw.IsNull() || m.inherited(ctx, req.Config, &resp.Diagnostics) {
		return
	}
	reset, hasReset := m.attribute.reset.(types.Bool)
	switch {
	case !m.attribute.isManaged(ctx, req.Private, &resp.Diagnostics):
		resp.PlanValue = req.StateValue
	case hasReset:
		resp.PlanValue = reset
	default:
		resp.PlanValue = types.BoolNull()
	}
}

func (m clearRemoved) PlanModifySet(ctx context.Context, req planmodifier.SetRequest, resp *planmodifier.SetResponse) {
	if !req.ConfigValue.IsNull() || req.State.Raw.IsNull() || m.inherited(ctx, req.Config, &resp.Diagnostics) {
		return
	}
	reset, hasReset := m.attribute.reset.(types.Set)
	switch {
	case hasReset && req.StateValue.IsNull():
		return // An update reads it.
	case !m.attribute.isManaged(ctx, req.Private, &resp.Diagnostics):
		resp.PlanValue = req.StateValue
	case hasReset:
		resp.PlanValue = reset
	default:
		resp.PlanValue = types.SetNull(req.StateValue.ElementType(ctx))
	}
}

func (m clearRemoved) PlanModifyFloat64(ctx context.Context, req planmodifier.Float64Request, resp *planmodifier.Float64Response) {
	if !req.ConfigValue.IsNull() || req.State.Raw.IsNull() || m.inherited(ctx, req.Config, &resp.Diagnostics) {
		return
	}
	resp.PlanValue = req.StateValue
	if m.attribute.isManaged(ctx, req.Private, &resp.Diagnostics) {
		resp.PlanValue = types.Float64Null()
	}
}

func (m clearRemoved) PlanModifyInt64(ctx context.Context, req planmodifier.Int64Request, resp *planmodifier.Int64Response) {
	if !req.ConfigValue.IsNull() || req.State.Raw.IsNull() || m.inherited(ctx, req.Config, &resp.Diagnostics) {
		return
	}
	resp.PlanValue = req.StateValue
	if m.attribute.isManaged(ctx, req.Private, &resp.Diagnostics) {
		resp.PlanValue = types.Int64Null()
	}
}

// inherited returns whether another object decides the value.
func (m clearRemoved) inherited(ctx context.Context, config tfsdk.Config, diags *diag.Diagnostics) bool {
	if m.attribute.inheritedFrom == "" {
		return false
	}
	var reference types.String
	diags.Append(config.GetAttribute(ctx, path.Root(m.attribute.inheritedFrom), &reference)...)
	return !reference.IsNull()
}
