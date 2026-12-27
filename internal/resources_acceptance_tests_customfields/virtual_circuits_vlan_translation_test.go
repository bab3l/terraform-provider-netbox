//go:build customfields
// +build customfields

package resources_acceptance_tests_customfields

import (
	"fmt"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// Custom fields in the configuration are managed; others are preserved in NetBox
// and stay out of the state. The data source shows all of them.
func TestAccVirtualCircuitAndVLANTranslationResources_CustomFields(t *testing.T) {
	for resourceType, tc := range map[string]struct {
		objectType, base, attributes string
		since                        int // Minor release of NetBox 4.
	}{
		"netbox_virtual_circuit_type":        {"circuits.virtualcircuittype", "", "name = %[1]q\n  slug = %[1]q", 2},
		"netbox_virtual_circuit":             {"circuits.virtualcircuit", customFieldsCircuitBase, "cid = %[1]q\n  provider_network = netbox_provider_network.base.id\n  type = netbox_virtual_circuit_type.base.id", 2},
		"netbox_virtual_circuit_termination": {"circuits.virtualcircuittermination", customFieldsCircuitBase + customFieldsTerminationBase, "virtual_circuit = netbox_virtual_circuit.base.id\n  interface = netbox_interface.base.id", 2},
		// The API has custom fields of these since NetBox 4.7.1
		// (netbox-community/netbox#23125).
		"netbox_vlan_translation_policy": {"ipam.vlantranslationpolicy", "", "name = %[1]q", 7},
		"netbox_vlan_translation_rule":   {"ipam.vlantranslationrule", "resource \"netbox_vlan_translation_policy\" \"base\" {\n  name = %[1]q\n}\n", "policy = netbox_vlan_translation_policy.base.id\n  local_vid = 1\n  remote_vid = 2", 7},
	} {
		t.Run(resourceType, func(t *testing.T) {
			testutil.TestAccPreCheck(t)
			if !testutil.NetBoxAtLeast(t, 4, tc.since) {
				t.Skipf("NetBox has no custom fields for %s before 4.%d", resourceType, tc.since)
			}
			name := testutil.RandomSlug("tf-test-vcvt-cf")
			cfEnv, cfOwner := testutil.RandomCustomFieldName("tf_env"), testutil.RandomCustomFieldName("tf_owner")
			cleanup := testutil.NewCleanupResource(t)
			cleanup.RegisterCustomFieldCleanup(cfEnv)
			cleanup.RegisterCustomFieldCleanup(cfOwner)
			cleanup.RegisterSiteCleanup(name)
			cleanup.RegisterManufacturerCleanup(name)
			cleanup.RegisterDeviceTypeCleanup(name)
			cleanup.RegisterDeviceRoleCleanup(name)
			cleanup.RegisterDeviceCleanup(name)
			cleanup.RegisterVLANTranslationPolicyCleanup(name)
			cleanup.RegisterVirtualCircuitCleanup(name, name)

			address, dataSource := resourceType+".test", "data."+resourceType+".test"
			field := func(resourceName, value string) string {
				return fmt.Sprintf("{ name = netbox_custom_field.%s.name, type = \"text\", value = %q },", resourceName, value)
			}
			config := func(description, customFields string) string {
				if customFields != "" {
					customFields = "custom_fields = [" + customFields + "]"
				}
				return fmt.Sprintf(`
resource "netbox_custom_field" "env" {
  name         = %[2]q
  type         = "text"
  object_types = [%[4]q]
}

resource "netbox_custom_field" "owner" {
  name         = %[3]q
  type         = "text"
  object_types = [%[4]q]
}
`+tc.base+`
resource "%[5]s" "test" {
  `+tc.attributes+`
  description = %[6]q
  %[7]s

  depends_on = [netbox_custom_field.env, netbox_custom_field.owner]
}

data "%[5]s" "test" {
  id         = %[5]s.test.id
  depends_on = [%[5]s.test]
}
`, name, cfEnv, cfOwner, tc.objectType, resourceType, description, customFields)
			}
			both := config("both", field("env", "prod")+field("owner", "team-a"))

			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
				CheckDestroy:             testutil.CheckVirtualCircuitsAndVLANTranslationDestroy,
				Steps: []resource.TestStep{
					{
						Config: both,
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(address, "custom_fields.#", "2"),
							testutil.CheckCustomFieldValue(address, cfEnv, "text", "prod"),
							testutil.CheckCustomFieldValue(address, cfOwner, "text", "team-a"),
							testutil.CheckCustomFieldValue(dataSource, cfEnv, "text", "prod"),
						),
					},
					{
						ResourceName:    address,
						ImportState:     true,
						ImportStateKind: resource.ImportBlockWithResourceIdentity,
					},
					{
						Config: config("one", field("env", "staging")),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(address, "custom_fields.#", "1"),
							testutil.CheckCustomFieldValue(address, cfEnv, "text", "staging"),
							testutil.CheckCustomFieldValue(dataSource, cfOwner, "text", "team-a"),
						),
					},
					{
						Config: config("none", ""),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(address, "custom_fields.#", "0"),
							testutil.CheckCustomFieldValue(dataSource, cfEnv, "text", "staging"),
							testutil.CheckCustomFieldValue(dataSource, cfOwner, "text", "team-a"),
						),
					},
				},
			})
		})
	}
}

const customFieldsCircuitBase = `
resource "netbox_provider" "base" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_provider_network" "base" {
  circuit_provider = netbox_provider.base.id
  name             = %[1]q
}

resource "netbox_virtual_circuit_type" "base" {
  name = %[1]q
  slug = %[1]q
}
`

const customFieldsTerminationBase = `
resource "netbox_virtual_circuit" "base" {
  cid              = %[1]q
  provider_network = netbox_provider_network.base.id
  type             = netbox_virtual_circuit_type.base.id
}

resource "netbox_site" "base" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_manufacturer" "base" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_device_type" "base" {
  manufacturer = netbox_manufacturer.base.id
  model        = %[1]q
  slug         = %[1]q
}

resource "netbox_device_role" "base" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_device" "base" {
  name        = %[1]q
  device_type = netbox_device_type.base.id
  role        = netbox_device_role.base.id
  site        = netbox_site.base.id
}

resource "netbox_interface" "base" {
  device = netbox_device.base.id
  name   = "virtual"
  type   = "virtual"
}
`
