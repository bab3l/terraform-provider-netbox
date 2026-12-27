// Package netboxlookup provides generic lookup utilities for Netbox resources.
//
// This package uses Go generics to provide a consistent pattern for looking up
// Netbox resources by ID or slug, reducing code duplication across resources.

package netboxlookup

import (
	"context"
	"fmt"
	"net/http"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/diag"
)

const unknownErrorMsg = "unknown error"

// LookupReferenceID looks up a reference value (ID or slug) and returns the resolved ID.
// If the resourceType is not supported, it returns 0 with no diagnostics.
func LookupReferenceID(ctx context.Context, client *netbox.APIClient, resourceType, value string) (int64, diag.Diagnostics) {
	if value == "" {
		return 0, nil
	}

	switch resourceType {
	case "tenant":
		return GenericLookupID(ctx, value, TenantLookupConfig(client), func(t *netbox.Tenant) int64 {
			return t.GetId()
		})
	case "tenant_group":
		return LookupTenantGroupID(ctx, client, value)
	case "region":
		return LookupRegionID(ctx, client, value)
	case "site_group":
		return LookupSiteGroupID(ctx, client, value)
	case "site":
		return GenericLookupID(ctx, value, SiteLookupConfig(client), func(s *netbox.Site) int64 {
			return s.GetId()
		})
	case "location":
		return LookupLocationID(ctx, client, value)
	case "rack":
		return GenericLookupID(ctx, value, RackLookupConfig(client), func(r *netbox.Rack) int64 {
			return r.GetId()
		})
	case "device":
		return GenericLookupID(ctx, value, DeviceLookupConfig(client), func(d *netbox.Device) int64 {
			return d.GetId()
		})
	case "device_type":
		return GenericLookupID(ctx, value, DeviceTypeLookupConfig(client), func(dt *netbox.DeviceType) int64 {
			return dt.GetId()
		})
	case "device_role":
		return GenericLookupID(ctx, value, DeviceRoleLookupConfig(client), func(dr *netbox.DeviceRole) int64 {
			return dr.GetId()
		})
	case "platform":
		return GenericLookupID(ctx, value, PlatformLookupConfig(client), func(p *netbox.Platform) int64 {
			return p.GetId()
		})
	case "virtual_machine":
		return GenericLookupID(ctx, value, VirtualMachineLookupConfig(client), func(vm *netbox.VirtualMachine) int64 {
			return vm.GetId()
		})
	case "cluster":
		return GenericLookupID(ctx, value, ClusterLookupConfig(client), func(c *netbox.Cluster) int64 {
			return c.GetId()
		})
	case "vlan":
		return GenericLookupID(ctx, value, VLANLookupConfig(client), func(v *netbox.VLAN) int64 {
			return v.GetId()
		})
	case "vlan_group":
		return GenericLookupID(ctx, value, VLANGroupLookupConfig(client), func(vg *netbox.VLANGroup) int64 {
			return vg.GetId()
		})
	case "vrf":
		return GenericLookupID(ctx, value, VRFLookupConfig(client), func(v *netbox.VRF) int64 {
			return v.GetId()
		})
	case "manufacturer":
		return GenericLookupID(ctx, value, ManufacturerLookupConfig(client), func(m *netbox.Manufacturer) int64 {
			return m.GetId()
		})
	case "module_type":
		return GenericLookupID(ctx, value, ModuleTypeLookupConfig(client), func(mt *netbox.ModuleType) int64 {
			return mt.GetId()
		})
	case "circuit":
		return GenericLookupID(ctx, value, CircuitLookupConfig(client), func(c *netbox.Circuit) int64 {
			return c.GetId()
		})
	case "provider":
		return GenericLookupID(ctx, value, ProviderLookupConfig(client), func(p *netbox.Provider) int64 {
			return p.GetId()
		})
	case "rir":
		return GenericLookupID(ctx, value, RIRLookupConfig(client), func(r *netbox.RIR) int64 {
			return r.GetId()
		})
	case "role":
		return GenericLookupID(ctx, value, RoleLookupConfig(client), func(r *netbox.Role) int64 {
			return r.GetId()
		})
	case "inventory_item_role":
		return GenericLookupID(ctx, value, InventoryItemRoleLookupConfig(client), func(r *netbox.InventoryItemRole) int64 {
			return r.GetId()
		})
	case "power_panel":
		return GenericLookupID(ctx, value, PowerPanelLookupConfig(client), func(p *netbox.PowerPanel) int64 {
			return p.GetId()
		})
	case "contact_group":
		return LookupContactGroupID(ctx, client, value)
	case "wireless_lan_group":
		return GenericLookupID(ctx, value, WirelessLANGroupLookupConfig(client), func(wg *netbox.WirelessLANGroup) int64 {
			return wg.GetId()
		})
	case "user":
		return GenericLookupID(ctx, value, UserLookupConfig(client), func(u *netbox.User) int64 {
			return u.GetId()
		})
	case "config_template":
		return GenericLookupID(ctx, value, ConfigTemplateLookupConfig(client), func(ct *netbox.ConfigTemplate) int64 {
			return ct.GetId()
		})
	case "rack_role":
		return GenericLookupID(ctx, value, RackRoleLookupConfig(client), func(r *netbox.RackRole) int64 {
			return r.GetId()
		})
	case "rack_type":
		return GenericLookupID(ctx, value, RackTypeLookupConfig(client), func(r *netbox.RackType) int64 {
			return r.GetId()
		})
	default:
		return 0, nil
	}

}

// =====================================================
// GENERIC LOOKUP INFRASTRUCTURE
// =====================================================

// withID is implemented by every full NetBox object of the SDK.
type withID interface {
	GetId() int64
}

// LookupConfig defines how to look up a specific Netbox resource type.
// Use this with GenericLookup to create type-safe lookup functions.
type LookupConfig[TFull withID] struct {
	// ResourceName is used in error messages (e.g., "Manufacturer", "Site")
	ResourceName string

	// RetrieveByID fetches a resource by its numeric ID
	RetrieveByID func(ctx context.Context, id int64) (TFull, *http.Response, error)

	// ListBySlug fetches resources matching a slug filter
	// Returns a slice of results (may be empty)
	ListBySlug func(ctx context.Context, slug string) ([]TFull, *http.Response, error)
}

// allDigitsHint explains, when NetBox has no object with an ID, that the
// reference was read as an ID because it consists of digits only. There is no
// fallback to the slug or name: it could pick another object than the ID meant.
func allDigitsHint(resp *http.Response) string {
	if resp == nil || resp.StatusCode != http.StatusNotFound {
		return ""
	}
	return ". A reference that is only digits, up to 2147483647, is always read as an ID; " +
		"if this is the object's slug or name, use its ID instead"
}

// GenericLookup performs a lookup by ID or slug using the provided config.
// Whether a value is an ID or a slug is decided by utils.ParseReferenceID; a slug
// is never looked up as an ID.
//
// Returns the primary key, which is how API create/update calls reference the
// object: names are often not unique (racks per site, VLANs per site or group,
// devices per site and tenant, IP addresses per VRF).
func GenericLookup[TFull withID](
	ctx context.Context,
	value string,
	config LookupConfig[TFull],
) (*int64, diag.Diagnostics) {
	if id, ok := utils.ParseReferenceID(value); ok {
		// Lookup by ID
		resource, resp, err := config.RetrieveByID(ctx, id)
		defer utils.CloseResponseBody(resp)
		if err != nil || resp.StatusCode != 200 {
			errMsg := unknownErrorMsg
			if err != nil {
				errMsg = err.Error()
			}
			return nil, diag.Diagnostics{diag.NewErrorDiagnostic(
				config.ResourceName+" lookup failed",
				fmt.Sprintf("Could not find %s with ID %d: %s%s", config.ResourceName, id, errMsg, allDigitsHint(resp)),
			)}
		}
		result := resource.GetId()
		return &result, nil
	}

	// Lookup by slug
	resources, resp, err := config.ListBySlug(ctx, value)
	defer utils.CloseResponseBody(resp)
	if err != nil || resp.StatusCode != 200 {
		errMsg := unknownErrorMsg
		if err != nil {
			errMsg = err.Error()
		}
		return nil, diag.Diagnostics{diag.NewErrorDiagnostic(
			config.ResourceName+" lookup failed",
			fmt.Sprintf("Could not find %s with slug '%s': %s", config.ResourceName, value, errMsg),
		)}
	}
	if len(resources) == 0 {
		return nil, diag.Diagnostics{diag.NewErrorDiagnostic(
			config.ResourceName+" lookup failed",
			fmt.Sprintf("No %s found with slug '%s'", config.ResourceName, value),
		)}
	}
	if len(resources) > 1 {
		return nil, ambiguousLookup(config.ResourceName, value, len(resources))
	}

	result := resources[0].GetId()
	return &result, nil
}

