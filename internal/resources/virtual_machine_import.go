package resources

import (
	"context"
	"strconv"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// importedSite returns the site of an imported virtual machine, or null if NetBox
// took it from the cluster. The site is then usually not configured, and Read
// leaves it out as well.
//
// NetBox does that for a cluster whose scope is a site or a location.
func (r *VirtualMachineResource) importedSite(ctx context.Context, vm *netbox.VirtualMachine) types.String {
	site := vm.Site.Get()
	if site == nil {
		return types.StringNull()
	}
	if cluster := vm.Cluster.Get(); cluster != nil {
		found, httpResp, err := r.client.VirtualizationAPI.VirtualizationClustersRetrieve(ctx, cluster.GetId()).Execute()
		defer utils.CloseResponseBody(httpResp)
		if err != nil {
			return types.StringNull() // The next apply writes a configured site to the state.
		}
		if scope := found.GetScopeType(); scope == "dcim.site" || scope == "dcim.location" {
			return types.StringNull()
		}
	}
	return types.StringValue(strconv.FormatInt(site.GetId(), 10))
}
