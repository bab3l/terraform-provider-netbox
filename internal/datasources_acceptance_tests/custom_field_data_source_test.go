package datasources_acceptance_tests

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccCustomFieldDataSource_IDPreservation(t *testing.T) {
	t.Parallel()

	// Custom field names only allow alphanumeric and underscores
	name := strings.ReplaceAll(testutil.RandomName("tf_test_cf_ds_id"), "-", "_")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccCustomFieldDataSourceConfig(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("data.netbox_custom_field.test", "id"),
					resource.TestCheckResourceAttr("data.netbox_custom_field.test", "name", name),
				),
			},
		},
	})
}

func TestAccCustomFieldDataSource_basic(t *testing.T) {
	t.Parallel()

	// Custom field names only allow alphanumeric and underscores
	name := strings.ReplaceAll(testutil.RandomName("tf_test_cf_ds"), "-", "_")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccCustomFieldDataSourceConfig(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("data.netbox_custom_field.test", "name", name),
					resource.TestCheckResourceAttr("data.netbox_custom_field.test", "type", "text"),
				),
			},
		},
	})
}

func TestAccCustomFieldDataSource_byName(t *testing.T) {
	t.Parallel()

	// Custom field names only allow alphanumeric and underscores
	name := strings.ReplaceAll(testutil.RandomName("tf_test_cf_ds"), "-", "_")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccCustomFieldDataSourceConfigByName(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("data.netbox_custom_field.test", "name", name),
					resource.TestCheckResourceAttr("data.netbox_custom_field.test", "type", "text"),
				),
			},
		},
	})
}

func TestAccCustomFieldDataSource_validationLimits(t *testing.T) {
	t.Parallel()
	testutil.TestAccPreCheck(t)

	name := strings.ReplaceAll(testutil.RandomName("tf_test_cf_ds_lim"), "-", "_")
	config := func(minimum, maximum string) string {
		return fmt.Sprintf(`
resource "netbox_custom_field" "test" {
  name               = %q
  type               = "decimal"
  object_types       = ["dcim.site"]
  validation_minimum = %s
  validation_maximum = %s
}

data "netbox_custom_field" "test" {
  id = netbox_custom_field.test.id
}
`, name, minimum, maximum)
	}
	check := func(minimum, maximum string) resource.TestCheckFunc {
		return resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckResourceAttr("netbox_custom_field.test", "validation_minimum", minimum),
			resource.TestCheckResourceAttr("netbox_custom_field.test", "validation_maximum", maximum),
			resource.TestCheckResourceAttr("data.netbox_custom_field.test", "validation_minimum", minimum),
			resource.TestCheckResourceAttr("data.netbox_custom_field.test", "validation_maximum", maximum),
		)
	}

	steps := []resource.TestStep{
		{Config: config("10", "20.0"), Check: check("10", "20")},
		{Config: config("10.0", "2e1"), PlanOnly: true},
		{ResourceName: "netbox_custom_field.test", ImportState: true, ImportStateVerify: true},
	}
	// NetBox 4.4 changed the limits from integers to decimals:
	// https://github.com/netbox-community/netbox/blob/main/docs/release-notes/version-4.4.md
	if testutil.NetBoxAtLeast(t, 4, 4) {
		steps = append(steps,
			resource.TestStep{Config: config("0.1", "99.9999"), Check: check("0.1", "99.9999")},
			resource.TestStep{Config: config("0.10", "99.9999"), PlanOnly: true},
			resource.TestStep{ResourceName: "netbox_custom_field.test", ImportState: true, ImportStateVerify: true},
			// Arithmetic gives a number that isn't exactly 0.3.
			resource.TestStep{Config: config("0.1 + 0.2", "20")},
		)
	} else {
		steps = append(steps, resource.TestStep{
			Config:      config("10", "20.5"),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`NetBox 4\.4`),
		})
	}
	// Removing the limits clears them.
	steps = append(steps, resource.TestStep{
		Config: config("null", "null"),
		Check: resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckNoResourceAttr("netbox_custom_field.test", "validation_minimum"),
			resource.TestCheckNoResourceAttr("data.netbox_custom_field.test", "validation_minimum"),
			resource.TestCheckNoResourceAttr("data.netbox_custom_field.test", "validation_maximum"),
		),
	})

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps:                    steps,
	})
}

func testAccCustomFieldDataSourceConfig(name string) string {
	return fmt.Sprintf(`
resource "netbox_custom_field" "test" {
  name         = "%s"
  type         = "text"
  object_types = ["dcim.site"]
}

data "netbox_custom_field" "test" {
  id = netbox_custom_field.test.id
}
`, name)
}

func testAccCustomFieldDataSourceConfigByName(name string) string {
	return fmt.Sprintf(`
resource "netbox_custom_field" "test" {
  name         = "%s"
  type         = "text"
  object_types = ["dcim.site"]
}

data "netbox_custom_field" "test" {
  name = netbox_custom_field.test.name
}
`, name)
}
