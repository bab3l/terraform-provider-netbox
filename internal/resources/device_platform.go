package resources

import (
	nbschema "github.com/bab3l/terraform-provider-netbox/internal/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
)

// A new device without a platform gets the default platform of its device type.
var devicePlatformInherited = inheritedDefault{name: "platform"}

func devicePlatformAttribute() schema.StringAttribute {
	attribute := nbschema.ReferenceAttributeWithDiffSuppress("platform", "ID or slug of the platform (operating system/software) running on this device. "+
		"NetBox gives a new device without this attribute the default platform of its device type, which is then kept. "+
		"Any other platform is removed from the device if the attribute isn't configured.")
	attribute.Computed = true
	attribute.PlanModifiers = append(attribute.PlanModifiers, devicePlatformInherited.planModifier())
	return attribute
}
