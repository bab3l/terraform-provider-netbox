package testutil

import (
	"context"
	"os"
	"testing"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// CreateVirtualCircuit creates a virtual circuit and what it depends on through
// the API, since the provider has no resource for it, and deletes them when the
// test ends. It returns the virtual circuit's ID and skips the test unless
// acceptance tests are enabled. Requires NetBox 4.2 or later.
func CreateVirtualCircuit(t *testing.T) int64 {
	t.Helper()
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
	}
	TestAccPreCheck(t)
	client, err := GetSharedClient()
	if err != nil {
		t.Fatalf("Failed to get shared client: %v", err)
	}
	ctx := context.Background()
	api := client.CircuitsAPI
	name := RandomSlug("tf-test-vc")

	created := func(what string, err error, destroy func() error) {
		t.Helper()
		if err != nil {
			t.Fatalf("Failed to create %s: %v", what, err)
		}
		t.Cleanup(func() {
			if err := destroy(); err != nil {
				t.Logf("Cleanup: failed to delete %s %s: %v", what, name, err)
			}
		})
	}

	provider, resp, err := api.CircuitsProvidersCreate(ctx).ProviderRequest(*netbox.NewProviderRequest(name, name)).Execute()
	utils.CloseResponseBody(resp)
	created("provider", err, func() error {
		resp, err := api.CircuitsProvidersDestroy(ctx, provider.GetId()).Execute()
		utils.CloseResponseBody(resp)
		return err
	})
	network, resp, err := api.CircuitsProviderNetworksCreate(ctx).ProviderNetworkRequest(*netbox.NewProviderNetworkRequest(provider.GetId(), name)).Execute()
	utils.CloseResponseBody(resp)
	created("provider network", err, func() error {
		resp, err := api.CircuitsProviderNetworksDestroy(ctx, network.GetId()).Execute()
		utils.CloseResponseBody(resp)
		return err
	})
	circuitType, resp, err := api.CircuitsVirtualCircuitTypesCreate(ctx).VirtualCircuitTypeRequest(*netbox.NewVirtualCircuitTypeRequest(name, name)).Execute()
	utils.CloseResponseBody(resp)
	created("virtual circuit type", err, func() error {
		resp, err := api.CircuitsVirtualCircuitTypesDestroy(ctx, circuitType.GetId()).Execute()
		utils.CloseResponseBody(resp)
		return err
	})
	circuit, resp, err := api.CircuitsVirtualCircuitsCreate(ctx).WritableVirtualCircuitRequest(*netbox.NewWritableVirtualCircuitRequest(name, network.GetId(), circuitType.GetId())).Execute()
	utils.CloseResponseBody(resp)
	created("virtual circuit", err, func() error {
		resp, err := api.CircuitsVirtualCircuitsDestroy(ctx, circuit.GetId()).Execute()
		utils.CloseResponseBody(resp)
		return err
	})
	return circuit.GetId()
}
