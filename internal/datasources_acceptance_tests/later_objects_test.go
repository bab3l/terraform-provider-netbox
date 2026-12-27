package datasources_acceptance_tests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// laterDataSourceConfig returns one data source for each way to find the object
// of a resource named "test".
func laterDataSourceConfig(resourceType string, arguments ...string) string {
	var config string
	for _, argument := range arguments {
		config += fmt.Sprintf("data %[1]q \"by_%[2]s\" {\n  %[2]s = %[1]s.test.%[2]s\n}\n", resourceType, argument)
	}
	return config
}

func TestAccRackGroupDataSource(t *testing.T) {
	testutil.SkipWithout(t, netboxversion.RackGroups)
	t.Parallel()
	name := testutil.RandomSlug("tf-test-rack-group-ds")
	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterObjectCleanup("dcim/rack-groups/", "name", name)

	var checks []resource.TestCheckFunc
	for _, by := range []string{"by_id", "by_slug", "by_name"} {
		address := "data.netbox_rack_group." + by
		checks = append(checks,
			resource.TestCheckResourceAttrPair(address, "id", "netbox_rack_group.test", "id"),
			resource.TestCheckResourceAttr(address, "name", name),
			resource.TestCheckResourceAttr(address, "slug", name),
			resource.TestCheckResourceAttr(address, "display_name", name),
			resource.TestCheckResourceAttr(address, "description", "Row"),
			resource.TestCheckResourceAttr(address, "comments", "Comments"),
			resource.TestCheckResourceAttr(address, "tags.#", "0"),
		)
	}
	checks = append(checks,
		resource.TestCheckResourceAttr("data.netbox_rack.test", "group", name),
		resource.TestCheckResourceAttrPair("data.netbox_rack.test", "group_id", "netbox_rack_group.test", "id"),
	)
	config := fmt.Sprintf(`
resource "netbox_rack_group" "test" {
  name        = %[1]q
  slug        = %[1]q
  description = "Row"
  comments    = "Comments"
}

resource "netbox_site" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_rack" "test" {
  name  = %[1]q
  site  = netbox_site.test.id
  group = netbox_rack_group.test.slug
}

data "netbox_rack" "test" {
  id = netbox_rack.test.id
}
`, name) + laterDataSourceConfig("netbox_rack_group", "id", "slug", "name")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config, Check: resource.ComposeTestCheckFunc(checks...)},
			{Config: "data \"netbox_rack_group\" \"missing\" {\n  slug = \"" + name + "-missing\"\n}\n", ExpectError: regexp.MustCompile("Rack group not found")},
		},
	})
}

func TestAccCableBundleDataSource(t *testing.T) {
	testutil.SkipWithout(t, netboxversion.CableBundles)
	t.Parallel()
	name := testutil.RandomSlug("tf-test-cable-bundle-ds")
	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterObjectCleanup("dcim/cable-bundles/", "name", name)

	var checks []resource.TestCheckFunc
	for _, by := range []string{"by_id", "by_name"} {
		address := "data.netbox_cable_bundle." + by
		checks = append(checks,
			resource.TestCheckResourceAttrPair(address, "id", "netbox_cable_bundle.test", "id"),
			resource.TestCheckResourceAttr(address, "name", name),
			resource.TestCheckResourceAttr(address, "display_name", name),
			resource.TestCheckResourceAttr(address, "description", "Conduit"),
			resource.TestCheckResourceAttr(address, "comments", "Comments"),
		)
	}
	checks = append(checks,
		resource.TestCheckResourceAttr("data.netbox_cable.test", "bundle", name),
		resource.TestCheckResourceAttrPair("data.netbox_cable.test", "bundle_id", "netbox_cable_bundle.test", "id"),
	)
	config := fmt.Sprintf(`
resource "netbox_cable_bundle" "test" {
  name        = %[1]q
  description = "Conduit"
  comments    = "Comments"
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

resource "netbox_site" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_device" "test" {
  name        = %[1]q
  device_type = netbox_device_type.test.id
  role        = netbox_device_role.test.id
  site        = netbox_site.test.id
}

resource "netbox_interface" "a" {
  device = netbox_device.test.id
  name   = "a"
  type   = "1000base-t"
}

resource "netbox_interface" "b" {
  device = netbox_device.test.id
  name   = "b"
  type   = "1000base-t"
}

resource "netbox_cable" "test" {
  a_terminations = [{ object_type = "dcim.interface", object_id = netbox_interface.a.id }]
  b_terminations = [{ object_type = "dcim.interface", object_id = netbox_interface.b.id }]
  bundle         = netbox_cable_bundle.test.name
}

data "netbox_cable" "test" {
  id = netbox_cable.test.id
}
`, name) + laterDataSourceConfig("netbox_cable_bundle", "id", "name")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config, Check: resource.ComposeTestCheckFunc(checks...)},
			{Config: "data \"netbox_cable_bundle\" \"missing\" {\n  name = \"" + name + "-missing\"\n}\n", ExpectError: regexp.MustCompile("Cable bundle not found")},
		},
	})
}