// GenericLookupID performs a lookup by ID or slug and returns the ID.
func GenericLookupID[TFull withID](
	ctx context.Context,
	value string,
	config LookupConfig[TFull],
	getID func(TFull) int64,
) (int64, diag.Diagnostics) {
	if id, ok := utils.ParseReferenceID(value); ok {
		// Lookup by ID
		_, resp, err := config.RetrieveByID(ctx, id)
		defer utils.CloseResponseBody(resp)
		if err != nil || resp.StatusCode != 200 {
			errMsg := unknownErrorMsg
			if err != nil {
				errMsg = err.Error()
			}
			return 0, diag.Diagnostics{diag.NewErrorDiagnostic(
				config.ResourceName+" lookup failed",
				fmt.Sprintf("Could not find %s with ID %d: %s%s", config.ResourceName, id, errMsg, allDigitsHint(resp)),
			)}
		}
		return id, nil
	}

	// Lookup by slug
	resources, resp, err := config.ListBySlug(ctx, value)
	defer utils.CloseResponseBody(resp)
	if err != nil {
		return 0, diag.Diagnostics{diag.NewErrorDiagnostic(
			config.ResourceName+" lookup failed",
			fmt.Sprintf("Error searching for %s with slug '%s': %s", config.ResourceName, value, err.Error()),
		)}
	}
	if len(resources) == 0 {
		return 0, diag.Diagnostics{diag.NewErrorDiagnostic(
			config.ResourceName+" lookup failed",
			fmt.Sprintf("No %s found with slug '%s'", config.ResourceName, value),
		)}
	}
	if len(resources) > 1 {
		return 0, ambiguousLookup(config.ResourceName, value, len(resources))
	}
	return getID(resources[0]), nil
}

// =====================================================
// LOOKUP CONFIGURATIONS
// =====================================================

// Pre-configured lookups for each Netbox resource type.
// ManufacturerLookupConfig returns the lookup configuration for Manufacturers.
func ManufacturerLookupConfig(client *netbox.APIClient) LookupConfig[*netbox.Manufacturer] {
	return LookupConfig[*netbox.Manufacturer]{
		ResourceName: "Manufacturer",
		RetrieveByID: func(ctx context.Context, id int64) (*netbox.Manufacturer, *http.Response, error) {
			return client.DcimAPI.DcimManufacturersRetrieve(ctx, id).Execute()
		},
		ListBySlug: func(ctx context.Context, slug string) ([]*netbox.Manufacturer, *http.Response, error) {
			// Try lookup by slug first
			list, resp, err := client.DcimAPI.DcimManufacturersList(ctx).Slug([]string{slug}).Execute()
			if err != nil {
				return nil, resp, err
			}
			if len(list.Results) > 0 {
				results := make([]*netbox.Manufacturer, len(list.Results))
				for i := range list.Results {
					results[i] = &list.Results[i]
				}
				return results, resp, nil
			}

			// If no results by slug, try lookup by name
			list, resp, err = client.DcimAPI.DcimManufacturersList(ctx).Name([]string{slug}).Execute()
			if err != nil {
				return nil, resp, err
			}

			// Convert to pointer slice
			results := make([]*netbox.Manufacturer, len(list.Results))
			for i := range list.Results {
				results[i] = &list.Results[i]
			}
			return results, resp, nil
		},
	}
}

// TenantLookupConfig returns the lookup configuration for Tenants.
func TenantLookupConfig(client *netbox.APIClient) LookupConfig[*netbox.Tenant] {
	return LookupConfig[*netbox.Tenant]{
		ResourceName: "Tenant",
		RetrieveByID: func(ctx context.Context, id int64) (*netbox.Tenant, *http.Response, error) {
			return client.TenancyAPI.TenancyTenantsRetrieve(ctx, id).Execute()
		},
		ListBySlug: func(ctx context.Context, slug string) ([]*netbox.Tenant, *http.Response, error) {
			// Try lookup by slug first
			list, resp, err := client.TenancyAPI.TenancyTenantsList(ctx).Slug([]string{slug}).Execute()
			if err != nil {
				return nil, resp, err
			}
			if len(list.Results) > 0 {
				results := make([]*netbox.Tenant, len(list.Results))
				for i := range list.Results {
					results[i] = &list.Results[i]
				}
				return results, resp, nil
			}

			// If no results by slug, try lookup by name
			list, resp, err = client.TenancyAPI.TenancyTenantsList(ctx).Name([]string{slug}).Execute()
			if err != nil {
				return nil, resp, err
			}
			results := make([]*netbox.Tenant, len(list.Results))
			for i := range list.Results {
				results[i] = &list.Results[i]
			}
			return results, resp, nil
		},
	}
}

// TenantGroupLookupConfig returns the lookup configuration for Tenant Groups.
func TenantGroupLookupConfig(client *netbox.APIClient) LookupConfig[*netbox.TenantGroup] {
	return LookupConfig[*netbox.TenantGroup]{
		ResourceName: "Tenant group",
		RetrieveByID: func(ctx context.Context, id int64) (*netbox.TenantGroup, *http.Response, error) {
			return client.TenancyAPI.TenancyTenantGroupsRetrieve(ctx, id).Execute()
		},
		ListBySlug: func(ctx context.Context, slug string) ([]*netbox.TenantGroup, *http.Response, error) {
			// Try lookup by slug first
			list, resp, err := client.TenancyAPI.TenancyTenantGroupsList(ctx).Slug([]string{slug}).Execute()
			if err != nil {
				return nil, resp, err
			}
			if len(list.Results) > 0 {
				results := make([]*netbox.TenantGroup, len(list.Results))
				for i := range list.Results {
					results[i] = &list.Results[i]
				}
				return results, resp, nil
			}

			// If no results by slug, try lookup by name
			list, resp, err = client.TenancyAPI.TenancyTenantGroupsList(ctx).Name([]string{slug}).Execute()
			if err != nil {
				return nil, resp, err
			}
			results := make([]*netbox.TenantGroup, len(list.Results))
			for i := range list.Results {
				results[i] = &list.Results[i]
			}
			return results, resp, nil
		},
	}
}

// RegionLookupConfig returns the lookup configuration for Regions.
func RegionLookupConfig(client *netbox.APIClient) LookupConfig[*netbox.Region] {
	return LookupConfig[*netbox.Region]{
		ResourceName: "Region",
		RetrieveByID: func(ctx context.Context, id int64) (*netbox.Region, *http.Response, error) {
			return client.DcimAPI.DcimRegionsRetrieve(ctx, id).Execute()
		},
		ListBySlug: func(ctx context.Context, slug string) ([]*netbox.Region, *http.Response, error) {
			// Try lookup by slug first
			list, resp, err := client.DcimAPI.DcimRegionsList(ctx).Slug([]string{slug}).Execute()
			if err != nil {
				return nil, resp, err
			}
			if len(list.Results) > 0 {
				results := make([]*netbox.Region, len(list.Results))
				for i := range list.Results {
					results[i] = &list.Results[i]
				}
				return results, resp, nil
			}

			// If no results by slug, try lookup by name
			list, resp, err = client.DcimAPI.DcimRegionsList(ctx).Name([]string{slug}).Execute()
			if err != nil {
				return nil, resp, err
			}
			results := make([]*netbox.Region, len(list.Results))
			for i := range list.Results {
				results[i] = &list.Results[i]
			}
			return results, resp, nil
		},
	}
}

// SiteGroupLookupConfig returns the lookup configuration for Site Groups.
func SiteGroupLookupConfig(client *netbox.APIClient) LookupConfig[*netbox.SiteGroup] {
	return LookupConfig[*netbox.SiteGroup]{
		ResourceName: "Site group",
		RetrieveByID: func(ctx context.Context, id int64) (*netbox.SiteGroup, *http.Response, error) {
			return client.DcimAPI.DcimSiteGroupsRetrieve(ctx, id).Execute()
		},
		ListBySlug: func(ctx context.Context, slug string) ([]*netbox.SiteGroup, *http.Response, error) {
			// Try lookup by slug first
			list, resp, err := client.DcimAPI.DcimSiteGroupsList(ctx).Slug([]string{slug}).Execute()
			if err != nil {
				return nil, resp, err
			}
			if len(list.Results) > 0 {
				results := make([]*netbox.SiteGroup, len(list.Results))
				for i := range list.Results {
					results[i] = &list.Results[i]
				}
				return results, resp, nil
			}

			// If no results by slug, try lookup by name
			list, resp, err = client.DcimAPI.DcimSiteGroupsList(ctx).Name([]string{slug}).Execute()
			if err != nil {
				return nil, resp, err
			}
			results := make([]*netbox.SiteGroup, len(list.Results))
			for i := range list.Results {
				results[i] = &list.Results[i]
			}
			return results, resp, nil
		},
	}
}

