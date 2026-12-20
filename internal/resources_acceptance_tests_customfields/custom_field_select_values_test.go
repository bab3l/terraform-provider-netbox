//go:build customfields
// +build customfields

package resources_acceptance_tests_customfields

import (
	"fmt"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// Select and multiselect custom fields take their values from a choice set.
// These tests set, change and re-plan such values on a tenant, so a change in
// how NetBox returns them shows up as a failure or a perpetual diff. (NetBox
// 4.7, for example, returns select values as {value, label} objects.)

func TestAccCustomFieldSelectValue_tenant(t *testing.T) {
	// NOTE: t.Parallel() intentionally omitted - this test creates/deletes global custom fields.
	choiceSet := testutil.RandomName("tf-test-cs-select")
	cfName := testutil.RandomCustomFieldName("cf_select")
	tenantName := testutil.RandomName("tf-test-tenant-cf-select")
	tenantSlug := testutil.RandomSlug("tf-test-tenant-cf-select")

	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterTenantCleanup(tenantSlug)

	config := func(value string) string {
		return testAccCustomFieldSelectValueConfig(choiceSet, cfName, "select", tenantName, tenantSlug, value)
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config("alpha"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("netbox_custom_field.test", "choice_set", choiceSet),
					resource.TestCheckResourceAttr("netbox_tenant.test", "custom_fields.#", "1"),
					resource.TestCheckResourceAttr("netbox_tenant.test", "custom_fields.0.type", "select"),
					resource.TestCheckResourceAttr("netbox_tenant.test", "custom_fields.0.value", "alpha"),
				),
			},
			{
				Config:   config("alpha"),
				PlanOnly: true,
			},
			{
				Config: config("bravo"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("netbox_tenant.test", "custom_fields.0.value", "bravo"),
				),
			},
			{
				Config:   config("bravo"),
				PlanOnly: true,
			},
		},
	})
}

func TestAccCustomFieldMultiselectValue_tenant(t *testing.T) {
	// NOTE: t.Parallel() intentionally omitted - this test creates/deletes global custom fields.
	choiceSet := testutil.RandomName("tf-test-cs-multi")
	cfName := testutil.RandomCustomFieldName("cf_multiselect")
	tenantName := testutil.RandomName("tf-test-tenant-cf-multi")
	tenantSlug := testutil.RandomSlug("tf-test-tenant-cf-multi")

	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterTenantCleanup(tenantSlug)

	config := func(value string) string {
		return testAccCustomFieldSelectValueConfig(choiceSet, cfName, "multiselect", tenantName, tenantSlug, value)
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				// Multiselect values are written as a comma-separated list.
				Config: config("alpha,bravo"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("netbox_custom_field.test", "type", "multiselect"),
					resource.TestCheckResourceAttr("netbox_tenant.test", "custom_fields.0.type", "multiselect"),
					resource.TestCheckResourceAttr("netbox_tenant.test", "custom_fields.0.value", "alpha,bravo"),
				),
			},
			{
				Config:   config("alpha,bravo"),
				PlanOnly: true,
			},
			{
				Config: config("charlie"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("netbox_tenant.test", "custom_fields.0.value", "charlie"),
				),
			},
			{
				Config:   config("charlie"),
				PlanOnly: true,
			},
		},
	})
}

func testAccCustomFieldSelectValueConfig(choiceSet, cfName, cfType, tenantName, tenantSlug, value string) string {
	return fmt.Sprintf(`
resource "netbox_custom_field_choice_set" "test" {
  name = %[1]q
  extra_choices = [
    { value = "alpha", label = "Alpha" },
    { value = "bravo", label = "Bravo" },
    { value = "charlie", label = "Charlie" },
  ]
}

resource "netbox_custom_field" "test" {
  name         = %[2]q
  type         = %[3]q
  object_types = ["tenancy.tenant"]
  choice_set   = netbox_custom_field_choice_set.test.name
}

resource "netbox_tenant" "test" {
  name = %[4]q
  slug = %[5]q

  custom_fields = [
    {
      name  = netbox_custom_field.test.name
      type  = %[3]q
      value = %[6]q
    }
  ]
}
`, choiceSet, cfName, cfType, tenantName, tenantSlug, value)
}
