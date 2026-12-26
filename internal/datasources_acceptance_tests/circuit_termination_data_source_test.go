package datasources_acceptance_tests

import (
	"fmt"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccCircuitTerminationDataSource_IDPreservation(t *testing.T) {
	testutil.SkipNetBoxFrom(t, 4, 2, "B2: circuit termination site/provider_network became termination_type and termination_id")
	t.Parallel()

	siteName := testutil.RandomName("ct-ds-id-site")
	siteSlug := testutil.RandomSlug("ct-ds-id-site")
	providerName := testutil.RandomName("ct-ds-id-provider")
	providerSlug := testutil.RandomSlug("ct-ds-id-provider")
	circuitTypeName := testutil.RandomName("ct-ds-id-circuit-type")
	circuitTypeSlug := testutil.RandomSlug("ct-ds-id-circuit-type")
	cid := testutil.RandomName("ct-ds-id-circuit")

	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterSiteCleanup(siteSlug)
	cleanup.RegisterProviderCleanup(providerSlug)
	cleanup.RegisterCircuitTypeCleanup(circuitTypeSlug)
	cleanup.RegisterCircuitCleanup(cid)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		CheckDestroy: testutil.ComposeCheckDestroy(
			testutil.CheckSiteDestroy,
			testutil.CheckProviderDestroy,
			testutil.CheckCircuitTypeDestroy,
			testutil.CheckCircuitDestroy,
		),
		Steps: []resource.TestStep{
			{
				Config: testAccCircuitTerminationDataSourceConfig(siteName, siteSlug, providerName, providerSlug, circuitTypeName, circuitTypeSlug, cid),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("data.netbox_circuit_termination.test", "id"),
					resource.TestCheckResourceAttr("data.netbox_circuit_termination.test", "term_side", "A"),
					resource.TestCheckResourceAttr("data.netbox_circuit_termination.test", "port_speed", "1000"),
					resource.TestCheckResourceAttrSet("data.netbox_circuit_termination.test", "circuit"),
					resource.TestCheckResourceAttrPair("data.netbox_circuit_termination.test", "site", "netbox_site.test", "id"),
					resource.TestCheckResourceAttrPair("data.netbox_circuit_termination.test", "site_name", "netbox_site.test", "name"),
					resource.TestCheckNoResourceAttr("data.netbox_circuit_termination.test", "provider_network"),
					resource.TestCheckResourceAttr("data.netbox_circuit_termination.test", "termination_type", "dcim.site"),
					resource.TestCheckResourceAttrPair("data.netbox_circuit_termination.test", "termination_id", "netbox_site.test", "id"),
				),
			},
		},
	})
}

func TestAccCircuitTerminationDataSource_byID(t *testing.T) {
	testutil.SkipNetBoxFrom(t, 4, 2, "B2: circuit termination site/provider_network became termination_type and termination_id")
	t.Parallel()

	siteName := testutil.RandomName("site")
	siteSlug := testutil.RandomSlug("site")
	providerName := testutil.RandomName("provider")
	providerSlug := testutil.RandomSlug("provider")
	circuitTypeName := testutil.RandomName("circuit-type")
	circuitTypeSlug := testutil.RandomSlug("circuit-type")
	cid := testutil.RandomName("circuit")

	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterSiteCleanup(siteSlug)
	cleanup.RegisterProviderCleanup(providerSlug)
	cleanup.RegisterCircuitTypeCleanup(circuitTypeSlug)
	cleanup.RegisterCircuitCleanup(cid)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		CheckDestroy: testutil.ComposeCheckDestroy(
			testutil.CheckSiteDestroy,
			testutil.CheckProviderDestroy,
			testutil.CheckCircuitTypeDestroy,
			testutil.CheckCircuitDestroy,
		),
		Steps: []resource.TestStep{
			{
				Config: testAccCircuitTerminationDataSourceConfig(siteName, siteSlug, providerName, providerSlug, circuitTypeName, circuitTypeSlug, cid),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("data.netbox_circuit_termination.test", "term_side", "A"),
					resource.TestCheckResourceAttr("data.netbox_circuit_termination.test", "port_speed", "1000"),
					resource.TestCheckResourceAttrSet("data.netbox_circuit_termination.test", "circuit"),
					resource.TestCheckResourceAttrPair("data.netbox_circuit_termination.test", "site", "netbox_site.test", "id"),
					resource.TestCheckResourceAttrPair("data.netbox_circuit_termination.test", "site_name", "netbox_site.test", "name"),
					resource.TestCheckNoResourceAttr("data.netbox_circuit_termination.test", "provider_network"),
					resource.TestCheckResourceAttr("data.netbox_circuit_termination.test", "termination_type", "dcim.site"),
					resource.TestCheckResourceAttrPair("data.netbox_circuit_termination.test", "termination_id", "netbox_site.test", "id"),
				),
			},
		},
	})
}