// SiteLookupConfig returns the lookup configuration for Sites.
func SiteLookupConfig(client *netbox.APIClient) LookupConfig[*netbox.Site] {
	return LookupConfig[*netbox.Site]{
		ResourceName: "Site",
		RetrieveByID: func(ctx context.Context, id int64) (*netbox.Site, *http.Response, error) {
			return client.DcimAPI.DcimSitesRetrieve(ctx, id).Execute()
		},
		ListBySlug: func(ctx context.Context, slug string) ([]*netbox.Site, *http.Response, error) {
			// Try lookup by slug first
			list, resp, err := client.DcimAPI.DcimSitesList(ctx).Slug([]string{slug}).Execute()
			if err != nil {
				return nil, resp, err
			}
			if len(list.Results) > 0 {
				results := make([]*netbox.Site, len(list.Results))
				for i := range list.Results {
					results[i] = &list.Results[i]
				}
				return results, resp, nil
			}

			// If no results by slug, try lookup by name
			list, resp, err = client.DcimAPI.DcimSitesList(ctx).Name([]string{slug}).Execute()
			if err != nil {
				return nil, resp, err
			}
			results := make([]*netbox.Site, len(list.Results))
			for i := range list.Results {
				results[i] = &list.Results[i]
			}
			return results, resp, nil
		},
	}
}

// LocationLookupConfig returns the lookup configuration for Locations.
func LocationLookupConfig(client *netbox.APIClient) LookupConfig[*netbox.Location] {
	return LookupConfig[*netbox.Location]{
		ResourceName: "Location",
		RetrieveByID: func(ctx context.Context, id int64) (*netbox.Location, *http.Response, error) {
			return client.DcimAPI.DcimLocationsRetrieve(ctx, id).Execute()
		},
		ListBySlug: func(ctx context.Context, slug string) ([]*netbox.Location, *http.Response, error) {
			// Try lookup by slug first
			list, resp, err := client.DcimAPI.DcimLocationsList(ctx).Slug([]string{slug}).Execute()
			if err != nil {
				return nil, resp, err
			}
			if len(list.Results) > 0 {
				results := make([]*netbox.Location, len(list.Results))
				for i := range list.Results {
					results[i] = &list.Results[i]
				}
				return results, resp, nil
			}

			// If no results by slug, try lookup by name
			list, resp, err = client.DcimAPI.DcimLocationsList(ctx).Name([]string{slug}).Execute()
			if err != nil {
				return nil, resp, err
			}
			results := make([]*netbox.Location, len(list.Results))
			for i := range list.Results {
				results[i] = &list.Results[i]
			}
			return results, resp, nil
		},
	}
}

// RackRoleLookupConfig returns the lookup configuration for Rack Roles.
func RackRoleLookupConfig(client *netbox.APIClient) LookupConfig[*netbox.RackRole] {
	return LookupConfig[*netbox.RackRole]{
		ResourceName: "Rack role",
		RetrieveByID: func(ctx context.Context, id int64) (*netbox.RackRole, *http.Response, error) {
			return client.DcimAPI.DcimRackRolesRetrieve(ctx, id).Execute()
		},
		ListBySlug: func(ctx context.Context, slug string) ([]*netbox.RackRole, *http.Response, error) {
			// Try lookup by slug first
			list, resp, err := client.DcimAPI.DcimRackRolesList(ctx).Slug([]string{slug}).Execute()
			if err != nil {
				return nil, resp, err
			}
			if len(list.Results) > 0 {
				results := make([]*netbox.RackRole, len(list.Results))
				for i := range list.Results {
					results[i] = &list.Results[i]
				}
				return results, resp, nil
			}

			// If no results by slug, try lookup by name
			list, resp, err = client.DcimAPI.DcimRackRolesList(ctx).Name([]string{slug}).Execute()
			if err != nil {
				return nil, resp, err
			}
			results := make([]*netbox.RackRole, len(list.Results))
			for i := range list.Results {
				results[i] = &list.Results[i]
			}
			return results, resp, nil
		},
	}
}

// PlatformLookupConfig returns the lookup configuration for Platforms.
func PlatformLookupConfig(client *netbox.APIClient) LookupConfig[*netbox.Platform] {
	return LookupConfig[*netbox.Platform]{
		ResourceName: "Platform",
		RetrieveByID: func(ctx context.Context, id int64) (*netbox.Platform, *http.Response, error) {
			return client.DcimAPI.DcimPlatformsRetrieve(ctx, id).Execute()
		},
		ListBySlug: func(ctx context.Context, slug string) ([]*netbox.Platform, *http.Response, error) {
			// Try lookup by slug first
			list, resp, err := client.DcimAPI.DcimPlatformsList(ctx).Slug([]string{slug}).Execute()
			if err != nil {
				return nil, resp, err
			}
			if len(list.Results) > 0 {
				results := make([]*netbox.Platform, len(list.Results))
				for i := range list.Results {
					results[i] = &list.Results[i]
				}
				return results, resp, nil
			}

			// If no results by slug, try lookup by name
			list, resp, err = client.DcimAPI.DcimPlatformsList(ctx).Name([]string{slug}).Execute()
			if err != nil {
				return nil, resp, err
			}
			results := make([]*netbox.Platform, len(list.Results))
			for i := range list.Results {
				results[i] = &list.Results[i]
			}
			return results, resp, nil
		},
	}
}

// DeviceRoleLookupConfig returns the lookup configuration for Device Roles.
func DeviceRoleLookupConfig(client *netbox.APIClient) LookupConfig[*netbox.DeviceRole] {
	return LookupConfig[*netbox.DeviceRole]{
		ResourceName: "Device role",
		RetrieveByID: func(ctx context.Context, id int64) (*netbox.DeviceRole, *http.Response, error) {
			return client.DcimAPI.DcimDeviceRolesRetrieve(ctx, id).Execute()
		},
		ListBySlug: func(ctx context.Context, slug string) ([]*netbox.DeviceRole, *http.Response, error) {
			// Try lookup by slug first
			list, resp, err := client.DcimAPI.DcimDeviceRolesList(ctx).Slug([]string{slug}).Execute()
			if err != nil {
				return nil, resp, err
			}
			if len(list.Results) > 0 {
				results := make([]*netbox.DeviceRole, len(list.Results))
				for i := range list.Results {
					results[i] = &list.Results[i]
				}
				return results, resp, nil
			}

			// If no results by slug, try lookup by name
			list, resp, err = client.DcimAPI.DcimDeviceRolesList(ctx).Name([]string{slug}).Execute()
			if err != nil {
				return nil, resp, err
			}
			results := make([]*netbox.DeviceRole, len(list.Results))
			for i := range list.Results {
				results[i] = &list.Results[i]
			}
			return results, resp, nil
		},
	}
}

// =====================================================
// SPECIAL CASE LOOKUPS
// =====================================================
// Some resources need special handling (e.g., DeviceType needs Manufacturer).

// DeviceTypeLookupConfig returns the lookup configuration for Device Types.
func DeviceTypeLookupConfig(client *netbox.APIClient) LookupConfig[*netbox.DeviceType] {
	return LookupConfig[*netbox.DeviceType]{
		ResourceName: "Device type",
		RetrieveByID: func(ctx context.Context, id int64) (*netbox.DeviceType, *http.Response, error) {
			return client.DcimAPI.DcimDeviceTypesRetrieve(ctx, id).Execute()
		},
		ListBySlug: func(ctx context.Context, slug string) ([]*netbox.DeviceType, *http.Response, error) {
			// Try lookup by slug first
			list, resp, err := client.DcimAPI.DcimDeviceTypesList(ctx).Slug([]string{slug}).Execute()
			if err != nil {
				return nil, resp, err
			}
			if len(list.Results) > 0 {
				results := make([]*netbox.DeviceType, len(list.Results))
				for i := range list.Results {
					results[i] = &list.Results[i]
				}
				return results, resp, nil
			}

			// If no results by slug, try lookup by model
			list, resp, err = client.DcimAPI.DcimDeviceTypesList(ctx).Model([]string{slug}).Execute()
			if err != nil {
				return nil, resp, err
			}
			results := make([]*netbox.DeviceType, len(list.Results))
			for i := range list.Results {
				results[i] = &list.Results[i]
			}
			return results, resp, nil
		},
	}
}

