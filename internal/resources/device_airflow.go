package resources

import (
	"context"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/choices"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// A new device without an airflow gets the one of its device type, so NetBox
// has a value for many devices whose configuration has none. The state shows
// it, but only a value that Terraform set may be cleared when the configuration
// doesn't have the attribute. As for local_context_data, the private state
// records under this key whether the last apply had it configured.
//
// State from v0.2.0 or older has no record. Those releases never read airflow,
// so there a value in the state is one that was configured.
const airflowManagedKey = "airflow_managed"

func deviceAirflowAttribute() schema.StringAttribute {
	return schema.StringAttribute{
		MarkdownDescription: "Direction of airflow through the device. Valid values: " + choices.ExtensibleList(netbox.AllowedDeviceAirflowValueEnumValues) + ". " +
			"NetBox gives a new device without this attribute the airflow of its device type. " +
			"Removing the attribute clears the airflow if Terraform set it, and keeps one that came from the device type, was set outside Terraform or was imported. " +
			"To clear the airflow in any case, set it to an empty string.",
		Optional:      true,
		Computed:      true,
		PlanModifiers: []planmodifier.String{clearRemovedAirflow{}},
	}
}

// airflowFromAPI returns the airflow for the state. An empty string in the
// configuration means the same as no airflow.
func airflowFromAPI(device *netbox.Device, current types.String) types.String {
	if device.Airflow != nil {
		if value := string(device.Airflow.GetValue()); value != "" {
			return types.StringValue(value)
		}
	}
	if current.ValueString() == "" && !current.IsNull() && !current.IsUnknown() {
		return current
	}
	return types.StringNull()
}

// recordAirflow records whether the applied configuration has an airflow.
func recordAirflow(ctx context.Context, config tfsdk.Config, private privateState, diags *diag.Diagnostics) {
	var configured types.String
	diags.Append(config.GetAttribute(ctx, path.Root("airflow"), &configured)...)
	if diags.HasError() {
		return
	}
	setAirflowManaged(ctx, private, !configured.IsNull(), diags)
}

// updateAirflowRecord is for Read, which found current where the state had prior.
func updateAirflowRecord(ctx context.Context, prior, current types.String, private privateState, diags *diag.Diagnostics) {
	managed, getDiags := private.GetKey(ctx, airflowManagedKey)
	diags.Append(getDiags...)
	switch {
	case current.IsNull():
		// Whatever is set in NetBox next isn't Terraform's, unless an apply sets it.
		setAirflowManaged(ctx, private, false, diags)
	case managed == nil:
		setAirflowManaged(ctx, private, !prior.IsNull(), diags)
	}
}

func setAirflowManaged(ctx context.Context, private privateState, managed bool, diags *diag.Diagnostics) {
	value := managedFalse
	if managed {
		value = managedTrue
	}
	diags.Append(private.SetKey(ctx, airflowManagedKey, []byte(value))...)
}

// clearRemovedAirflow plans null when the attribute was removed from the
// configuration, and otherwise keeps the current value.
type clearRemovedAirflow struct{}

func (clearRemovedAirflow) Description(context.Context) string {
	return "Clears the value when it is removed from the configuration, unless Terraform didn't set it."
}

func (m clearRemovedAirflow) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (clearRemovedAirflow) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.ConfigValue.IsNull() || req.State.Raw.IsNull() {
		return
	}
	managed, diags := req.Private.GetKey(ctx, airflowManagedKey)
	resp.Diagnostics.Append(diags...)
	if string(managed) == managedTrue {
		resp.PlanValue = types.StringNull()
		return
	}
	resp.PlanValue = req.StateValue
}