// TestAccCircuitTerminationDataSource_otherTargets reads terminations that
// attach to something other than a site.
func TestAccCircuitTerminationDataSource_otherTargets(t *testing.T) {
	t.Parallel()

	name := testutil.RandomSlug("ct-ds-target")
	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterProviderCleanup(name)
	cleanup.RegisterCircuitTypeCleanup(name)
	cleanup.RegisterRegionCleanup(name)
	cleanup.RegisterCircuitCleanup(name)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "netbox_provider" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_provider_network" "test" {
  name             = %[1]q
  circuit_provider = netbox_provider.test.id
}

resource "netbox_region" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_circuit_type" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_circuit" "test" {
  cid              = %[1]q
  circuit_provider = netbox_provider.test.id
  type             = netbox_circuit_type.test.id
}

resource "netbox_circuit_termination" "network" {
  circuit          = netbox_circuit.test.id
  term_side        = "A"
  termination_type = "circuits.providernetwork"
  termination_id   = netbox_provider_network.test.id
}

resource "netbox_circuit_termination" "region" {
  circuit          = netbox_circuit.test.id
  term_side        = "Z"
  termination_type = "dcim.region"
  termination_id   = netbox_region.test.id
}

data "netbox_circuit_termination" "network" {
  id = netbox_circuit_termination.network.id
}

data "netbox_circuit_termination" "region" {
  id = netbox_circuit_termination.region.id
}
`, name),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.netbox_circuit_termination.network", "termination_type", "circuits.providernetwork"),
					resource.TestCheckResourceAttrPair("data.netbox_circuit_termination.network", "termination_id", "netbox_provider_network.test", "id"),
					resource.TestCheckResourceAttrPair("data.netbox_circuit_termination.network", "provider_network", "netbox_provider_network.test", "id"),
					resource.TestCheckNoResourceAttr("data.netbox_circuit_termination.network", "site"),
					resource.TestCheckNoResourceAttr("data.netbox_circuit_termination.network", "site_name"),
					resource.TestCheckResourceAttr("data.netbox_circuit_termination.region", "termination_type", "dcim.region"),
					resource.TestCheckResourceAttrPair("data.netbox_circuit_termination.region", "termination_id", "netbox_region.test", "id"),
					resource.TestCheckNoResourceAttr("data.netbox_circuit_termination.region", "site"),
					resource.TestCheckNoResourceAttr("data.netbox_circuit_termination.region", "provider_network"),
				),
			},
		},
	})
}

func testAccCircuitTerminationDataSourceConfig(siteName, siteSlug, providerName, providerSlug, circuitTypeName, circuitTypeSlug, cid string) string {
	return fmt.Sprintf(`
resource "netbox_site" "test" {
  name = "%s"
  slug = "%s"
}

resource "netbox_provider" "test" {
  name = "%s"
  slug = "%s"
}

resource "netbox_circuit_type" "test" {
  name = "%s"
  slug = "%s"
}

resource "netbox_circuit" "test" {
  cid              = "%s"
  circuit_provider = netbox_provider.test.id
  type             = netbox_circuit_type.test.id
  status           = "active"
}

resource "netbox_circuit_termination" "test" {
  circuit    = netbox_circuit.test.id
  term_side  = "A"
  site       = netbox_site.test.id
  port_speed = 1000
}

data "netbox_circuit_termination" "test" {
  id = netbox_circuit_termination.test.id
}
`, siteName, siteSlug, providerName, providerSlug, circuitTypeName, circuitTypeSlug, cid)
}