// RackTypeLookupConfig returns the lookup configuration for Rack Types.
func RackTypeLookupConfig(client *netbox.APIClient) LookupConfig[*netbox.RackType] {
	return LookupConfig[*netbox.RackType]{
		ResourceName: "Rack type",
		RetrieveByID: func(ctx context.Context, id int64) (*netbox.RackType, *http.Response, error) {
			return client.DcimAPI.DcimRackTypesRetrieve(ctx, id).Execute()
		},
		ListBySlug: func(ctx context.Context, slug string) ([]*netbox.RackType, *http.Response, error) {
			// Try lookup by slug first
			list, resp, err := client.DcimAPI.DcimRackTypesList(ctx).Slug([]string{slug}).Execute()
			if err != nil {
				return nil, resp, err
			}
			if len(list.Results) > 0 {
				results := make([]*netbox.RackType, len(list.Results))
				for i := range list.Results {
					results[i] = &list.Results[i]
				}
				return results, resp, nil
			}

			// If no results by slug, try lookup by model
			list, resp, err = client.DcimAPI.DcimRackTypesList(ctx).Model([]string{slug}).Execute()
			if err != nil {
				return nil, resp, err
			}
			results := make([]*netbox.RackType, len(list.Results))
			for i := range list.Results {
				results[i] = &list.Results[i]
			}
			return results, resp, nil
		},
	}
}

// RackLookupConfig returns the lookup configuration for Racks.
// Note: Racks use name instead of slug for lookups.
func RackLookupConfig(client *netbox.APIClient) LookupConfig[*netbox.Rack] {
	return LookupConfig[*netbox.Rack]{
		ResourceName: "Rack",
		RetrieveByID: func(ctx context.Context, id int64) (*netbox.Rack, *http.Response, error) {
			return client.DcimAPI.DcimRacksRetrieve(ctx, id).Execute()
		},
		ListBySlug: func(ctx context.Context, name string) ([]*netbox.Rack, *http.Response, error) {
			// Rack uses name instead of slug
			list, resp, err := client.DcimAPI.DcimRacksList(ctx).Name([]string{name}).Execute()
			if err != nil {
				return nil, resp, err
			}
			results := make([]*netbox.Rack, len(list.Results))
			for i := range list.Results {
				results[i] = &list.Results[i]
			}
			return results, resp, nil
		},
	}
}

// PowerPanelLookupConfig returns the lookup configuration for Power Panels.
func PowerPanelLookupConfig(client *netbox.APIClient) LookupConfig[*netbox.PowerPanel] {
	return LookupConfig[*netbox.PowerPanel]{
		ResourceName: "Power Panel",
		RetrieveByID: func(ctx context.Context, id int64) (*netbox.PowerPanel, *http.Response, error) {
			return client.DcimAPI.DcimPowerPanelsRetrieve(ctx, id).Execute()
		},
		ListBySlug: func(ctx context.Context, name string) ([]*netbox.PowerPanel, *http.Response, error) {
			// PowerPanel uses name instead of slug
			list, resp, err := client.DcimAPI.DcimPowerPanelsList(ctx).Name([]string{name}).Execute()
			if err != nil {
				return nil, resp, err
			}
			results := make([]*netbox.PowerPanel, len(list.Results))
			for i := range list.Results {
				results[i] = &list.Results[i]
			}
			return results, resp, nil
		},
	}
}

// =====================================================
// CONVENIENCE WRAPPER FUNCTIONS
// =====================================================
// These provide the same API as the old lookup.go functions for backward compatibility.

// LookupManufacturer looks up a Manufacturer by ID or slug.
func LookupManufacturer(ctx context.Context, client *netbox.APIClient, value string) (*int64, diag.Diagnostics) {
	return GenericLookup(ctx, value, ManufacturerLookupConfig(client))
}

// LookupTenant looks up a Tenant by ID or slug.
func LookupTenant(ctx context.Context, client *netbox.APIClient, value string) (*int64, diag.Diagnostics) {
	return GenericLookup(ctx, value, TenantLookupConfig(client))
}

// LookupTenantGroup looks up a Tenant Group by ID or slug.
func LookupTenantGroup(ctx context.Context, client *netbox.APIClient, value string) (*int64, diag.Diagnostics) {
	return GenericLookup(ctx, value, TenantGroupLookupConfig(client))
}

// LookupTenantGroupID looks up a Tenant Group by ID or slug and returns the ID.
func LookupTenantGroupID(ctx context.Context, client *netbox.APIClient, value string) (int64, diag.Diagnostics) {
	return GenericLookupID(ctx, value, TenantGroupLookupConfig(client), func(tg *netbox.TenantGroup) int64 {
		return tg.GetId()
	})
}

// LookupRegionID looks up a Region by ID or slug and returns the ID.
func LookupRegionID(ctx context.Context, client *netbox.APIClient, value string) (int64, diag.Diagnostics) {
	return GenericLookupID(ctx, value, RegionLookupConfig(client), func(r *netbox.Region) int64 {
		return r.GetId()
	})
}

// LookupSiteGroupID looks up a Site Group by ID or slug and returns the ID.
func LookupSiteGroupID(ctx context.Context, client *netbox.APIClient, value string) (int64, diag.Diagnostics) {
	return GenericLookupID(ctx, value, SiteGroupLookupConfig(client), func(sg *netbox.SiteGroup) int64 {
		return sg.GetId()
	})
}

// LookupRegion looks up a Region by ID or slug.
func LookupRegion(ctx context.Context, client *netbox.APIClient, value string) (*int64, diag.Diagnostics) {
	return GenericLookup(ctx, value, RegionLookupConfig(client))
}

// LookupSiteGroup looks up a Site Group by ID or slug.
func LookupSiteGroup(ctx context.Context, client *netbox.APIClient, value string) (*int64, diag.Diagnostics) {
	return GenericLookup(ctx, value, SiteGroupLookupConfig(client))
}

// LookupSite looks up a Site by ID or slug.
func LookupSite(ctx context.Context, client *netbox.APIClient, value string) (*int64, diag.Diagnostics) {
	return GenericLookup(ctx, value, SiteLookupConfig(client))
}

// LookupLocation looks up a Location by ID or slug.
func LookupLocation(ctx context.Context, client *netbox.APIClient, value string) (*int64, diag.Diagnostics) {
	return GenericLookup(ctx, value, LocationLookupConfig(client))
}

// LookupLocationID looks up a Location by ID or slug and returns the ID.
func LookupLocationID(ctx context.Context, client *netbox.APIClient, value string) (int64, diag.Diagnostics) {
	return GenericLookupID(ctx, value, LocationLookupConfig(client), func(l *netbox.Location) int64 {
		return l.GetId()
	})
}

// LookupRackRole looks up a Rack Role by ID or slug.
func LookupRackRole(ctx context.Context, client *netbox.APIClient, value string) (*int64, diag.Diagnostics) {
	return GenericLookup(ctx, value, RackRoleLookupConfig(client))
}

// LookupPlatform looks up a Platform by ID or slug.
func LookupPlatform(ctx context.Context, client *netbox.APIClient, value string) (*int64, diag.Diagnostics) {
	return GenericLookup(ctx, value, PlatformLookupConfig(client))
}

// LookupDeviceRole looks up a Device Role by ID or slug.
func LookupDeviceRole(ctx context.Context, client *netbox.APIClient, value string) (*int64, diag.Diagnostics) {
	return GenericLookup(ctx, value, DeviceRoleLookupConfig(client))
}

// LookupDeviceType looks up a Device Type by ID or slug.
func LookupDeviceType(ctx context.Context, client *netbox.APIClient, value string) (*int64, diag.Diagnostics) {
	return GenericLookup(ctx, value, DeviceTypeLookupConfig(client))
}

// LookupRackType looks up a Rack Type by ID or model name.
func LookupRackType(ctx context.Context, client *netbox.APIClient, value string) (*int64, diag.Diagnostics) {
	return GenericLookup(ctx, value, RackTypeLookupConfig(client))
}

// LookupRack looks up a Rack by ID or name.
func LookupRack(ctx context.Context, client *netbox.APIClient, value string) (*int64, diag.Diagnostics) {
	return GenericLookup(ctx, value, RackLookupConfig(client))
}

