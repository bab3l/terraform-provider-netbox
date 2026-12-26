package resources_acceptance_tests

// Regression tests for references whose slug or name starts with digits. They
// were read as the ID those digits spell, so the device type slug "9200-switch"
// referred to device type 9200.

import (
	"context"
	"fmt"
	"math/rand/v2"
	"regexp"
	"testing"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// The slug or name of every "named" object starts with the ID of the "other"
// object of the same type.
func numericPrefixConfig(name string) string {
	return fmt.Sprintf(`
resource "netbox_manufacturer" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_device_type" "other" {
  model        = "%[1]s-other"
  slug         = "%[1]s-other"
  manufacturer = netbox_manufacturer.test.id
}

resource "netbox_device_type" "named" {
  model        = "%[1]s-named"
  slug         = "${netbox_device_type.other.id}-%[1]s"
  manufacturer = netbox_manufacturer.test.id
}

resource "netbox_device_role" "test" {
  name  = %[1]q
  slug  = %[1]q
  color = "aa1409"
}

resource "netbox_site" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_device" "other" {
  name        = "%[1]s-other"
  device_type = netbox_device_type.other.id
  role        = netbox_device_role.test.id
  site        = netbox_site.test.id
}

resource "netbox_device" "named" {
  name        = "${netbox_device.other.id}-%[1]s"
  device_type = netbox_device_type.named.slug
  role        = netbox_device_role.test.id
  site        = netbox_site.test.id
}

resource "netbox_interface" "other" {
  name   = "eth0"
  type   = "virtual"
  device = netbox_device.other.id
}

resource "netbox_interface" "named" {
  name   = "eth0"
  type   = "virtual"
  device = netbox_device.named.name
}

data "netbox_interface" "test" {
  device     = netbox_device.named.name
  name       = "eth0"
  depends_on = [netbox_interface.other, netbox_interface.named]
}

resource "netbox_cluster_type" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_cluster" "test" {
  name = %[1]q
  type = netbox_cluster_type.test.id
}

resource "netbox_virtual_machine" "other" {
  name    = "%[1]s-other"
  cluster = netbox_cluster.test.id

  # NetBox sets this to the total size of the disks.
  lifecycle {
    ignore_changes = [disk]
  }
}

resource "netbox_virtual_machine" "named" {
  name    = "${netbox_virtual_machine.other.id}-%[1]s"
  cluster = netbox_cluster.test.id

  # NetBox sets this to the total size of the disks.
  lifecycle {
    ignore_changes = [disk]
  }
}

resource "netbox_virtual_disk" "other" {
  name            = "disk0"
  size            = "10"
  virtual_machine = netbox_virtual_machine.other.id
}

resource "netbox_virtual_disk" "named" {
  name            = "disk0"
  size            = "10"
  virtual_machine = netbox_virtual_machine.named.name
}

data "netbox_virtual_disk" "test" {
  virtual_machine = netbox_virtual_machine.named.name
  name            = "disk0"
  depends_on      = [netbox_virtual_disk.other, netbox_virtual_disk.named]
}
`, name)
}

func TestAccReferenceStartingWithDigits(t *testing.T) {
	t.Parallel()

	name := testutil.RandomSlug("tf-digits")
	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterManufacturerCleanup(name)
	cleanup.RegisterDeviceTypeCleanup(name + "-other")
	cleanup.RegisterDeviceRoleCleanup(name)
	cleanup.RegisterSiteCleanup(name)
	cleanup.RegisterDeviceCleanup(name + "-other")
	cleanup.RegisterClusterTypeCleanup(name)
	cleanup.RegisterClusterCleanup(name)
	cleanup.RegisterVirtualMachineCleanup(name + "-other")

	// The names of the "named" objects are known only after the first step.
	var deviceName, otherTypeID, namedTypeID string
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: numericPrefixConfig(name),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("netbox_device.named", "device_type", "netbox_device_type.named", "slug"),
					resource.TestCheckResourceAttrPair("data.netbox_interface.test", "id", "netbox_interface.named", "id"),
					resource.TestCheckResourceAttrPair("data.netbox_virtual_disk.test", "id", "netbox_virtual_disk.named", "id"),
					resource.TestCheckResourceAttrWith("netbox_device.named", "name", func(v string) error { deviceName = v; return nil }),
					resource.TestCheckResourceAttrWith("netbox_device_type.other", "id", func(v string) error { otherTypeID = v; return nil }),
					resource.TestCheckResourceAttrWith("netbox_device_type.named", "id", func(v string) error { namedTypeID = v; return nil }),
				),
			},
			{
				// What the misread slug left behind: a device of the wrong type.
				// The plan shows it, and applying it corrects the device.
				PreConfig: func() {
					if got := fmt.Sprint(refGetDevice(t, deviceName).DeviceType.GetId()); got != namedTypeID {
						t.Errorf("NetBox has device type %s, want %s", got, namedTypeID)
					}
					refPatchDevice(t, deviceName, func(r *netbox.PatchedWritableDeviceRequest) {
						r.SetDeviceType(utils.MustParseID(otherTypeID))
					})
				},
				Config: numericPrefixConfig(name),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("netbox_device.named", plancheck.ResourceActionUpdate),
				}},
				Check: func(*terraform.State) error {
					if got := fmt.Sprint(refGetDevice(t, deviceName).DeviceType.GetId()); got != namedTypeID {
						return fmt.Errorf("NetBox has device type %s, want %s", got, namedTypeID)
					}
					return nil
				},
			},
		},
	})
}

