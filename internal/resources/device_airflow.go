package resources

import (
	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/choices"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// A new device without an airflow gets the one of its device type, so NetBox
// has a value for many devices whose configuration has none.
var deviceAirflowManaged = managedAttribute{name: "airflow", newlyRead: true}

func deviceAirflowAttribute() schema.StringAttribute {
	return schema.StringAttribute{
		MarkdownDescription: "Direction of airflow through the device. Valid values: " + choices.ExtensibleList(netbox.AllowedDeviceAirflowValueEnumValues) + ". " +
			"NetBox gives a new device without this attribute the airflow of its device type. " +
			"Removing the attribute clears the airflow if Terraform set it, and keeps one that came from the device type, was set outside Terraform or was imported. " +
			"To clear the airflow in any case, set it to an empty string.",
		Optional:      true,
		Computed:      true,
		PlanModifiers: []planmodifier.String{deviceAirflowManaged.planModifier()},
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
