package resources_acceptance_tests

import (
	"fmt"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

// NetBox can't move a component template to another device or module type, so
// changing the parent replaces the template. Writing the same parent another
// way (ID, slug or model) doesn't.
func TestAccComponentTemplates_parentChange(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		attrs          string
		extra          string // further resources; %s is the parent assignment
		deviceTypeOnly bool
	}{
		"console_port_template":        {},
		"console_server_port_template": {},
		"power_port_template":          {},
		"power_outlet_template":        {},
		"interface_template":           {attrs: `type = "1000base-t"`},
		"rear_port_template":           {attrs: `type = "8p8c"`},
		"front_port_template": {
			attrs: "type = \"8p8c\"\n  rear_port = netbox_rear_port_template.rear.id",
			extra: `
resource "netbox_rear_port_template" "rear" {
  name = "rear0"
  type = "8p8c"
  %s
}
`,
		},
		"module_bay_template":     {},
		"device_bay_template":     {deviceTypeOnly: true},
		"inventory_item_template": {deviceTypeOnly: true},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			prefix := testutil.RandomName("tf-test-tplparent")
			address := "netbox_" + name + ".test"

			cleanup := testutil.NewCleanupResource(t)
			cleanup.RegisterManufacturerCleanup(prefix)
			for _, suffix := range []string{"a", "b", "c"} {
				cleanup.RegisterDeviceTypeCleanup(prefix + "-" + suffix)
			}

			config := func(parent string, withC bool) string {
				extra := tc.extra
				if extra != "" {
					extra = fmt.Sprintf(extra, parent)
				}
				return testAccTemplateParentsConfig(prefix, withC) + extra + fmt.Sprintf(`
resource "netbox_%s" "test" {
  name = "component0"
  %s
  %s
}
`, name, parent, tc.attrs)
			}
			step := func(parent string, withC bool, action plancheck.ResourceActionType) resource.TestStep {
				return resource.TestStep{
					Config: config(parent, withC),
					ConfigPlanChecks: resource.ConfigPlanChecks{
						PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, action)},
					},
				}
			}

			steps := []resource.TestStep{
				step(`device_type = netbox_device_type.a.id`, false, plancheck.ResourceActionCreate),
				// The same device type, spelled differently.
				step(`device_type = netbox_device_type.a.slug`, false, plancheck.ResourceActionUpdate),
				step(`device_type = netbox_device_type.a.model`, false, plancheck.ResourceActionUpdate),
				step(`device_type = netbox_device_type.a.id`, false, plancheck.ResourceActionUpdate),
				// Another device type.
				step(`device_type = netbox_device_type.b.id`, false, plancheck.ResourceActionReplace),
				// One created in the same apply, whose slug is known but not in NetBox yet.
				step(`device_type = netbox_device_type.c[0].slug`, true, plancheck.ResourceActionReplace),
			}
			if !tc.deviceTypeOnly {
				steps = append(steps,
					step(`module_type = netbox_module_type.a.id`, true, plancheck.ResourceActionReplace),
					step(`module_type = netbox_module_type.a.model`, true, plancheck.ResourceActionUpdate),
					step(`module_type = netbox_module_type.b.id`, true, plancheck.ResourceActionReplace),
					step(`device_type = netbox_device_type.a.id`, true, plancheck.ResourceActionReplace),
				)
			}

			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { testutil.TestAccPreCheck(t) },
				ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
				Steps:                    steps,
			})
		})
	}
}

func testAccTemplateParentsConfig(prefix string, withC bool) string {
	count := 0
	if withC {
		count = 1
	}
	return fmt.Sprintf(`
resource "netbox_manufacturer" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_device_type" "a" {
  manufacturer   = netbox_manufacturer.test.id
  model          = "%[1]s Model A"
  slug           = "%[1]s-a"
  subdevice_role = "parent"
}

resource "netbox_device_type" "b" {
  manufacturer   = netbox_manufacturer.test.id
  model          = "%[1]s Model B"
  slug           = "%[1]s-b"
  subdevice_role = "parent"
}

resource "netbox_device_type" "c" {
  count          = %[2]d
  manufacturer   = netbox_manufacturer.test.id
  model          = "%[1]s Model C"
  slug           = "%[1]s-c"
  subdevice_role = "parent"
}

resource "netbox_module_type" "a" {
  manufacturer = netbox_manufacturer.test.id
  model        = "%[1]s Module A"
}

resource "netbox_module_type" "b" {
  manufacturer = netbox_manufacturer.test.id
  model        = "%[1]s Module B"
}
`, prefix, count)
}
