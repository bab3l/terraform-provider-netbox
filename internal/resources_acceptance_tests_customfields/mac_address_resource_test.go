//go:build customfields
// +build customfields

package resources_acceptance_tests_customfields

import (
	"fmt"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// Custom fields in the configuration are managed; others are preserved in
// NetBox and stay out of the state.
func TestAccMACAddressResource_CustomFields(t *testing.T) {
	mac := testutil.RandomMACAddress()
	cfEnv := testutil.RandomCustomFieldName("tf_env")
	cfOwner := testutil.RandomCustomFieldName("tf_owner")

	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterMACAddressCleanup(mac)
	cleanup.RegisterCustomFieldCleanup(cfEnv)
	cleanup.RegisterCustomFieldCleanup(cfOwner)

	const address = "netbox_mac_address.test"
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
  object_types = ["dcim.macaddress"]
}

resource "netbox_custom_field" "owner" {
  name         = %[2]q
  type         = "text"
  object_types = ["dcim.macaddress"]
}

resource "netbox_mac_address" "test" {
  mac_address = %[3]q
  description = %[4]q
  %[5]s

  depends_on = [netbox_custom_field.env, netbox_custom_field.owner]
}
`, cfEnv, cfOwner, mac, description, customFields)
	}
	both := config("both", field("env", "prod")+field("owner", "team-a"))

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		CheckDestroy:             testutil.CheckMACAddressDestroy,
		Steps: []resource.TestStep{
			{
				Config: both,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(address, "custom_fields.#", "2"),
					testutil.CheckCustomFieldValue(address, cfEnv, "text", "prod"),
					testutil.CheckCustomFieldValue(address, cfOwner, "text", "team-a"),
				),
			},
			{
				ResourceName:      address,
				ImportState:       true,
				ImportStateKind:   resource.ImportBlockWithResourceIdentity,
				ImportStateVerify: false,
			},
			{
				Config:   both,
				PlanOnly: true,
			},
			{
				Config: config("one", field("env", "staging")),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(address, "custom_fields.#", "1"),
					testutil.CheckCustomFieldValue(address, cfEnv, "text", "staging"),
				),
			},
			{
				Config: config("none", ""),
				Check:  resource.TestCheckResourceAttr(address, "custom_fields.#", "0"),
			},
			{
				// The unmanaged values are still there: configuring them changes nothing.
				Config: config("none", field("env", "staging")+field("owner", "team-a")),
				Check: resource.ComposeTestCheckFunc(
					testutil.CheckCustomFieldValue(address, cfEnv, "text", "staging"),
					testutil.CheckCustomFieldValue(address, cfOwner, "text", "team-a"),
				),
			},
		},
	})
}
