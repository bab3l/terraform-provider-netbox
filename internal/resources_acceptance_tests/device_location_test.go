package resources_acceptance_tests

import (
	"fmt"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

// NetBox gives a racked device its rack's location. When location isn't
// configured the provider reports that value instead of failing with
// "Provider produced inconsistent result after apply".
func TestAccDeviceResource_locationFromRack(t *testing.T) {
	t.Parallel()

	prefix := testutil.RandomName("tf-test-devloc")
	registerDeviceLocationCleanup(t, prefix)

	const (
		device    = "netbox_device.test"
		rackA     = "rack = netbox_rack.a.id"
		rackB     = "rack = netbox_rack.b.id"
		rackNone  = "rack = netbox_rack.none.id"
		locationA = "location = netbox_location.a.slug"
	)
	// Attributes of the device, with rack A in the given location.
	step := func(rackALocation, attrs string, checks ...resource.TestCheckFunc) resource.TestStep {
		return resource.TestStep{
			Config: testAccDeviceLocationConfig(prefix, rackALocation, attrs),
			Check:  resource.ComposeAggregateTestCheckFunc(checks...),
		}
	}
	noop := func(attrs string) resource.TestStep {
		s := step("a", attrs)
		s.ConfigPlanChecks.PreApply = []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}
		return s
	}
	locationIs := func(name string) resource.TestCheckFunc {
		return resource.TestCheckResourceAttrPair(device, "location", "netbox_location."+name, "id")
	}
	noLocation := resource.TestCheckNoResourceAttr(device, "location")
	slugKept := resource.TestCheckResourceAttr(device, "location", prefix+"-a")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		CheckDestroy:             testutil.CheckDeviceDestroy,
		Steps: []resource.TestStep{
			step("a", rackA, locationIs("a")),
			{
				ResourceName:            device,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"device_type", "role", "site", "rack"},
			},
			// Unrelated change, then the rack spelled differently.
			step("a", rackA+"\n  description = \"changed\"", locationIs("a")),
			step("a", "rack = netbox_rack.a.name", locationIs("a")),
			// Another rack, a rack without a location, and back.
			step("a", rackB, locationIs("b")),
			step("a", rackNone, noLocation),
			step("a", rackA, locationIs("a")),
			// The rack moves, alone or in the same apply as a device change.
			step("b", rackA+"\n  description = \"moved\"", locationIs("b")),
			step("a", rackA+"\n  description = \"moved\""),
			step("a", rackA+"\n  description = \"moved\"", locationIs("a")),
			// Configured location, then no longer configured.
			step("a", rackA+"\n  "+locationA, slugKept),
			noop(rackA),
			step("a", rackNone, noLocation),
			// Rack removed.
			step("a", rackA, locationIs("a")),
			step("a", "", noLocation),
			// No rack at all.
			step("a", locationA, slugKept),
			step("a", "", noLocation),
		},
	})
}

// Racked devices imported from NetBox plan no changes when the configuration
// leaves location out.
func TestAccDeviceResource_locationFromRackImportedState(t *testing.T) {
	t.Parallel()

	prefix := testutil.RandomName("tf-test-devlocimp")
	registerDeviceLocationCleanup(t, prefix)
	config := testAccDeviceLocationConfig(prefix, "a", "rack = netbox_rack.a.id")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		CheckDestroy:             testutil.CheckDeviceDestroy,
		Steps: []resource.TestStep{
			{Config: config},
			{
				Config:          config,
				ResourceName:    "netbox_device.test",
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithID,
			},
		},
	})
}

func registerDeviceLocationCleanup(t *testing.T, prefix string) {
	t.Helper()
	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterSiteCleanup(prefix)
	cleanup.RegisterManufacturerCleanup(prefix)
	cleanup.RegisterDeviceTypeCleanup(prefix)
	cleanup.RegisterDeviceRoleCleanup(prefix)
	cleanup.RegisterLocationCleanup(prefix + "-a")
	cleanup.RegisterLocationCleanup(prefix + "-b")
	cleanup.RegisterRackCleanup(prefix + "-a")
	cleanup.RegisterRackCleanup(prefix + "-b")
	cleanup.RegisterRackCleanup(prefix + "-none")
	cleanup.RegisterDeviceCleanup(prefix)
}

func testAccDeviceLocationConfig(prefix, rackALocation, deviceAttrs string) string {
	return fmt.Sprintf(`
resource "netbox_site" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_location" "a" {
  name = "%[1]s A"
  slug = "%[1]s-a"
  site = netbox_site.test.id
}

resource "netbox_location" "b" {
  name = "%[1]s B"
  slug = "%[1]s-b"
  site = netbox_site.test.id
}

resource "netbox_rack" "a" {
  name     = "%[1]s-a"
  site     = netbox_site.test.id
  location = netbox_location.%[2]s.id
}

resource "netbox_rack" "b" {
  name     = "%[1]s-b"
  site     = netbox_site.test.id
  location = netbox_location.b.id
}

resource "netbox_rack" "none" {
  name = "%[1]s-none"
  site = netbox_site.test.id
}

resource "netbox_manufacturer" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_device_type" "test" {
  manufacturer = netbox_manufacturer.test.id
  model        = %[1]q
  slug         = %[1]q
}

resource "netbox_device_role" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_device" "test" {
  name        = %[1]q
  site        = netbox_site.test.id
  device_type = netbox_device_type.test.id
  role        = netbox_device_role.test.id
  %[3]s
}
`, prefix, rackALocation, deviceAttrs)
}
