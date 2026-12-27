package testutil

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/bab3l/go-netbox"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// RegisterVirtualCircuitCleanup deletes, after the test, the virtual circuits
// with these circuit IDs, and the virtual circuit type, provider network,
// provider account and provider that have the given slug as their name.
func (c *CleanupResource) RegisterVirtualCircuitCleanup(name string, cids ...string) {
	c.t.Helper()
	api := c.client.CircuitsAPI
	// The cleanups run in the reverse order.
	c.RegisterProviderCleanup(name)
	c.registerCleanup("provider network "+name,
		func(ctx context.Context) ([]int64, error) {
			list, resp, err := api.CircuitsProviderNetworksList(ctx).Name([]string{name}).Execute()
			defer closeBody(resp)
			return objectIDs(list.GetResults(), err)
		},
		destroyFunc(func(ctx context.Context, id int64) (*http.Response, error) {
			return api.CircuitsProviderNetworksDestroy(ctx, id).Execute()
		}))
	c.registerCleanup("provider account "+name,
		func(ctx context.Context) ([]int64, error) {
			list, resp, err := api.CircuitsProviderAccountsList(ctx).Account([]string{name}).Execute()
			defer closeBody(resp)
			return objectIDs(list.GetResults(), err)
		},
		destroyFunc(func(ctx context.Context, id int64) (*http.Response, error) {
			return api.CircuitsProviderAccountsDestroy(ctx, id).Execute()
		}))
	c.registerCleanup("virtual circuit type "+name,
		func(ctx context.Context) ([]int64, error) {
			list, resp, err := api.CircuitsVirtualCircuitTypesList(ctx).Slug([]string{name}).Execute()
			defer closeBody(resp)
			return objectIDs(list.GetResults(), err)
		},
		destroyFunc(func(ctx context.Context, id int64) (*http.Response, error) {
			return api.CircuitsVirtualCircuitTypesDestroy(ctx, id).Execute()
		}))
	if len(cids) == 0 {
		return
	}
	c.registerCleanup(fmt.Sprintf("virtual circuit %v", cids),
		func(ctx context.Context) ([]int64, error) {
			list, resp, err := api.CircuitsVirtualCircuitsList(ctx).Cid(cids).Execute()
			defer closeBody(resp)
			return objectIDs(list.GetResults(), err)
		},
		destroyFunc(func(ctx context.Context, id int64) (*http.Response, error) {
			return api.CircuitsVirtualCircuitsDestroy(ctx, id).Execute()
		}))
}

// RegisterVLANTranslationPolicyCleanup deletes the VLAN translation policies
// with these names, and so their rules, after the test. Register it before the
// cleanup of the interfaces that use them: NetBox keeps a policy in use.
func (c *CleanupResource) RegisterVLANTranslationPolicyCleanup(names ...string) {
	c.t.Helper()
	api := c.client.IpamAPI
	c.registerCleanup(fmt.Sprintf("VLAN translation policy %v", names),
		func(ctx context.Context) ([]int64, error) {
			list, resp, err := api.IpamVlanTranslationPoliciesList(ctx).Name(names).Execute()
			defer closeBody(resp)
			return objectIDs(list.GetResults(), err)
		},
		destroyFunc(func(ctx context.Context, id int64) (*http.Response, error) {
			return api.IpamVlanTranslationPoliciesDestroy(ctx, id).Execute()
		}))
}

func destroyFunc(destroy func(context.Context, int64) (*http.Response, error)) func(context.Context, int64) error {
	return func(ctx context.Context, id int64) error {
		resp, err := destroy(ctx, id)
		defer closeBody(resp)
		return err
	}
}