// Where only an ID is accepted, a value that merely starts with digits is an
// error instead of the ID those digits spell.
func TestAccIDFollowedByOtherCharacters(t *testing.T) {
	t.Parallel()

	name := testutil.RandomSlug("tf-digits-id")
	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterSiteCleanup(name)
	site := fmt.Sprintf(`
resource "netbox_site" "test" {
  name = %[1]q
  slug = %[1]q
}
`, name)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: site,
			},
			{
				// Data source id.
				Config: site + `
data "netbox_site" "test" {
  id = "${netbox_site.test.id}-site"
}
`,
				ExpectError: regexp.MustCompile(`Site ID must be a\s+number`),
			},
			{
				// Import ID.
				Config:        site,
				ResourceName:  "netbox_site.test",
				ImportState:   true,
				ImportStateId: "1-site",
				ExpectError:   regexp.MustCompile(`1-site`),
			},
			{
				// A route target's name, where its ID is expected.
				Config: site + fmt.Sprintf(`
resource "netbox_l2vpn" "test" {
  name           = %[1]q
  slug           = %[1]q
  type           = "vxlan"
  import_targets = ["65000:1"]
}
`, name),
				ExpectError: regexp.MustCompile(`Invalid route target ID`),
			},
		},
	})
}

// A circuit whose CID is a number above the int32 range can be referenced by
// that CID, as in provider 0.1.x.
func TestAccReferenceLargeNumber(t *testing.T) {
	t.Parallel()

	name := testutil.RandomSlug("tf-digits-cid")
	cid := fmt.Sprintf("9%09d", rand.IntN(1_000_000_000)) // #nosec G404 -- a test name
	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterProviderCleanup(name)
	cleanup.RegisterCircuitTypeCleanup(name)
	cleanup.RegisterCircuitCleanup(cid)
	cleanup.RegisterCircuitGroupCleanup(name)
	config := fmt.Sprintf(`
resource "netbox_provider" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_circuit_type" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_circuit" "test" {
  cid              = %[2]q
  circuit_provider = netbox_provider.test.id
  type             = netbox_circuit_type.test.id
}

resource "netbox_circuit_group" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_circuit_group_assignment" "test" {
  group_id   = netbox_circuit_group.test.id
  circuit_id = netbox_circuit.test.cid
}
`, name, cid)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("netbox_circuit_group_assignment.test", "circuit_id", cid),
					func(s *terraform.State) error {
						want, err := refStateID(s, "netbox_circuit.test")
						if err != nil {
							return err
						}
						id, err := refStateID(s, "netbox_circuit_group_assignment.test")
						if err != nil {
							return err
						}
						client, err := testutil.GetSharedClient()
						if err != nil {
							return err
						}
						assignment, _, err := client.CircuitsAPI.CircuitsCircuitGroupAssignmentsRetrieve(context.Background(), id).Execute()
						if err != nil {
							return err
						}
						got := assignment.GetMemberId()
						if circuit := utils.GetLegacyObject(assignment.AdditionalProperties, "circuit"); circuit != nil {
							got = circuit.GetId() // NetBox 4.1
						}
						if got != want {
							return fmt.Errorf("the assignment has circuit %d, want %d", got, want)
						}
						return nil
					},
				),
			},
			{
				Config:   config,
				PlanOnly: true,
			},
		},
	})
}
