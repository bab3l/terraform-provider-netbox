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

// inheritedDefault is an attribute that v0.2.0 and older read from NetBox, and
// that NetBox fills in when it creates an object without it, from the type the
// object has. Only such a value is kept while the configuration has none, and
// the private state records it as not managed. Any other value that isn't
// configured is planned for removal, as in v0.2.0 and older, whether it was
// configured before or set outside Terraform.
type inheritedDefault struct {
	name string
	// from is the attribute with the type, if objects can do without one.
	from string
}

func (d inheritedDefault) managed() managedAttribute { return managedAttribute{name: d.name} }

// recordCreated is for Create, with the planned and the resulting value.
func (d inheritedDefault) recordCreated(ctx context.Context, planned, created attr.Value, private privateState, diags *diag.Diagnostics) {
	if planned.IsUnknown() && !created.IsNull() {
		d.managed().set(ctx, private, false, diags)
	}
}

// forget is for Read and Update: once the value is configured or gone, a later
// one isn't inherited.
func (d inheritedDefault) forget(ctx context.Context, configured bool, current attr.Value, private privateState, diags *diag.Diagnostics) {
	if (configured || current.IsNull()) && d.isInherited(ctx, private, diags) {
		d.managed().set(ctx, private, true, diags)
	}
}

func (d inheritedDefault) isInherited(ctx context.Context, private privateState, diags *diag.Diagnostics) bool {
	recorded, getDiags := private.GetKey(ctx, d.managed().key())
	diags.Append(getDiags...)
	return string(recorded) == managedFalse
}

// isExpected returns whether NetBox may fill in the value of a new object.
func (d inheritedDefault) isExpected(ctx context.Context, config tfsdk.Config, diags *diag.Diagnostics) bool {
	if d.from == "" {
		return true
	}
	var from types.String
	diags.Append(config.GetAttribute(ctx, path.Root(d.from), &from)...)
	return !from.IsNull()
}

// planModifier plans an attribute that isn't configured. The attribute must be
// computed.
func (d inheritedDefault) planModifier() keepInherited { return keepInherited{d} }

type keepInherited struct{ attribute inheritedDefault }

func (keepInherited) Description(context.Context) string {
	return "Removes a value that isn't configured, unless NetBox took it from the object's type."
}

func (m keepInherited) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m keepInherited) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.ConfigValue.IsNull() {
		resp.PlanValue = planInherited(ctx, m.attribute, req.Config, req.State, req.Private, req.StateValue, types.StringNull(), types.StringUnknown(), &resp.Diagnostics)
	}
}

func (m keepInherited) PlanModifyFloat64(ctx context.Context, req planmodifier.Float64Request, resp *planmodifier.Float64Response) {
	if req.ConfigValue.IsNull() {
		resp.PlanValue = planInherited(ctx, m.attribute, req.Config, req.State, req.Private, req.StateValue, types.Float64Null(), types.Float64Unknown(), &resp.Diagnostics)
	}
}

func (m keepInherited) PlanModifyInt64(ctx context.Context, req planmodifier.Int64Request, resp *planmodifier.Int64Response) {
	if req.ConfigValue.IsNull() {
		resp.PlanValue = planInherited(ctx, m.attribute, req.Config, req.State, req.Private, req.StateValue, types.Int64Null(), types.Int64Unknown(), &resp.Diagnostics)
	}
}

func planInherited[T attr.Value](ctx context.Context, d inheritedDefault, config tfsdk.Config, state tfsdk.State, private privateState, current, null, unknown T, diags *diag.Diagnostics) T {
	if state.Raw.IsNull() {
		if d.isExpected(ctx, config, diags) {
			return unknown
		}
		return null
	}
	if d.isInherited(ctx, private, diags) {
		return current
	}
	return null
}
