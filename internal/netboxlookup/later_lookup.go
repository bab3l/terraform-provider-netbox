package netboxlookup

import (
	"context"
	"net/http"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/diag"
)

// LookupRackGroup looks up a rack group by ID, slug or name.
func LookupRackGroup(ctx context.Context, client *netbox.APIClient, value string) (*int64, diag.Diagnostics) {
	return GenericLookup(ctx, value, LookupConfig[*netbox.RackGroup]{
		ResourceName: "Rack group",
		RetrieveByID: func(ctx context.Context, id int64) (*netbox.RackGroup, *http.Response, error) {
			return client.DcimAPI.DcimRackGroupsRetrieve(ctx, id).Execute()
		},
		ListBySlug: func(ctx context.Context, slug string) ([]*netbox.RackGroup, *http.Response, error) {
			list, resp, err := client.DcimAPI.DcimRackGroupsList(ctx).Slug([]string{slug}).Execute()
			if err == nil && len(list.Results) == 0 {
				list, resp, err = client.DcimAPI.DcimRackGroupsList(ctx).Name([]string{slug}).Execute()
			}
			return pointers(list.GetResults()), resp, err
		},
	})
}

// LookupVirtualMachineType looks up a virtual machine type by ID, slug or name.
func LookupVirtualMachineType(ctx context.Context, client *netbox.APIClient, value string) (*int64, diag.Diagnostics) {
	return GenericLookup(ctx, value, LookupConfig[*netbox.VirtualMachineType]{
		ResourceName: "Virtual machine type",
		RetrieveByID: func(ctx context.Context, id int64) (*netbox.VirtualMachineType, *http.Response, error) {
			return client.VirtualizationAPI.VirtualizationVirtualMachineTypesRetrieve(ctx, id).Execute()
		},
		ListBySlug: func(ctx context.Context, slug string) ([]*netbox.VirtualMachineType, *http.Response, error) {
			list, resp, err := client.VirtualizationAPI.VirtualizationVirtualMachineTypesList(ctx).Slug([]string{slug}).Execute()
			if err == nil && len(list.Results) == 0 {
				list, resp, err = client.VirtualizationAPI.VirtualizationVirtualMachineTypesList(ctx).Name([]string{slug}).Execute()
			}
			return pointers(list.GetResults()), resp, err
		},
	})
}

// LookupCableBundle looks up a cable bundle by ID or name.
func LookupCableBundle(ctx context.Context, client *netbox.APIClient, value string) (*int64, diag.Diagnostics) {
	const resourceName = "Cable bundle"
	if id, ok := utils.ParseReferenceID(value); ok {
		bundle, resp, err := client.DcimAPI.DcimCableBundlesRetrieve(ctx, id).Execute()
		return retrievedID(resourceName, id, bundle, resp, err)
	}
	list, resp, err := client.DcimAPI.DcimCableBundlesList(ctx).Name([]string{value}).Execute()
	return listedID(resourceName, value, list.GetResults(), resp, err)
}

func pointers[T any](values []T) []*T {
	result := make([]*T, len(values))
	for i := range values {
		result[i] = &values[i]
	}
	return result
}