// LookupPowerPanel looks up a Power Panel by ID or name.
func LookupPowerPanel(ctx context.Context, client *netbox.APIClient, value string) (*int64, diag.Diagnostics) {
	return GenericLookup(ctx, value, PowerPanelLookupConfig(client))
}

// DeviceLookupConfig returns the lookup configuration for Devices.
func DeviceLookupConfig(client *netbox.APIClient) LookupConfig[*netbox.Device] {
	return LookupConfig[*netbox.Device]{
		ResourceName: "Device",
		RetrieveByID: func(ctx context.Context, id int64) (*netbox.Device, *http.Response, error) {
			return client.DcimAPI.DcimDevicesRetrieve(ctx, id).Execute()
		},
		ListBySlug: func(ctx context.Context, nameOrSlug string) ([]*netbox.Device, *http.Response, error) {
			// Devices use name, not slug
			list, resp, err := client.DcimAPI.DcimDevicesList(ctx).Name([]string{nameOrSlug}).Execute()
			if err != nil {
				return nil, resp, err
			}
			results := make([]*netbox.Device, len(list.Results))
			for i := range list.Results {
				results[i] = &list.Results[i]
			}
			return results, resp, nil
		},
	}
}

// LookupDevice looks up a Device by ID or name.
func LookupDevice(ctx context.Context, client *netbox.APIClient, value string) (*int64, diag.Diagnostics) {
	return GenericLookup(ctx, value, DeviceLookupConfig(client))
}

// =====================================================
// IPAM LOOKUP CONFIGS
// =====================================================

// VLANGroupLookupConfig returns the lookup configuration for VLAN Groups.
func VLANGroupLookupConfig(client *netbox.APIClient) LookupConfig[*netbox.VLANGroup] {
	return LookupConfig[*netbox.VLANGroup]{
		ResourceName: "VLAN Group",
		RetrieveByID: func(ctx context.Context, id int64) (*netbox.VLANGroup, *http.Response, error) {
			return client.IpamAPI.IpamVlanGroupsRetrieve(ctx, id).Execute()
		},
		ListBySlug: func(ctx context.Context, slug string) ([]*netbox.VLANGroup, *http.Response, error) {
			list, resp, err := client.IpamAPI.IpamVlanGroupsList(ctx).Slug([]string{slug}).Execute()
			if err != nil {
				return nil, resp, err
			}
			results := make([]*netbox.VLANGroup, len(list.Results))
			for i := range list.Results {
				results[i] = &list.Results[i]
			}
			return results, resp, nil
		},
	}
}

// LookupVLANGroup looks up a VLAN Group by ID or slug.
func LookupVLANGroup(ctx context.Context, client *netbox.APIClient, value string) (*int64, diag.Diagnostics) {
	return GenericLookup(ctx, value, VLANGroupLookupConfig(client))
}

// RoleLookupConfig returns the lookup configuration for Roles (IPAM roles used for VLANs, Prefixes).
func RoleLookupConfig(client *netbox.APIClient) LookupConfig[*netbox.Role] {
	return LookupConfig[*netbox.Role]{
		ResourceName: "Role",
		RetrieveByID: func(ctx context.Context, id int64) (*netbox.Role, *http.Response, error) {
			return client.IpamAPI.IpamRolesRetrieve(ctx, id).Execute()
		},
		ListBySlug: func(ctx context.Context, slug string) ([]*netbox.Role, *http.Response, error) {
			list, resp, err := client.IpamAPI.IpamRolesList(ctx).Slug([]string{slug}).Execute()
			if err != nil {
				return nil, resp, err
			}
			results := make([]*netbox.Role, len(list.Results))
			for i := range list.Results {
				results[i] = &list.Results[i]
			}
			return results, resp, nil
		},
	}
}

// LookupRole looks up an IPAM Role by ID or slug.
func LookupRole(ctx context.Context, client *netbox.APIClient, value string) (*int64, diag.Diagnostics) {
	return GenericLookup(ctx, value, RoleLookupConfig(client))
}

// VRFLookupConfig returns the lookup configuration for VRFs.
func VRFLookupConfig(client *netbox.APIClient) LookupConfig[*netbox.VRF] {
	return LookupConfig[*netbox.VRF]{
		ResourceName: "VRF",
		RetrieveByID: func(ctx context.Context, id int64) (*netbox.VRF, *http.Response, error) {
			return client.IpamAPI.IpamVrfsRetrieve(ctx, id).Execute()
		},
		ListBySlug: func(ctx context.Context, slug string) ([]*netbox.VRF, *http.Response, error) {
			// VRF doesn't have slug, lookup by name instead
			list, resp, err := client.IpamAPI.IpamVrfsList(ctx).Name([]string{slug}).Execute()
			if err != nil {
				return nil, resp, err
			}
			results := make([]*netbox.VRF, len(list.Results))
			for i := range list.Results {
				results[i] = &list.Results[i]
			}
			return results, resp, nil
		},
	}
}

// LookupVRF looks up a VRF by ID or name.
func LookupVRF(ctx context.Context, client *netbox.APIClient, value string) (*int64, diag.Diagnostics) {
	return GenericLookup(ctx, value, VRFLookupConfig(client))
}

// VLANLookupConfig returns the lookup configuration for VLANs.
func VLANLookupConfig(client *netbox.APIClient) LookupConfig[*netbox.VLAN] {
	return LookupConfig[*netbox.VLAN]{
		ResourceName: "VLAN",
		RetrieveByID: func(ctx context.Context, id int64) (*netbox.VLAN, *http.Response, error) {
			return client.IpamAPI.IpamVlansRetrieve(ctx, id).Execute()
		},
		ListBySlug: func(ctx context.Context, slug string) ([]*netbox.VLAN, *http.Response, error) {
			// VLAN doesn't have slug, lookup by name instead
			list, resp, err := client.IpamAPI.IpamVlansList(ctx).Name([]string{slug}).Execute()
			if err != nil {
				return nil, resp, err
			}
			results := make([]*netbox.VLAN, len(list.Results))
			for i := range list.Results {
				results[i] = &list.Results[i]
			}
			return results, resp, nil
		},
	}
}

// LookupVLAN looks up a VLAN by ID or name.
func LookupVLAN(ctx context.Context, client *netbox.APIClient, value string) (*int64, diag.Diagnostics) {
	return GenericLookup(ctx, value, VLANLookupConfig(client))
}

// =====================================================
// VIRTUALIZATION LOOKUPS
// =====================================================

// ClusterTypeLookupConfig returns the lookup configuration for Cluster Types.
func ClusterTypeLookupConfig(client *netbox.APIClient) LookupConfig[*netbox.ClusterType] {
	return LookupConfig[*netbox.ClusterType]{
		ResourceName: "Cluster Type",
		RetrieveByID: func(ctx context.Context, id int64) (*netbox.ClusterType, *http.Response, error) {
			return client.VirtualizationAPI.VirtualizationClusterTypesRetrieve(ctx, id).Execute()
		},
		ListBySlug: func(ctx context.Context, slug string) ([]*netbox.ClusterType, *http.Response, error) {
			list, resp, err := client.VirtualizationAPI.VirtualizationClusterTypesList(ctx).Slug([]string{slug}).Execute()
			if err != nil {
				return nil, resp, err
			}
			results := make([]*netbox.ClusterType, len(list.Results))
			for i := range list.Results {
				results[i] = &list.Results[i]
			}
			return results, resp, nil
		},
	}
}

// LookupClusterType looks up a Cluster Type by ID or slug.
func LookupClusterType(ctx context.Context, client *netbox.APIClient, value string) (*int64, diag.Diagnostics) {
	return GenericLookup(ctx, value, ClusterTypeLookupConfig(client))
}

// ClusterGroupLookupConfig returns the lookup configuration for Cluster Groups.
func ClusterGroupLookupConfig(client *netbox.APIClient) LookupConfig[*netbox.ClusterGroup] {
	return LookupConfig[*netbox.ClusterGroup]{
		ResourceName: "Cluster Group",
		RetrieveByID: func(ctx context.Context, id int64) (*netbox.ClusterGroup, *http.Response, error) {
			return client.VirtualizationAPI.VirtualizationClusterGroupsRetrieve(ctx, id).Execute()
		},
		ListBySlug: func(ctx context.Context, slug string) ([]*netbox.ClusterGroup, *http.Response, error) {
			list, resp, err := client.VirtualizationAPI.VirtualizationClusterGroupsList(ctx).Slug([]string{slug}).Execute()
			if err != nil {
				return nil, resp, err
			}
			results := make([]*netbox.ClusterGroup, len(list.Results))
			for i := range list.Results {
				results[i] = &list.Results[i]
			}
			return results, resp, nil
		},
	}
}