func TestAccVirtualMachineTypeDataSource(t *testing.T) {
	testutil.SkipWithout(t, netboxversion.VirtualMachineTypes)
	t.Parallel()
	name := testutil.RandomSlug("tf-test-vm-type-ds")
	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterObjectCleanup("virtualization/virtual-machine-types/", "name", name)

	var checks []resource.TestCheckFunc
	for _, by := range []string{"by_id", "by_slug", "by_name"} {
		address := "data.netbox_virtual_machine_type." + by
		checks = append(checks,
			resource.TestCheckResourceAttrPair(address, "id", "netbox_virtual_machine_type.test", "id"),
			resource.TestCheckResourceAttr(address, "name", name),
			resource.TestCheckResourceAttr(address, "slug", name),
			resource.TestCheckResourceAttr(address, "default_platform", name),
			resource.TestCheckResourceAttrPair(address, "default_platform_id", "netbox_platform.test", "id"),
			resource.TestCheckResourceAttr(address, "default_vcpus", "1.5"),
			resource.TestCheckResourceAttr(address, "default_memory", "2048"),
			resource.TestCheckResourceAttr(address, "description", "Small"),
		)
	}
	checks = append(checks, resource.TestCheckResourceAttr("data.netbox_virtual_machine.test", "virtual_machine_type", name))
	config := fmt.Sprintf(`
resource "netbox_platform" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_virtual_machine_type" "test" {
  name             = %[1]q
  slug             = %[1]q
  default_platform = netbox_platform.test.id
  default_vcpus    = 1.5
  default_memory   = 2048
  description      = "Small"
}

resource "netbox_site" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_virtual_machine" "test" {
  name                 = %[1]q
  site                 = netbox_site.test.id
  virtual_machine_type = netbox_virtual_machine_type.test.id
}

data "netbox_virtual_machine" "test" {
  id = netbox_virtual_machine.test.id
}
`, name) + laterDataSourceConfig("netbox_virtual_machine_type", "id", "slug", "name")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config, Check: resource.ComposeTestCheckFunc(checks...)},
			{Config: "data \"netbox_virtual_machine_type\" \"missing\" {\n  slug = \"" + name + "-missing\"\n}\n", ExpectError: regexp.MustCompile("Virtual machine type not found")},
		},
	})
}

