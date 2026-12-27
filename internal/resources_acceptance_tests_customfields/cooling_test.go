//go:build customfields
// +build customfields

package resources_acceptance_tests_customfields

import (
	"fmt"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

// Custom fields in the configuration are managed; others are preserved in
// NetBox and stay out of the state.
func TestAccCooling_CustomFields(t *testing.T) {
	testutil.TestAccPreCheck(t)
	testutil.SkipWithout(t, netboxversion.Cooling)

	for name, tt := range map[string]struct{ path, attributes string }{
		"cooling_source":  {"dcim/cooling-sources/", "site = netbox_site.test.id\n  type = \"chiller\""},
		"cooling_feed":    {"dcim/cooling-feeds/", "cooling_source = netbox_cooling_source.support.id"},
		"cooling_intake":  {"dcim/cooling-intakes/", "device = netbox_device.test.id"},
		"cooling_outflow": {"dcim/cooling-outflows/", "device = netbox_device.test.id"},
	} {
		t.Run(name, func(t *testing.T) {
			address := "netbox_" + name + ".test"
			prefix := testutil.RandomSlug("tf-test-cooling-cf")
			cfEnv := testutil.RandomCustomFieldName("tf_env")
			cfOwner := testutil.RandomCustomFieldName("tf_owner")

			cleanup := testutil.NewCleanupResource(t)
			cleanup.RegisterCustomFieldCleanup(cfEnv)
			cleanup.RegisterCustomFieldCleanup(cfOwner)
			for _, object := range []struct{ path, field string }{
				// In reverse: what others refer to comes first.
				{"dcim/manufacturers/", "name"}, {"dcim/device-roles/", "name"}, {"dcim/sites/", "name"},
				{"dcim/device-types/", "model"}, {"dcim/devices/", "name"}, {"dcim/cooling-sources/", "name"}, {"dcim/cooling-feeds/", "name"},
			} {
				cleanup.RegisterObjectCleanup(object.path, object.field, prefix)
			}
			cleanup.RegisterObjectCleanup("dcim/cooling-sources/", "name", prefix+"-support")

			field := func(resourceName, value string) string {
				return fmt.Sprintf("{ name = netbox_custom_field.%s.name, type = \"text\", value = %q },", resourceName, value)
			}
			config := func(description, customFields string) string {
				if customFields != "" {
					customFields = "custom_fields = [" + customFields + "]"
				}
				return fmt.Sprintf(`
resource "netbox_custom_field" "env" {
  name         = %[1]q
  type         = "text"
  object_types = [%[3]q]
}

resource "netbox_custom_field" "owner" {
  name         = %[2]q
  type         = "text"
  object_types = [%[3]q]
}

resource "netbox_site" "test" {
  name = %[4]q
  slug = %[4]q
}

resource "netbox_manufacturer" "test" {
  name = %[4]q
  slug = %[4]q
}

resource "netbox_device_role" "test" {
  name = %[4]q
  slug = %[4]q
}

resource "netbox_device_type" "test" {
  model        = %[4]q
  slug         = %[4]q
  manufacturer = netbox_manufacturer.test.id
}

resource "netbox_device" "test" {
  name        = %[4]q
  site        = netbox_site.test.id
  role        = netbox_device_role.test.id
  device_type = netbox_device_type.test.id
}

resource "netbox_cooling_source" "support" {
  name = "%[4]s-support"
  site = netbox_site.test.id
  type = "chiller"
}

resource "netbox_%[5]s" "test" {
  name        = %[4]q
  description = %[7]q
  %[6]s
  %[8]s

  depends_on = [netbox_custom_field.env, netbox_custom_field.owner]
}

data "netbox_%[5]s" "test" {
  id = netbox_%[5]s.test.id
}
`, cfEnv, cfOwner, "dcim."+map[string]string{
					"cooling_source": "coolingsource", "cooling_feed": "coolingfeed",
					"cooling_intake": "coolingintake", "cooling_outflow": "coolingoutflow",
				}[name], prefix, name, tt.attributes, description, customFields)
			}
			both := config("both", field("env", "prod")+field("owner", "team-a"))

			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
				CheckDestroy:             testutil.CheckObjectsDestroyed("netbox_"+name, tt.path),
				Steps: []resource.TestStep{
					{
						Config: both,
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(address, "custom_fields.#", "2"),
							testutil.CheckCustomFieldValue(address, cfEnv, "text", "prod"),
							testutil.CheckCustomFieldValue(address, cfOwner, "text", "team-a"),
							testutil.CheckCustomFieldValue("data."+address, cfOwner, "text", "team-a"),
						),
					},
					{ResourceName: address, ImportState: true, ImportStateKind: resource.ImportBlockWithResourceIdentity},
					{
						Config: config("one", field("env", "staging")),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(address, "custom_fields.#", "1"),
							testutil.CheckCustomFieldValue(address, cfEnv, "text", "staging"),
							testutil.CheckCustomFieldValue("data."+address, cfOwner, "text", "team-a"),
						),
					},
					{
						// NetBox keeps both.
						Config: config("none", ""),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(address, "custom_fields.#", "0"),
							testutil.CheckCustomFieldValue("data."+address, cfEnv, "text", "staging"),
							testutil.CheckCustomFieldValue("data."+address, cfOwner, "text", "team-a"),
						),
					},
					{
						Config:           both,
						ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate)}},
						Check:            testutil.CheckCustomFieldValue("data."+address, cfOwner, "text", "team-a"),
					},
				},
			})
		})
	}
}
