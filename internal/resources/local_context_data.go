package resources

import (
	"context"

	"github.com/bab3l/terraform-provider-netbox/internal/planmodifiers"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// The state holds local_context_data whether Terraform or somebody else set it.
// Only the first may be cleared when the configuration doesn't have the
// attribute, so the private state records under this key whether the last apply
// had it configured: true or false.
//
// Nothing is recorded in state written by v0.2.0 or older and after an import,
// until the resource is updated. Terraform discards private state planned
// without a change, so a plan can't record it.
const (
	localContextDataManagedKey = "local_context_data_managed"
	managedTrue                = "true"
	managedFalse               = "false"
)

// privateState is the private state of any request or response.
type privateState interface {
	GetKey(ctx context.Context, key string) ([]byte, diag.Diagnostics)
	SetKey(ctx context.Context, key string, value []byte) diag.Diagnostics
}

// localContextDataAttribute returns the local_context_data attribute of a device
// or virtual machine.
func localContextDataAttribute(object string) schema.StringAttribute {
	return schema.StringAttribute{
		MarkdownDescription: "Local config context data for this " + object + ", serialized as JSON. " +
			"Removing the attribute clears the data in NetBox if Terraform set it, and keeps data that was set outside Terraform. " +
			"Data that was imported, or last applied with provider version 0.2.0 or older, is also kept until Terraform has updated the " + object + " with the attribute configured. " +
			"To clear the data in any case, apply `jsonencode({})` before removing the attribute.",
		Optional: true,
		Computed: true,
		PlanModifiers: []planmodifier.String{
			clearRemovedLocalContextData{},
			planmodifiers.IgnoreJSONFormatting(),
		},
	}
}

// recordLocalContextData records whether the applied configuration has
// local_context_data.
func recordLocalContextData(ctx context.Context, config tfsdk.Config, private privateState, diags *diag.Diagnostics) {
	var configured types.String
	diags.Append(config.GetAttribute(ctx, path.Root("local_context_data"), &configured)...)
	if diags.HasError() {
		return
	}
	value := managedTrue
	if configured.IsNull() {
		value = managedFalse
	}
	diags.Append(private.SetKey(ctx, localContextDataManagedKey, []byte(value))...)
}

// forgetClearedLocalContextData is for Read. Once the data is gone from NetBox,
// whatever is set there next isn't Terraform's, unless an apply sets it again.
func forgetClearedLocalContextData(ctx context.Context, current types.String, private privateState, diags *diag.Diagnostics) {
	if !current.IsNull() {
		return
	}
	managed, getDiags := private.GetKey(ctx, localContextDataManagedKey)
	diags.Append(getDiags...)
	if string(managed) == managedTrue {
		diags.Append(private.SetKey(ctx, localContextDataManagedKey, []byte(managedFalse))...)
	}
}

// clearLocalContextData adds the null that clears the data to the fields of an
// update. The generated request type leaves a null out.
func clearLocalContextData(fields map[string]interface{}, plan, state types.String) {
	if plan.IsNull() && !state.IsNull() {
		fields["local_context_data"] = nil
	}
}

// clearRemovedLocalContextData plans null when the attribute was removed from the
// configuration, and otherwise keeps the current value, as UseStateForUnknown
// does.
type clearRemovedLocalContextData struct{}

func (clearRemovedLocalContextData) Description(context.Context) string {
	return "Clears the value when it is removed from the configuration, unless it was set outside Terraform."
}

func (m clearRemovedLocalContextData) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (clearRemovedLocalContextData) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.ConfigValue.IsNull() || req.StateValue.IsNull() {
		return
	}
	managed, diags := req.Private.GetKey(ctx, localContextDataManagedKey)
	resp.Diagnostics.Append(diags...)
	if string(managed) == managedTrue {
		resp.PlanValue = types.StringNull()
		return
	}
	resp.PlanValue = req.StateValue
	if managed == nil {
		resp.Diagnostics.AddAttributeWarning(req.Path, "local_context_data is not in the configuration and is kept",
			"NetBox has local context data for this object. After an import or an upgrade from provider version 0.2.0 or older, "+
				"the provider can't tell whether it was removed from the configuration or set outside Terraform, so it doesn't change it.\n\n"+
				"To clear it, apply local_context_data = jsonencode({}) once and then remove the attribute. "+
				"If it was set outside Terraform, there is nothing to do: the warning disappears the next time Terraform updates this object.")
	}
}