// The name and slug of a module bay type are only unique within a manufacturer.
func TestAccModuleBayTypeDataSource(t *testing.T) {
	testutil.SkipWithout(t, netboxversion.ModuleBayTypes)
	t.Parallel()
	name := testutil.RandomSlug("tf-test-mbt-ds")
	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterObjectCleanup("dcim/module-bay-types/", "name", name)

	config := fmt.Sprintf(`
resource "netbox_manufacturer" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_module_bay_type" "generic" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_module_bay_type" "test" {
  name         = %[1]q
  slug         = %[1]q
  manufacturer = netbox_manufacturer.test.id
  color        = "aa1409"
  description  = "Slot"
}

data "netbox_module_bay_type" "by_id" {
  id = netbox_module_bay_type.test.id
}

data "netbox_module_bay_type" "by_slug" {
  slug            = netbox_module_bay_type.test.slug
  manufacturer_id = netbox_manufacturer.test.id
}

data "netbox_module_bay_type" "by_name" {
  name            = netbox_module_bay_type.test.name
  manufacturer_id = netbox_manufacturer.test.id
}

data "netbox_module_bay_type" "generic" {
  id = netbox_module_bay_type.generic.id
}

resource "netbox_device_type" "test" {
  manufacturer = netbox_manufacturer.test.id
  model        = %[1]q
  slug         = %[1]q
}

resource "netbox_module_bay_template" "test" {
  device_type      = netbox_device_type.test.id
  name             = %[1]q
  module_bay_types = [netbox_module_bay_type.test.id]
}

resource "netbox_module_type" "test" {
  manufacturer     = netbox_manufacturer.test.id
  model            = %[1]q
  module_bay_types = [netbox_module_bay_type.test.id, netbox_module_bay_type.generic.id]
}

resource "netbox_device_role" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_site" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_device" "test" {
  name        = %[1]q
  device_type = netbox_device_type.test.id
  role        = netbox_device_role.test.id
  site        = netbox_site.test.id
  depends_on  = [netbox_module_bay_template.test]
}

resource "netbox_module_bay" "test" {
  device           = netbox_device.test.id
  name             = "extra"
  module_bay_types = [netbox_module_bay_type.generic.id]
}

data "netbox_module_bay_template" "test" {
  id = netbox_module_bay_template.test.id
}

data "netbox_module_type" "test" {
  id = netbox_module_type.test.id
}

data "netbox_module_bay" "test" {
  id = netbox_module_bay.test.id
}
`, name)
	checks := []resource.TestCheckFunc{
		resource.TestCheckNoResourceAttr("data.netbox_module_bay_type.generic", "manufacturer"),
		resource.TestCheckNoResourceAttr("data.netbox_module_bay_type.generic", "manufacturer_id"),
		resource.TestCheckNoResourceAttr("data.netbox_module_bay_type.generic", "color"),
		resource.TestCheckResourceAttr("data.netbox_module_bay_template.test", "module_bay_types.#", "1"),
		resource.TestCheckTypeSetElemAttrPair("data.netbox_module_bay_template.test", "module_bay_types.*", "netbox_module_bay_type.test", "id"),
		resource.TestCheckResourceAttr("data.netbox_module_type.test", "module_bay_types.#", "2"),
		resource.TestCheckResourceAttr("data.netbox_module_bay.test", "module_bay_types.#", "1"),
		resource.TestCheckTypeSetElemAttrPair("data.netbox_module_bay.test", "module_bay_types.*", "netbox_module_bay_type.generic", "id"),
	}
	for _, by := range []string{"by_id", "by_slug", "by_name"} {
		address := "data.netbox_module_bay_type." + by
		checks = append(checks,
			resource.TestCheckResourceAttrPair(address, "id", "netbox_module_bay_type.test", "id"),
			resource.TestCheckResourceAttr(address, "name", name),
			resource.TestCheckResourceAttr(address, "slug", name),
			resource.TestCheckResourceAttr(address, "manufacturer", name),
			resource.TestCheckResourceAttrPair(address, "manufacturer_id", "netbox_manufacturer.test", "id"),
			resource.TestCheckResourceAttr(address, "color", "aa1409"),
			resource.TestCheckResourceAttr(address, "description", "Slot"),
		)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config, Check: resource.ComposeTestCheckFunc(checks...)},
			{
				Config:      config + "data \"netbox_module_bay_type\" \"ambiguous\" {\n  slug = \"" + name + "\"\n}\n",
				ExpectError: regexp.MustCompile("Multiple module bay types found"),
			},
		},
	})
}

func TestAccLaterObjectsDataSource_unsupportedRelease(t *testing.T) {
	testutil.TestAccPreCheck(t)
	for name, capability := range map[string]netboxversion.Capability{
		"netbox_rack_group": netboxversion.RackGroups, "netbox_cable_bundle": netboxversion.CableBundles,
		"netbox_virtual_machine_type": netboxversion.VirtualMachineTypes, "netbox_module_bay_type": netboxversion.ModuleBayTypes,
	} {
		if since := capability.Since(); !testutil.NetBoxAtLeast(t, since.Major, since.Minor) {
			testutil.TestUnsupportedRelease(t, capability, map[string]string{name: fmt.Sprintf("data %q \"test\" {\n  name = \"x\"\n}\n", name)})
		}
	}
}
