//go:build customfields
// +build customfields

package resources_acceptance_tests_customfields

import (
	"context"
	"fmt"
	"strconv"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// TestAccCircuitGroupResource_CustomFieldsPreservation verifies that custom fields set outside
// of Terraform config are preserved in NetBox when the resource is updated without
// the custom_fields attribute in the configuration.
func TestAccCircuitGroupResource_CustomFieldsPreservation(t *testing.T) {
	// NOTE: t.Parallel() intentionally omitted - this test creates/deletes global custom fields

	groupName := testutil.RandomName("tf-test-group-pres")
	cfName := testutil.RandomCustomFieldName("tf_group_pres")

	_ = testutil.NewCleanupResource(t)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccCircuitGroupResourcePreservationConfig_step1(groupName, cfName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("netbox_circuit_group.test", "id"),
					resource.TestCheckResourceAttr("netbox_circuit_group.test", "custom_fields.#", "1"),
				),
			},
			{
				// Update without custom_fields in config - should be preserved in NetBox
				Config: testAccCircuitGroupResourcePreservationConfig_step2(groupName, cfName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("netbox_circuit_group.test", "name", groupName+"_updated"),
					// Custom fields are not in the config, so they won't appear in state,
					// but the value must still be set in NetBox.
					testAccCheckCircuitGroupCustomFieldInNetBox("netbox_circuit_group.test", cfName, "preserved_value"),
				),
			},
		},
	})
}

// Helper functions for circuit group resource tests

func testAccCircuitGroupResourcePreservationConfig_step1(groupName, cfName string) string {
	return fmt.Sprintf(`
resource "netbox_custom_field" "circuit_group_pres" {
  name         = %[2]q
  type         = "text"
  object_types = ["circuits.circuitgroup"]
  required     = false
}

resource "netbox_circuit_group" "test" {
  name = %[1]q
  slug = %[1]q

  custom_fields = [
    {
      name  = netbox_custom_field.circuit_group_pres.name
      type  = "text"
      value = "preserved_value"
    }
  ]

  depends_on = [netbox_custom_field.circuit_group_pres]
}
`, groupName, cfName)
}

// The custom field keeps its name: renaming it here would race the group
// update, which re-sends the preserved value under the old field name.
func testAccCircuitGroupResourcePreservationConfig_step2(groupName, cfName string) string {
	return fmt.Sprintf(`
resource "netbox_custom_field" "circuit_group_pres" {
  name         = %[2]q
  type         = "text"
  object_types = ["circuits.circuitgroup"]
  required     = false
}

resource "netbox_circuit_group" "test" {
  name = %[1]q
  slug = %[1]q
  # custom_fields intentionally omitted
}
`, groupName+"_updated", cfName)
}

func testAccCheckCircuitGroupCustomFieldInNetBox(resourceName, cfName, want string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return fmt.Errorf("resource %s not found in state", resourceName)
		}
		id, err := strconv.ParseInt(rs.Primary.ID, 10, 32)
		if err != nil {
			return fmt.Errorf("invalid ID %q: %w", rs.Primary.ID, err)
		}
		client, err := testutil.GetSharedClient()
		if err != nil {
			return err
		}
		group, _, err := client.CircuitsAPI.CircuitsCircuitGroupsRetrieve(context.Background(), int32(id)).Execute()
		if err != nil {
			return fmt.Errorf("reading circuit group %d: %w", id, err)
		}
		if got := group.GetCustomFields()[cfName]; got != want {
			return fmt.Errorf("custom field %s in NetBox = %v, want %q", cfName, got, want)
		}
		return nil
	}
}
