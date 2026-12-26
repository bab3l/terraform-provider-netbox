//go:build customfields
// +build customfields

package datasources_acceptance_tests_customfields

import (
	"fmt"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccMACAddressDataSource_customFields(t *testing.T) {
	mac := testutil.RandomMACAddress()
	customFieldName := testutil.RandomCustomFieldName("tf_test_mac_ds_cf")

	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterMACAddressCleanup(mac)
	cleanup.RegisterCustomFieldCleanup(customFieldName)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: fmt.Sprintf(`
resource "netbox_custom_field" "test" {
  name         = %[2]q
  object_types = ["dcim.macaddress"]
  type         = "text"
}

resource "netbox_mac_address" "test" {
  mac_address = %[1]q
  custom_fields = [
    {
      name  = netbox_custom_field.test.name
      type  = "text"
      value = "datasource-test-value"
    }
  ]
}

data "netbox_mac_address" "test" {
  id = netbox_mac_address.test.id
}
`, mac, customFieldName),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("data.netbox_mac_address.test", "custom_fields.#", "1"),
				testutil.CheckCustomFieldValue("data.netbox_mac_address.test", customFieldName, "text", "datasource-test-value"),
			),
		}},
	})
}