// LookupClusterGroup looks up a Cluster Group by ID or slug.
func LookupClusterGroup(ctx context.Context, client *netbox.APIClient, value string) (*int64, diag.Diagnostics) {
	return GenericLookup(ctx, value, ClusterGroupLookupConfig(client))
}

// ClusterLookupConfig returns the lookup configuration for Clusters.
func ClusterLookupConfig(client *netbox.APIClient) LookupConfig[*netbox.Cluster] {
	return LookupConfig[*netbox.Cluster]{
		ResourceName: "Cluster",
		RetrieveByID: func(ctx context.Context, id int64) (*netbox.Cluster, *http.Response, error) {
			return client.VirtualizationAPI.VirtualizationClustersRetrieve(ctx, id).Execute()
		},
		ListBySlug: func(ctx context.Context, slug string) ([]*netbox.Cluster, *http.Response, error) {
			// Cluster doesn't have slug, lookup by name instead
			list, resp, err := client.VirtualizationAPI.VirtualizationClustersList(ctx).Name([]string{slug}).Execute()
			if err != nil {
				return nil, resp, err
			}
			results := make([]*netbox.Cluster, len(list.Results))
			for i := range list.Results {
				results[i] = &list.Results[i]
			}
			return results, resp, nil
		},
	}
}

// LookupCluster looks up a Cluster by ID or name.
func LookupCluster(ctx context.Context, client *netbox.APIClient, value string) (*int64, diag.Diagnostics) {
	return GenericLookup(ctx, value, ClusterLookupConfig(client))
}

// ConfigTemplateLookupConfig returns the lookup configuration for Config Templates.
func ConfigTemplateLookupConfig(client *netbox.APIClient) LookupConfig[*netbox.ConfigTemplate] {
	return LookupConfig[*netbox.ConfigTemplate]{
		ResourceName: "Config Template",
		RetrieveByID: func(ctx context.Context, id int64) (*netbox.ConfigTemplate, *http.Response, error) {
			return client.ExtrasAPI.ExtrasConfigTemplatesRetrieve(ctx, id).Execute()
		},
		ListBySlug: func(ctx context.Context, name string) ([]*netbox.ConfigTemplate, *http.Response, error) {
			list, resp, err := client.ExtrasAPI.ExtrasConfigTemplatesList(ctx).Name([]string{name}).Execute()
			if err != nil {
				return nil, resp, err
			}
			results := make([]*netbox.ConfigTemplate, len(list.Results))
			for i := range list.Results {
				results[i] = &list.Results[i]
			}
			return results, resp, nil
		},
	}
}

// LookupConfigTemplate looks up a Config Template by ID or name.
func LookupConfigTemplate(ctx context.Context, client *netbox.APIClient, value string) (*int64, diag.Diagnostics) {
	return GenericLookup(ctx, value, ConfigTemplateLookupConfig(client))
}

// VirtualMachineLookupConfig returns the lookup configuration for Virtual Machines.
func VirtualMachineLookupConfig(client *netbox.APIClient) LookupConfig[*netbox.VirtualMachine] {
	return LookupConfig[*netbox.VirtualMachine]{
		ResourceName: "Virtual Machine",
		RetrieveByID: func(ctx context.Context, id int64) (*netbox.VirtualMachine, *http.Response, error) {
			return client.VirtualizationAPI.VirtualizationVirtualMachinesRetrieve(ctx, id).Execute()
		},
		ListBySlug: func(ctx context.Context, slug string) ([]*netbox.VirtualMachine, *http.Response, error) {
			// Virtual Machine doesn't have slug, lookup by name instead
			list, resp, err := client.VirtualizationAPI.VirtualizationVirtualMachinesList(ctx).Name([]string{slug}).Execute()
			if err != nil {
				return nil, resp, err
			}
			results := make([]*netbox.VirtualMachine, len(list.Results))
			for i := range list.Results {
				results[i] = &list.Results[i]
			}
			return results, resp, nil
		},
	}
}

// LookupVirtualMachine looks up a Virtual Machine by ID or name.
func LookupVirtualMachine(ctx context.Context, client *netbox.APIClient, value string) (*int64, diag.Diagnostics) {
	return GenericLookup(ctx, value, VirtualMachineLookupConfig(client))
}

// =====================================================
// CIRCUITS LOOKUP CONFIGURATIONS
// =====================================================

// ProviderLookupConfig returns the lookup configuration for circuit Providers.
func ProviderLookupConfig(client *netbox.APIClient) LookupConfig[*netbox.Provider] {
	return LookupConfig[*netbox.Provider]{
		ResourceName: "Provider",
		RetrieveByID: func(ctx context.Context, id int64) (*netbox.Provider, *http.Response, error) {
			return client.CircuitsAPI.CircuitsProvidersRetrieve(ctx, id).Execute()
		},
		ListBySlug: func(ctx context.Context, slug string) ([]*netbox.Provider, *http.Response, error) {
			list, resp, err := client.CircuitsAPI.CircuitsProvidersList(ctx).Slug([]string{slug}).Execute()
			if err != nil {
				return nil, resp, err
			}
			results := make([]*netbox.Provider, len(list.Results))
			for i := range list.Results {
				results[i] = &list.Results[i]
			}
			return results, resp, nil
		},
	}
}

// LookupProvider looks up a circuit Provider by ID or slug.
func LookupProvider(ctx context.Context, client *netbox.APIClient, value string) (*int64, diag.Diagnostics) {
	return GenericLookup(ctx, value, ProviderLookupConfig(client))
}

// LookupProviderAccount looks up a provider account by ID or account string, scoped to a provider.
func LookupProviderAccount(ctx context.Context, client *netbox.APIClient, providerID int64, value string) (*int64, diag.Diagnostics) {
	if id, ok := utils.ParseReferenceID(value); ok {
		account, resp, err := client.CircuitsAPI.CircuitsProviderAccountsRetrieve(ctx, id).Execute()
		defer utils.CloseResponseBody(resp)
		if err != nil || resp == nil || resp.StatusCode != http.StatusOK {
			errMsg := unknownErrorMsg
			if err != nil {
				errMsg = err.Error()
			}
			return nil, diag.Diagnostics{diag.NewErrorDiagnostic(
				"Provider Account lookup failed",
				fmt.Sprintf("Could not find Provider Account with ID %d: %s%s", id, errMsg, allDigitsHint(resp)),
			)}
		}
		accountID := account.GetId()
		return &accountID, nil
	}

	listReq := client.CircuitsAPI.CircuitsProviderAccountsList(ctx).
		Account([]string{value}).
		ProviderId([]int64{providerID})
	list, resp, err := listReq.Execute()
	defer utils.CloseResponseBody(resp)
	if err != nil {
		return nil, diag.Diagnostics{diag.NewErrorDiagnostic(
			"Provider Account lookup failed",
			fmt.Sprintf("Could not list Provider Accounts with account '%s': %s", value, err.Error()),
		)}
	}
	if list == nil || len(list.Results) == 0 {
		return nil, diag.Diagnostics{diag.NewErrorDiagnostic(
			"Provider Account lookup failed",
			fmt.Sprintf("No Provider Account found with account '%s' for provider ID %d", value, providerID),
		)}
	}
	if len(list.Results) > 1 {
		return nil, diag.Diagnostics{diag.NewErrorDiagnostic(
			"Provider Account lookup failed",
			fmt.Sprintf("Multiple Provider Accounts found with account '%s' for provider ID %d", value, providerID),
		)}
	}

	account := list.Results[0]
	accountID := account.GetId()
	return &accountID, nil
}

// CircuitTypeLookupConfig returns the lookup configuration for Circuit Types.
func CircuitTypeLookupConfig(client *netbox.APIClient) LookupConfig[*netbox.CircuitType] {
	return LookupConfig[*netbox.CircuitType]{
		ResourceName: "Circuit Type",
		RetrieveByID: func(ctx context.Context, id int64) (*netbox.CircuitType, *http.Response, error) {
			return client.CircuitsAPI.CircuitsCircuitTypesRetrieve(ctx, id).Execute()
		},
		ListBySlug: func(ctx context.Context, slug string) ([]*netbox.CircuitType, *http.Response, error) {
			list, resp, err := client.CircuitsAPI.CircuitsCircuitTypesList(ctx).Slug([]string{slug}).Execute()
			if err != nil {
				return nil, resp, err
			}
			results := make([]*netbox.CircuitType, len(list.Results))
			for i := range list.Results {
				results[i] = &list.Results[i]
			}
			return results, resp, nil
		},
	}
}

