package resources

import (
	"context"

	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	nbschema "github.com/bab3l/terraform-provider-netbox/internal/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
)

// A new virtual machine takes what isn't configured from its type, if it has one.
var (
	virtualMachineType = newLaterAttribute("virtual_machine_type", netboxversion.VirtualMachineTypes)

	virtualMachinePlatformInherited = inheritedDefault{name: "platform", from: virtualMachineType.name}
	virtualMachineVcpusInherited    = inheritedDefault{name: "vcpus", from: virtualMachineType.name}
	virtualMachineMemoryInherited   = inheritedDefault{name: "memory", from: virtualMachineType.name}
)

const inheritedFromVirtualMachineType = " NetBox gives a new virtual machine without this attribute the default of its `virtual_machine_type`, which is then kept. " +
	"Any other value is removed from the virtual machine if the attribute isn't configured."

func virtualMachinePlatformAttribute() schema.StringAttribute {
	attribute := nbschema.ReferenceAttributeWithDiffSuppress("platform", "ID or slug of the platform (operating system) running on this virtual machine."+inheritedFromVirtualMachineType)
	attribute.Computed = true
	attribute.PlanModifiers = append(attribute.PlanModifiers, virtualMachinePlatformInherited.planModifier())
	return attribute
}

// forgetVirtualMachineDefaults is for Read, where nothing is configured, and
// Update: see inheritedDefault.forget.
func forgetVirtualMachineDefaults(ctx context.Context, config, current *VirtualMachineResourceModel, private privateState, diags *diag.Diagnostics) {
	virtualMachinePlatformInherited.forget(ctx, !config.Platform.IsNull(), current.Platform, private, diags)
	virtualMachineVcpusInherited.forget(ctx, !config.Vcpus.IsNull(), current.Vcpus, private, diags)
	virtualMachineMemoryInherited.forget(ctx, !config.Memory.IsNull(), current.Memory, private, diags)
}

// ModifyPlan refuses attributes that the NetBox release doesn't have.
func (r *VirtualMachineResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	r.requireOwner(ctx, req, resp)
	virtualMachineType.requireRelease(ctx, r.client, req, resp)
}
