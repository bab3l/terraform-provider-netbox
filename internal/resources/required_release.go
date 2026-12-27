package resources

import (
	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

// requireRelease is for the ModifyPlan of a resource whose objects older NetBox
// releases don't have. The plan then says which release is needed, where the
// apply would only get a 404. The error is shown for the required attribute.
func requireRelease(client *netbox.APIClient, capability netboxversion.Capability, attribute string, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return // Nothing to refuse when the resource is destroyed.
	}
	netboxversion.Require(client, capability, path.Root(attribute), &resp.Diagnostics)
}
