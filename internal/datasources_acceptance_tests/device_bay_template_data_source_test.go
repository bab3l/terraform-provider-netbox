package datasources_acceptance_tests

import (
	"fmt"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccDeviceBayTemplateDataSource_IDPreservation(t *testing.T) {
	t.Parallel()

	name := testutil.RandomName("tf-test-dbt-ds-id")
	manufacturerName := testutil.RandomName("tf-test-mfr-id")
	manufacturerSlug := testutil.RandomSlug("tf-test-mfr-id")
	deviceTypeName := testutil.RandomName("tf-test-dt-id")
	deviceTypeSlug := testutil.RandomSlug("tf-test-dt-id")

	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterDeviceBayTemplateCleanup(name)
	cleanup.RegisterDeviceTypeCleanup(deviceTypeSlug)
	cleanup.RegisterManufacturerCleanup(manufacturerSlug)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		CheckDestroy: testutil.ComposeCheckDestroy(
			testutil.CheckDeviceBayTemplateDestroy,
			testutil.CheckDeviceTypeDestroy,
			testutil.CheckManufacturerDestroy,
		),
		Steps: []resource.TestStep{
			{
				Config: testAccDeviceBayTemplateDataSourceConfig(name, manufacturerName, manufacturerSlug, deviceTypeName, deviceTypeSlug),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("data.netbox_device_bay_template.test", "id"),
					resource.TestCheckResourceAttr("data.netbox_device_bay_template.test", "name", name),
				),
			},
		},
	})
}

func TestAccDeviceBayTemplateDataSource_basic(t *testing.T) {
	t.Parallel()

	// Generate unique names
	name := testutil.RandomName("tf-test-dbt-ds")
	manufacturerName := testutil.RandomName("tf-test-mfr")
	manufacturerSlug := testutil.RandomSlug("tf-test-mfr")
	deviceTypeName := testutil.RandomName("tf-test-dt")
	deviceTypeSlug := testutil.RandomSlug("tf-test-dt")

	// Register cleanup
	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterDeviceBayTemplateCleanup(name)
	cleanup.RegisterDeviceTypeCleanup(deviceTypeSlug)
	cleanup.RegisterManufacturerCleanup(manufacturerSlug)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		CheckDestroy: testutil.ComposeCheckDestroy(
			testutil.CheckDeviceBayTemplateDestroy,
			testutil.CheckDeviceTypeDestroy,
			testutil.CheckManufacturerDestroy,
		),
		Steps: []resource.TestStep{
			{
				Config: testAccDeviceBayTemplateDataSourceConfig(name, manufacturerName, manufacturerSlug, deviceTypeName, deviceTypeSlug),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("data.netbox_device_bay_template.test", "id"),
					resource.TestCheckResourceAttr("data.netbox_device_bay_template.test", "name", name),
					resource.TestCheckResourceAttrSet("data.netbox_device_bay_template.test", "device_type"),
				),
			},
		},
	})
}

func testAccDeviceBayTemplateDataSourceConfig(name, manufacturerName, manufacturerSlug, deviceTypeName, deviceTypeSlug string) string {
	return fmt.Sprintf(`

provider "netbox" {}

resource "netbox_manufacturer" "test" {
  name = %q
  slug = %q
}

resource "netbox_device_type" "test" {
  model          = %q
  slug           = %q
  manufacturer   = netbox_manufacturer.test.slug
  subdevice_role = "parent"
}

resource "netbox_device_bay_template" "test" {
  device_type = netbox_device_type.test.id
  name        = %q
}

data "netbox_device_bay_template" "test" {
  id = netbox_device_bay_template.test.id
}
`, manufacturerName, manufacturerSlug, deviceTypeName, deviceTypeSlug, name)

}
func TestAccDeviceBayTemplateDataSource_byNameAndDeviceType(t *testing.T) {
	t.Parallel()

	// Generate unique names
	name := testutil.RandomName("tf-test-dbt-ds")
	manufacturerName := testutil.RandomName("tf-test-mfr")
	manufacturerSlug := testutil.RandomSlug("tf-test-mfr")
	deviceTypeName := testutil.RandomName("tf-test-dt")
	deviceTypeSlug := testutil.RandomSlug("tf-test-dt")

	// Register cleanup
	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterDeviceBayTemplateCleanup(name)
	cleanup.RegisterDeviceTypeCleanup(deviceTypeSlug)
	cleanup.RegisterManufacturerCleanup(manufacturerSlug)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		CheckDestroy: testutil.ComposeCheckDestroy(
			testutil.CheckDeviceBayTemplateDestroy,
			testutil.CheckDeviceTypeDestroy,
			testutil.CheckManufacturerDestroy,
		),
		Steps: []resource.TestStep{
			{
				Config: testAccDeviceBayTemplateDataSourceConfigByNameAndDeviceType(name, manufacturerName, manufacturerSlug, deviceTypeName, deviceTypeSlug),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("data.netbox_device_bay_template.test", "id"),
					resource.TestCheckResourceAttr("data.netbox_device_bay_template.test", "name", name),
					resource.TestCheckResourceAttrSet("data.netbox_device_bay_template.test", "device_type"),
				),
			},
		},
	})
}

func testAccDeviceBayTemplateDataSourceConfigByNameAndDeviceType(name, manufacturerName, manufacturerSlug, deviceTypeName, deviceTypeSlug string) string {
	return fmt.Sprintf(`

provider "netbox" {}

resource "netbox_manufacturer" "test" {
  name = %q
  slug = %q
}

resource "netbox_device_type" "test" {
  model          = %q
  slug           = %q
  manufacturer   = netbox_manufacturer.test.slug
  subdevice_role = "parent"
}

resource "netbox_device_bay_template" "test" {
  device_type = netbox_device_type.test.id
  name        = %q
}

data "netbox_device_bay_template" "test" {
  name        = netbox_device_bay_template.test.name
  device_type = netbox_device_type.test.id
}
`, manufacturerName, manufacturerSlug, deviceTypeName, deviceTypeSlug, name)
}

// Two device types have a template of the same name; the slug picks one.
func TestAccDeviceBayTemplateDataSource_byNameAndDeviceTypeSlug(t *testing.T) {
	t.Parallel()

	name := testutil.RandomSlug("tf-test-dbt-ds-slug")
	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterDeviceTypeCleanup(name + "-0")
	cleanup.RegisterDeviceTypeCleanup(name + "-1")
	cleanup.RegisterManufacturerCleanup(name)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "netbox_manufacturer" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_device_type" "test" {
  count          = 2
  model          = "%[1]s-${count.index}"
  slug           = "%[1]s-${count.index}"
  manufacturer   = netbox_manufacturer.test.id
  subdevice_role = "parent"
}

resource "netbox_device_bay_template" "test" {
  count       = 2
  device_type = netbox_device_type.test[count.index].id
  name        = %[1]q
}

data "netbox_device_bay_template" "test" {
  name        = %[1]q
  device_type = netbox_device_type.test[1].slug
  depends_on  = [netbox_device_bay_template.test]
}
`, name),
				Check: resource.TestCheckResourceAttrPair(
					"data.netbox_device_bay_template.test", "id",
					`netbox_device_bay_template.test.1`, "id",
				),
			},
		},
	})
}
