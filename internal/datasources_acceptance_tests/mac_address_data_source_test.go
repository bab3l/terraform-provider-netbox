package datasources_acceptance_tests

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// macAddressDataSourceConfig returns a device interface and a VM interface with
// the same primary MAC address, as "device" and "vm".
func macAddressDataSourceConfig(name, slug, mac string) string {
	return fmt.Sprintf(`
resource "netbox_site" "test" {
  name = %[1]q
  slug = %[2]q
}

resource "netbox_manufacturer" "test" {
  name = %[1]q
  slug = %[2]q
}

resource "netbox_device_type" "test" {
  model        = %[1]q
  slug         = %[2]q
  manufacturer = netbox_manufacturer.test.id
}

resource "netbox_device_role" "test" {
  name  = %[1]q
  slug  = %[2]q
  color = "ff0000"
}

resource "netbox_device" "test" {
  name        = %[1]q
  device_type = netbox_device_type.test.id
  role        = netbox_device_role.test.id
  site        = netbox_site.test.id
}

resource "netbox_interface" "test" {
  device = netbox_device.test.id
  name   = "eth0"
  type   = "1000base-t"
}

resource "netbox_cluster_type" "test" {
  name = %[1]q
  slug = %[2]q
}

resource "netbox_cluster" "test" {
  name = %[1]q
  type = netbox_cluster_type.test.id
}

resource "netbox_virtual_machine" "test" {
  name    = %[1]q
  cluster = netbox_cluster.test.id
}

resource "netbox_vm_interface" "test" {
  virtual_machine = netbox_virtual_machine.test.id
  name            = "eth0"
}

resource "netbox_mac_address" "device" {
  mac_address          = %[3]q
  assigned_object_type = "dcim.interface"
  assigned_object_id   = netbox_interface.test.id
  description          = "Device"
  comments             = "On the device"
}

resource "netbox_interface_primary_mac_address" "test" {
  interface           = netbox_interface.test.id
  primary_mac_address = netbox_mac_address.device.id
}

resource "netbox_mac_address" "vm" {
  mac_address          = %[3]q
  assigned_object_type = "virtualization.vminterface"
  assigned_object_id   = netbox_vm_interface.test.id
}

resource "netbox_vm_interface_primary_mac_address" "test" {
  interface           = netbox_vm_interface.test.id
  primary_mac_address = netbox_mac_address.vm.id
}
`, name, slug, mac)
}

func registerMACAddressDataSourceCleanup(t *testing.T, name, slug string) {
	t.Helper()
	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterSiteCleanup(slug)
	cleanup.RegisterManufacturerCleanup(slug)
	cleanup.RegisterDeviceTypeCleanup(slug)
	cleanup.RegisterDeviceRoleCleanup(slug)
	cleanup.RegisterDeviceCleanup(name)
	cleanup.RegisterClusterTypeCleanup(slug)
	cleanup.RegisterClusterCleanup(name)
	cleanup.RegisterVirtualMachineCleanup(name)
}

func TestAccMACAddressDataSource_lookups(t *testing.T) {
	t.Parallel()

	name, slug, mac := testutil.RandomName("tf-test-mac-ds"), testutil.RandomSlug("tf-test-mac-ds"), testutil.RandomMACAddress()
	registerMACAddressDataSourceCleanup(t, name, slug)
	objects := macAddressDataSourceConfig(name, slug, mac)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		CheckDestroy:             testutil.CheckMACAddressDestroy,
		Steps: []resource.TestStep{
			{
				Config: objects + fmt.Sprintf(`
data "netbox_mac_address" "by_id" {
  id = netbox_mac_address.device.id
}

# Lower case finds it too.
data "netbox_mac_address" "device" {
  mac_address          = %[1]q
  assigned_object_type = "dcim.interface"
  assigned_object_id   = netbox_interface.test.id
  depends_on           = [netbox_mac_address.device, netbox_mac_address.vm]
}

data "netbox_mac_address" "vm" {
  mac_address          = %[1]q
  assigned_object_type = "virtualization.vminterface"
  assigned_object_id   = netbox_vm_interface.test.id
  depends_on           = [netbox_mac_address.device, netbox_mac_address.vm]
}
`, strings.ToLower(mac)),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("data.netbox_mac_address.by_id", "mac_address", mac),
					resource.TestCheckResourceAttr("data.netbox_mac_address.by_id", "assigned_object_type", "dcim.interface"),
					resource.TestCheckResourceAttrPair("data.netbox_mac_address.by_id", "assigned_object_id", "netbox_interface.test", "id"),
					resource.TestCheckResourceAttr("data.netbox_mac_address.by_id", "description", "Device"),
					resource.TestCheckResourceAttr("data.netbox_mac_address.by_id", "comments", "On the device"),
					resource.TestCheckResourceAttr("data.netbox_mac_address.by_id", "display_name", mac),
					resource.TestCheckResourceAttrPair("data.netbox_mac_address.device", "id", "netbox_mac_address.device", "id"),
					resource.TestCheckResourceAttrPair("data.netbox_mac_address.vm", "id", "netbox_mac_address.vm", "id"),
				),
			},
			{
				Config: objects + fmt.Sprintf(`
data "netbox_mac_address" "ambiguous" {
  mac_address = %q
  depends_on  = [netbox_mac_address.device, netbox_mac_address.vm]
}
`, mac),
				ExpectError: regexp.MustCompile(`Multiple MAC addresses found`),
			},
			{
				Config: objects + fmt.Sprintf(`
data "netbox_mac_address" "missing" {
  mac_address = %q
}
`, testutil.RandomMACAddress()),
				ExpectError: regexp.MustCompile(`MAC address not found`),
			},
		},
	})
}

// The interface data sources show the primary MAC address and its ID.
func TestAccInterfaceDataSources_primaryMACAddress(t *testing.T) {
	t.Parallel()

	name, slug, mac := testutil.RandomName("tf-test-mac-ds"), testutil.RandomSlug("tf-test-mac-ds"), testutil.RandomMACAddress()
	registerMACAddressDataSourceCleanup(t, name, slug)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		CheckDestroy:             testutil.CheckMACAddressDestroy,
		Steps: []resource.TestStep{{
			Config: macAddressDataSourceConfig(name, slug, mac) + `
data "netbox_interface" "test" {
  id = netbox_interface_primary_mac_address.test.interface
}

data "netbox_vm_interface" "test" {
  id = netbox_vm_interface_primary_mac_address.test.interface
}

data "netbox_interfaces" "test" {
  filter {
    name   = "device_id"
    values = [netbox_device.test.id]
  }
  depends_on = [netbox_interface_primary_mac_address.test]
}
`,
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("data.netbox_interface.test", "mac_address", mac),
				resource.TestCheckResourceAttrPair("data.netbox_interface.test", "primary_mac_address", "netbox_mac_address.device", "id"),
				resource.TestCheckResourceAttr("data.netbox_vm_interface.test", "mac_address", mac),
				resource.TestCheckResourceAttrPair("data.netbox_vm_interface.test", "primary_mac_address", "netbox_mac_address.vm", "id"),
				resource.TestCheckResourceAttr("data.netbox_interfaces.test", "interfaces.0.mac_address", mac),
				resource.TestCheckResourceAttrPair("data.netbox_interfaces.test", "interfaces.0.primary_mac_address", "netbox_mac_address.device", "id"),
			),
		}},
	})
}
