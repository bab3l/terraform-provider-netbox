//go:build customfields
// +build customfields

package resources_acceptance_tests_customfields

import (
	"fmt"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// Values from a million on used to be read back as 1e+06.
func TestAccCustomFieldIntegerValue_large(t *testing.T) {
	// NOTE: t.Parallel() intentionally omitted - this test creates/deletes global custom fields.
	cfName := testutil.RandomCustomFieldName("cf_integer")
	tenantName := testutil.RandomName("tf-test-tenant-cf-int")
	tenantSlug := testutil.RandomSlug("tf-test-tenant-cf-int")

	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterTenantCleanup(tenantSlug)

	config := func(value string) string {
		return fmt.Sprintf(`
resource "netbox_custom_field" "test" {
  name         = %[1]q
  type         = "integer"
  object_types = ["tenancy.tenant"]
}

resource "netbox_tenant" "test" {
  name = %[2]q
  slug = %[3]q

  custom_fields = [{
    name  = netbox_custom_field.test.name
    type  = "integer"
    value = %[4]q
  }]
}
`, cfName, tenantName, tenantSlug, value)
	}

	var steps []resource.TestStep
	for _, value := range []string{"1000000", "4294967295"} {
		steps = append(steps,
			resource.TestStep{
				Config: config(value),
				Check:  resource.TestCheckResourceAttr("netbox_tenant.test", "custom_fields.0.value", value),
			},
			resource.TestStep{Config: config(value), PlanOnly: true},
		)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps:                    steps,
	})
}
