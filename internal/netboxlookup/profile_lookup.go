package netboxlookup

import (
	"context"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/diag"
)

// LookupModuleTypeProfile looks up a module type profile by ID or name.
func LookupModuleTypeProfile(ctx context.Context, client *netbox.APIClient, value string) (*int64, diag.Diagnostics) {
	const resourceName = "Module type profile"
	if id, ok := utils.ParseReferenceID(value); ok {
		profile, resp, err := client.DcimAPI.DcimModuleTypeProfilesRetrieve(ctx, id).Execute()
		return retrievedID(resourceName, id, profile, resp, err)
	}
	list, resp, err := client.DcimAPI.DcimModuleTypeProfilesList(ctx).Name([]string{value}).Execute()
	return listedID(resourceName, value, list.GetResults(), resp, err)
}

// LookupConfigContextProfile looks up a config context profile by ID or name.
func LookupConfigContextProfile(ctx context.Context, client *netbox.APIClient, value string) (*int64, diag.Diagnostics) {
	const resourceName = "Config context profile"
	if id, ok := utils.ParseReferenceID(value); ok {
		profile, resp, err := utils.DecodeTagSlugs(client.ExtrasAPI.ExtrasConfigContextProfilesRetrieve(ctx, id).Execute())
		return retrievedID(resourceName, id, profile, resp, err)
	}
	list, resp, err := utils.DecodeTagSlugs(client.ExtrasAPI.ExtrasConfigContextProfilesList(ctx).Name([]string{value}).Execute())
	return listedID(resourceName, value, list.GetResults(), resp, err)
}