// objectEndpoints reads and deletes the objects of a resource type by ID.
var objectEndpoints = map[string]struct {
	retrieve, destroy func(ctx context.Context, client *netbox.APIClient, id int64) (*http.Response, error)
}{
	"netbox_virtual_circuit": {
		func(ctx context.Context, client *netbox.APIClient, id int64) (*http.Response, error) {
			_, resp, err := client.CircuitsAPI.CircuitsVirtualCircuitsRetrieve(ctx, id).Execute()
			return resp, err
		},
		func(ctx context.Context, client *netbox.APIClient, id int64) (*http.Response, error) {
			return client.CircuitsAPI.CircuitsVirtualCircuitsDestroy(ctx, id).Execute()
		},
	},
	"netbox_virtual_circuit_termination": {
		func(ctx context.Context, client *netbox.APIClient, id int64) (*http.Response, error) {
			_, resp, err := client.CircuitsAPI.CircuitsVirtualCircuitTerminationsRetrieve(ctx, id).Execute()
			return resp, err
		},
		func(ctx context.Context, client *netbox.APIClient, id int64) (*http.Response, error) {
			return client.CircuitsAPI.CircuitsVirtualCircuitTerminationsDestroy(ctx, id).Execute()
		},
	},
	"netbox_virtual_circuit_type": {
		func(ctx context.Context, client *netbox.APIClient, id int64) (*http.Response, error) {
			_, resp, err := client.CircuitsAPI.CircuitsVirtualCircuitTypesRetrieve(ctx, id).Execute()
			return resp, err
		},
		func(ctx context.Context, client *netbox.APIClient, id int64) (*http.Response, error) {
			return client.CircuitsAPI.CircuitsVirtualCircuitTypesDestroy(ctx, id).Execute()
		},
	},
	"netbox_vlan_translation_policy": {
		func(ctx context.Context, client *netbox.APIClient, id int64) (*http.Response, error) {
			_, resp, err := client.IpamAPI.IpamVlanTranslationPoliciesRetrieve(ctx, id).Execute()
			return resp, err
		},
		func(ctx context.Context, client *netbox.APIClient, id int64) (*http.Response, error) {
			return client.IpamAPI.IpamVlanTranslationPoliciesDestroy(ctx, id).Execute()
		},
	},
	"netbox_vlan_translation_rule": {
		func(ctx context.Context, client *netbox.APIClient, id int64) (*http.Response, error) {
			_, resp, err := client.IpamAPI.IpamVlanTranslationRulesRetrieve(ctx, id).Execute()
			return resp, err
		},
		func(ctx context.Context, client *netbox.APIClient, id int64) (*http.Response, error) {
			return client.IpamAPI.IpamVlanTranslationRulesDestroy(ctx, id).Execute()
		},
	},
}

// CheckVirtualCircuitsAndVLANTranslationDestroy verifies that virtual circuits,
// VLAN translation policies and what belongs to them are gone.
func CheckVirtualCircuitsAndVLANTranslationDestroy(s *terraform.State) error {
	client, err := GetSharedClient()
	if err != nil {
		return fmt.Errorf("failed to get client: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for address, rs := range s.RootModule().Resources {
		endpoint, ok := objectEndpoints[rs.Type]
		if !ok || strings.HasPrefix(address, "data.") {
			continue
		}
		id, err := strconv.ParseInt(rs.Primary.ID, 10, 64)
		if err != nil {
			return fmt.Errorf("%s has the invalid ID %q: %w", address, rs.Primary.ID, err)
		}
		resp, err := endpoint.retrieve(ctx, client, id)
		closeBody(resp)
		if err == nil {
			return fmt.Errorf("%s with ID %d still exists", address, id)
		}
		if resp == nil || resp.StatusCode != http.StatusNotFound {
			return fmt.Errorf("reading %s with ID %d: %w", address, id, err)
		}
	}
	return nil
}

// DeleteObjectOfType returns a function that deletes an object of a virtual circuit or
// VLAN translation resource type outside Terraform.
func DeleteObjectOfType(t *testing.T, resourceType string) func(ctx context.Context, id string) error {
	t.Helper()
	endpoint, ok := objectEndpoints[resourceType]
	if !ok {
		t.Fatalf("no endpoint for %s", resourceType)
	}
	return func(ctx context.Context, id string) error {
		client, err := GetSharedClient()
		if err != nil {
			return err
		}
		parsed, err := strconv.ParseInt(id, 10, 64)
		if err != nil {
			return err
		}
		resp, err := endpoint.destroy(ctx, client, parsed)
		closeBody(resp)
		return err
	}
}