// LookupCircuitType looks up a Circuit Type by ID or slug.
func LookupCircuitType(ctx context.Context, client *netbox.APIClient, value string) (*int64, diag.Diagnostics) {
	return GenericLookup(ctx, value, CircuitTypeLookupConfig(client))
}

// VirtualCircuitTypeLookupConfig returns the lookup configuration for Virtual Circuit Types.
func VirtualCircuitTypeLookupConfig(client *netbox.APIClient) LookupConfig[*netbox.VirtualCircuitType] {
	return LookupConfig[*netbox.VirtualCircuitType]{
		ResourceName: "Virtual Circuit Type",
		RetrieveByID: func(ctx context.Context, id int64) (*netbox.VirtualCircuitType, *http.Response, error) {
			return client.CircuitsAPI.CircuitsVirtualCircuitTypesRetrieve(ctx, id).Execute()
		},
		ListBySlug: func(ctx context.Context, slug string) ([]*netbox.VirtualCircuitType, *http.Response, error) {
			list, resp, err := client.CircuitsAPI.CircuitsVirtualCircuitTypesList(ctx).Slug([]string{slug}).Execute()
			if err != nil {
				return nil, resp, err
			}
			results := make([]*netbox.VirtualCircuitType, len(list.Results))
			for i := range list.Results {
				results[i] = &list.Results[i]
			}
			return results, resp, nil
		},
	}
}

// LookupVirtualCircuitType looks up a Virtual Circuit Type by ID or slug.
func LookupVirtualCircuitType(ctx context.Context, client *netbox.APIClient, value string) (*int64, diag.Diagnostics) {
	return GenericLookup(ctx, value, VirtualCircuitTypeLookupConfig(client))
}

// ContactGroupLookupConfig returns the lookup configuration for Contact Groups.
func ContactGroupLookupConfig(client *netbox.APIClient) LookupConfig[*netbox.ContactGroup] {
	return LookupConfig[*netbox.ContactGroup]{
		ResourceName: "Contact Group",
		RetrieveByID: func(ctx context.Context, id int64) (*netbox.ContactGroup, *http.Response, error) {
			return client.TenancyAPI.TenancyContactGroupsRetrieve(ctx, id).Execute()
		},
		ListBySlug: func(ctx context.Context, slug string) ([]*netbox.ContactGroup, *http.Response, error) {
			// Try lookup by slug first
			list, resp, err := client.TenancyAPI.TenancyContactGroupsList(ctx).Slug([]string{slug}).Execute()
			if err != nil {
				return nil, resp, err
			}
			if len(list.Results) > 0 {
				results := make([]*netbox.ContactGroup, len(list.Results))
				for i := range list.Results {
					results[i] = &list.Results[i]
				}
				return results, resp, nil
			}

			// If no results by slug, try lookup by name
			list, resp, err = client.TenancyAPI.TenancyContactGroupsList(ctx).Name([]string{slug}).Execute()
			if err != nil {
				return nil, resp, err
			}
			results := make([]*netbox.ContactGroup, len(list.Results))
			for i := range list.Results {
				results[i] = &list.Results[i]
			}
			return results, resp, nil
		},
	}
}

// LookupContactGroup looks up a Contact Group by ID or slug.
func LookupContactGroup(ctx context.Context, client *netbox.APIClient, value string) (*int64, diag.Diagnostics) {
	return GenericLookup(ctx, value, ContactGroupLookupConfig(client))
}

// LookupContactGroupID looks up a Contact Group by ID or slug and returns the ID.
func LookupContactGroupID(ctx context.Context, client *netbox.APIClient, value string) (int64, diag.Diagnostics) {
	return GenericLookupID(ctx, value, ContactGroupLookupConfig(client), func(cg *netbox.ContactGroup) int64 {
		return cg.GetId()
	})
}

// =====================================================
// IPAM RIR LOOKUPS
// =====================================================

// RIRLookupConfig returns the lookup configuration for RIRs (Regional Internet Registries).
func RIRLookupConfig(client *netbox.APIClient) LookupConfig[*netbox.RIR] {
	return LookupConfig[*netbox.RIR]{
		ResourceName: "RIR",
		RetrieveByID: func(ctx context.Context, id int64) (*netbox.RIR, *http.Response, error) {
			return client.IpamAPI.IpamRirsRetrieve(ctx, id).Execute()
		},
		ListBySlug: func(ctx context.Context, slug string) ([]*netbox.RIR, *http.Response, error) {
			list, resp, err := client.IpamAPI.IpamRirsList(ctx).Slug([]string{slug}).Execute()
			if err != nil {
				return nil, resp, err
			}
			results := make([]*netbox.RIR, len(list.Results))
			for i := range list.Results {
				results[i] = &list.Results[i]
			}
			return results, resp, nil
		},
	}
}

// LookupRIR looks up a RIR by ID or slug.
func LookupRIR(ctx context.Context, client *netbox.APIClient, value string) (*int64, diag.Diagnostics) {
	return GenericLookup(ctx, value, RIRLookupConfig(client))
}

// =====================================================
// CIRCUIT LOOKUPS
// =====================================================

// CircuitLookupConfig returns the lookup configuration for Circuits.
func CircuitLookupConfig(client *netbox.APIClient) LookupConfig[*netbox.Circuit] {
	return LookupConfig[*netbox.Circuit]{
		ResourceName: "Circuit",
		RetrieveByID: func(ctx context.Context, id int64) (*netbox.Circuit, *http.Response, error) {
			return client.CircuitsAPI.CircuitsCircuitsRetrieve(ctx, id).Execute()
		},
		ListBySlug: func(ctx context.Context, cid string) ([]*netbox.Circuit, *http.Response, error) {
			// Circuits use CID (circuit ID) instead of slug
			list, resp, err := client.CircuitsAPI.CircuitsCircuitsList(ctx).Cid([]string{cid}).Execute()
			if err != nil {
				return nil, resp, err
			}
			results := make([]*netbox.Circuit, len(list.Results))
			for i := range list.Results {
				results[i] = &list.Results[i]
			}
			return results, resp, nil
		},
	}
}

// LookupCircuit looks up a Circuit by ID or CID.
func LookupCircuit(ctx context.Context, client *netbox.APIClient, value string) (*int64, diag.Diagnostics) {
	return GenericLookup(ctx, value, CircuitLookupConfig(client))
}

// LookupCircuitGroup looks up a Circuit Group by ID or slug.
func LookupCircuitGroup(ctx context.Context, client *netbox.APIClient, value string) (*netbox.CircuitGroup, diag.Diagnostics) {
	if id, ok := utils.ParseReferenceID(value); ok {
		// Lookup by ID
		resource, resp, err := client.CircuitsAPI.CircuitsCircuitGroupsRetrieve(ctx, id).Execute()
		defer utils.CloseResponseBody(resp)
		if err != nil || resp.StatusCode != 200 {
			errMsg := unknownErrorMsg
			if err != nil {
				errMsg = err.Error()
			}
			return nil, diag.Diagnostics{diag.NewErrorDiagnostic(
				"Circuit Group lookup failed",
				fmt.Sprintf("Could not find Circuit Group with ID %d: %s%s", id, errMsg, allDigitsHint(resp)),
			)}
		}
		return resource, nil
	}

	// Lookup by slug first
	list, resp, err := client.CircuitsAPI.CircuitsCircuitGroupsList(ctx).Slug([]string{value}).Execute()
	defer utils.CloseResponseBody(resp)
	if err == nil && resp.StatusCode == 200 && len(list.Results) == 1 {
		return &list.Results[0], nil
	}

	// Try lookup by name
	list, resp, err = client.CircuitsAPI.CircuitsCircuitGroupsList(ctx).Name([]string{value}).Execute()
	defer utils.CloseResponseBody(resp)
	if err != nil || resp.StatusCode != 200 {
		errMsg := unknownErrorMsg
		if err != nil {
			errMsg = err.Error()
		}
		return nil, diag.Diagnostics{diag.NewErrorDiagnostic(
			"Circuit Group lookup failed",
			fmt.Sprintf("Could not find Circuit Group with slug or name '%s': %s", value, errMsg),
		)}
	}
	if len(list.Results) == 0 {
		return nil, diag.Diagnostics{diag.NewErrorDiagnostic(
			"Circuit Group lookup failed",
			fmt.Sprintf("No Circuit Group found with slug or name '%s'", value),
		)}
	}
	if len(list.Results) > 1 {
		return nil, ambiguousLookup("Circuit Group", value, len(list.Results))
	}
	return &list.Results[0], nil
}

