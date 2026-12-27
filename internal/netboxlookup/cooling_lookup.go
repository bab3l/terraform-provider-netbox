package netboxlookup

import (
	"context"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/diag"
)

// LookupCoolingSource looks up a cooling source by ID or name. A name is only
// unique within a site.
func LookupCoolingSource(ctx context.Context, client *netbox.APIClient, value string) (*int64, diag.Diagnostics) {
	const resourceName = "Cooling source"
	if id, ok := utils.ParseReferenceID(value); ok {
		source, resp, err := client.DcimAPI.DcimCoolingSourcesRetrieve(ctx, id).Execute()
		return retrievedID(resourceName, id, source, resp, err)
	}
	list, resp, err := client.DcimAPI.DcimCoolingSourcesList(ctx).Name([]string{value}).Execute()
	return listedID(resourceName, value, list.GetResults(), resp, err)
}
