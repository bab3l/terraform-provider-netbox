package netboxlookup

import (
	"context"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/diag"
)

// LookupOwnerGroup looks up an owner group by ID or name.
func LookupOwnerGroup(ctx context.Context, client *netbox.APIClient, value string) (*int64, diag.Diagnostics) {
	const resourceName = "Owner group"
	if id, ok := utils.ParseReferenceID(value); ok {
		group, resp, err := client.UsersAPI.UsersOwnerGroupsRetrieve(ctx, id).Execute()
		return retrievedID(resourceName, id, group, resp, err)
	}
	list, resp, err := client.UsersAPI.UsersOwnerGroupsList(ctx).Name([]string{value}).Execute()
	return listedID(resourceName, value, list.GetResults(), resp, err)
}

// LookupOwner looks up an owner by ID or name.
func LookupOwner(ctx context.Context, client *netbox.APIClient, value string) (*int64, diag.Diagnostics) {
	const resourceName = "Owner"
	if id, ok := utils.ParseReferenceID(value); ok {
		owner, resp, err := client.UsersAPI.UsersOwnersRetrieve(ctx, id).Execute()
		return retrievedID(resourceName, id, owner, resp, err)
	}
	list, resp, err := client.UsersAPI.UsersOwnersList(ctx).Name([]string{value}).Execute()
	return listedID(resourceName, value, list.GetResults(), resp, err)
}