// =====================================================
// WIRELESS LOOKUPS
// =====================================================

// WirelessLANGroupLookupConfig returns the lookup configuration for Wireless LAN Groups.
func WirelessLANGroupLookupConfig(client *netbox.APIClient) LookupConfig[*netbox.WirelessLANGroup] {
	return LookupConfig[*netbox.WirelessLANGroup]{
		ResourceName: "Wireless LAN Group",
		RetrieveByID: func(ctx context.Context, id int64) (*netbox.WirelessLANGroup, *http.Response, error) {
			return client.WirelessAPI.WirelessWirelessLanGroupsRetrieve(ctx, id).Execute()
		},
		ListBySlug: func(ctx context.Context, slug string) ([]*netbox.WirelessLANGroup, *http.Response, error) {
			list, resp, err := client.WirelessAPI.WirelessWirelessLanGroupsList(ctx).Slug([]string{slug}).Execute()
			if err != nil {
				return nil, resp, err
			}
			results := make([]*netbox.WirelessLANGroup, len(list.Results))
			for i := range list.Results {
				results[i] = &list.Results[i]
			}
			return results, resp, nil
		},
	}
}

// LookupWirelessLANGroup looks up a Wireless LAN Group by ID or slug.
func LookupWirelessLANGroup(ctx context.Context, client *netbox.APIClient, value string) (*int64, diag.Diagnostics) {
	return GenericLookup(ctx, value, WirelessLANGroupLookupConfig(client))
}

// =====================================================
// INVENTORY ITEM ROLE LOOKUPS
// =====================================================

// InventoryItemRoleLookupConfig returns the lookup configuration for Inventory Item Roles.
func InventoryItemRoleLookupConfig(client *netbox.APIClient) LookupConfig[*netbox.InventoryItemRole] {
	return LookupConfig[*netbox.InventoryItemRole]{
		ResourceName: "Inventory Item Role",
		RetrieveByID: func(ctx context.Context, id int64) (*netbox.InventoryItemRole, *http.Response, error) {
			return client.DcimAPI.DcimInventoryItemRolesRetrieve(ctx, id).Execute()
		},
		ListBySlug: func(ctx context.Context, slug string) ([]*netbox.InventoryItemRole, *http.Response, error) {
			list, resp, err := client.DcimAPI.DcimInventoryItemRolesList(ctx).Slug([]string{slug}).Execute()
			if err != nil {
				return nil, resp, err
			}
			results := make([]*netbox.InventoryItemRole, len(list.Results))
			for i := range list.Results {
				results[i] = &list.Results[i]
			}
			return results, resp, nil
		},
	}
}

// LookupInventoryItemRole looks up an Inventory Item Role by ID or slug.
func LookupInventoryItemRole(ctx context.Context, client *netbox.APIClient, value string) (*int64, diag.Diagnostics) {
	return GenericLookup(ctx, value, InventoryItemRoleLookupConfig(client))
}

// =====================================================
// MODULE TYPE LOOKUPS
// =====================================================

// ModuleTypeLookupConfig returns the lookup configuration for Module Types.
func ModuleTypeLookupConfig(client *netbox.APIClient) LookupConfig[*netbox.ModuleType] {
	return LookupConfig[*netbox.ModuleType]{
		ResourceName: "Module Type",
		RetrieveByID: func(ctx context.Context, id int64) (*netbox.ModuleType, *http.Response, error) {
			return client.DcimAPI.DcimModuleTypesRetrieve(ctx, id).Execute()
		},
		ListBySlug: func(ctx context.Context, model string) ([]*netbox.ModuleType, *http.Response, error) {
			// Module types don't have slugs, so we search by model name
			list, resp, err := client.DcimAPI.DcimModuleTypesList(ctx).Model([]string{model}).Execute()
			if err != nil {
				return nil, resp, err
			}
			results := make([]*netbox.ModuleType, len(list.Results))
			for i := range list.Results {
				results[i] = &list.Results[i]
			}
			return results, resp, nil
		},
	}
}

// LookupModuleType looks up a Module Type by ID or model name.
func LookupModuleType(ctx context.Context, client *netbox.APIClient, value string) (*int64, diag.Diagnostics) {
	return GenericLookup(ctx, value, ModuleTypeLookupConfig(client))
}

// =====================================================
// USER LOOKUPS
// =====================================================

// UserLookupConfig returns the lookup configuration for Users.
func UserLookupConfig(client *netbox.APIClient) LookupConfig[*netbox.User] {
	return LookupConfig[*netbox.User]{
		ResourceName: "User",
		RetrieveByID: func(ctx context.Context, id int64) (*netbox.User, *http.Response, error) {
			return client.UsersAPI.UsersUsersRetrieve(ctx, id).Execute()
		},
		ListBySlug: func(ctx context.Context, username string) ([]*netbox.User, *http.Response, error) {
			// Users don't have slugs, so we search by username
			list, resp, err := client.UsersAPI.UsersUsersList(ctx).Username([]string{username}).Execute()
			if err != nil {
				return nil, resp, err
			}
			results := make([]*netbox.User, len(list.Results))
			for i := range list.Results {
				results[i] = &list.Results[i]
			}
			return results, resp, nil
		},
	}
}

// LookupUser looks up a User by ID or username.
func LookupUser(ctx context.Context, client *netbox.APIClient, value string) (*int64, diag.Diagnostics) {
	return GenericLookup(ctx, value, UserLookupConfig(client))
}

// =====================================================
// IP ADDRESS LOOKUPS
// =====================================================

// IPAddressLookupConfig returns the lookup configuration for IP Addresses.
func IPAddressLookupConfig(client *netbox.APIClient) LookupConfig[*netbox.IPAddress] {
	return LookupConfig[*netbox.IPAddress]{
		ResourceName: "IP Address",
		RetrieveByID: func(ctx context.Context, id int64) (*netbox.IPAddress, *http.Response, error) {
			return client.IpamAPI.IpamIpAddressesRetrieve(ctx, id).Execute()
		},
		ListBySlug: func(ctx context.Context, address string) ([]*netbox.IPAddress, *http.Response, error) {
			// IP addresses don't have slugs, so we search by address
			list, resp, err := client.IpamAPI.IpamIpAddressesList(ctx).Address([]string{address}).Execute()
			if err != nil {
				return nil, resp, err
			}
			results := make([]*netbox.IPAddress, len(list.Results))
			for i := range list.Results {
				results[i] = &list.Results[i]
			}
			return results, resp, nil
		},
	}
}

// LookupIPAddress looks up an IP Address by ID or address string.
func LookupIPAddress(ctx context.Context, client *netbox.APIClient, value string) (*int64, diag.Diagnostics) {
	return GenericLookup(ctx, value, IPAddressLookupConfig(client))
}

// PowerPortLookupConfig returns the lookup configuration for Power Ports.
func PowerPortLookupConfig(client *netbox.APIClient) LookupConfig[*netbox.PowerPort] {
	return LookupConfig[*netbox.PowerPort]{
		ResourceName: "Power Port",
		RetrieveByID: func(ctx context.Context, id int64) (*netbox.PowerPort, *http.Response, error) {
			return client.DcimAPI.DcimPowerPortsRetrieve(ctx, id).Execute()
		},
		ListBySlug: func(ctx context.Context, name string) ([]*netbox.PowerPort, *http.Response, error) {
			// PowerPort uses name instead of slug
			list, resp, err := client.DcimAPI.DcimPowerPortsList(ctx).Name([]string{name}).Execute()
			if err != nil {
				return nil, resp, err
			}
			results := make([]*netbox.PowerPort, len(list.Results))
			for i := range list.Results {
				results[i] = &list.Results[i]
			}
			return results, resp, nil
		},
	}
}

// LookupPowerPort looks up a Power Port by ID or name.
func LookupPowerPort(ctx context.Context, client *netbox.APIClient, value string) (*int64, diag.Diagnostics) {
	return GenericLookup(ctx, value, PowerPortLookupConfig(client))
}

// ambiguousLookup reports a name or slug that matches more than one object.
// Picking one of them would silently reference an arbitrary object.
func ambiguousLookup(resourceName, value string, n int) diag.Diagnostics {
	return diag.Diagnostics{diag.NewErrorDiagnostic(
		resourceName+" lookup is ambiguous",
		fmt.Sprintf("%d objects of type %s match '%s'. Reference the %s by ID instead (for example, the id attribute of its resource or data source).", n, resourceName, value, resourceName),
	)}
}
