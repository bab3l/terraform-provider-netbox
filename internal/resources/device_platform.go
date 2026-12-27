package resources

import (
	"context"

	nbschema "github.com/bab3l/terraform-provider-netbox/internal/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// A new device without a platform gets the default platform of its device type.
// Only such a platform is kept while the configuration has none, and the private
// state records it as not managed. Any other platform that isn't configured is
// planned for removal, as in v0.2.0 and older, whether it was configured before
// or set outside Terraform.
var devicePlatformManaged = managedAttribute{name: "platform"}

func devicePlatformAttribute() schema.StringAttribute {
	attribute := nbschema.ReferenceAttributeWithDiffSuppress("platform", "ID or slug of the platform (operating system/software) running on this device. "+
		"NetBox gives a new device without this attribute the default platform of its device type, which is then kept. "+
		"Any other platform is removed from the device if the attribute isn't configured.")
	attribute.Computed = true
	attribute.PlanModifiers = append(attribute.PlanModifiers, keepInheritedPlatform{})
	return attribute
}

// recordCreatedPlatform is for Create, with the planned and the resulting value.
func recordCreatedPlatform(ctx context.Context, planned, created types.String, private privateState, diags *diag.Diagnostics) {
	if planned.IsUnknown() && !created.IsNull() {
		devicePlatformManaged.set(ctx, private, false, diags)
	}
}

// forgetInheritedPlatform is for Read and Update: once the platform is configured
// or gone, a later one isn't inherited.
func forgetInheritedPlatform(ctx context.Context, configured bool, current types.String, private privateState, diags *diag.Diagnostics) {
	if (configured || current.IsNull()) && isPlatformInherited(ctx, private, diags) {
		devicePlatformManaged.set(ctx, private, true, diags)
	}
}

func isPlatformInherited(ctx context.Context, private privateState, diags *diag.Diagnostics) bool {
	recorded, getDiags := private.GetKey(ctx, devicePlatformManaged.key())
	diags.Append(getDiags...)
	return string(recorded) == managedFalse
}

type keepInheritedPlatform struct{}

func (keepInheritedPlatform) Description(context.Context) string {
	return "Removes a platform that isn't configured, unless the device got it from its device type."
}

func (m keepInheritedPlatform) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (keepInheritedPlatform) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.ConfigValue.IsNull() {
		return
	}
	if req.State.Raw.IsNull() {
		resp.PlanValue = types.StringUnknown()
		return
	}
	resp.PlanValue = types.StringNull()
	if isPlatformInherited(ctx, req.Private, &resp.Diagnostics) {
		resp.PlanValue = req.StateValue
	}
}
