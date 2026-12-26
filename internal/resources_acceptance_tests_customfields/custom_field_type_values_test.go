//go:build customfields
// +build customfields

package resources_acceptance_tests_customfields

import (
	"fmt"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// These tests write custom field values that NetBox returns in another form
// than they are written, and check that Terraform sees no difference: each
// configuration is applied, planned again, and imported with a type hint.

func testAccCustomFieldValueSteps(suffix, cfType string, values ...string) []resource.TestStep {
	related := ""
	if cfType == "object" || cfType == "multiobject" {
		related = `related_object_type = "dcim.manufacturer"`
	}
	config := func(value string) string {
		return fmt.Sprintf(`
resource "netbox_manufacturer" "z" {
  name = "z-%[1]s"
  slug = "z-%[1]s"
}

resource "netbox_manufacturer" "a" {
  name       = "a-%[1]s"
  slug       = "a-%[1]s"
  depends_on = [netbox_manufacturer.z]
}

resource "netbox_custom_field" "test" {
  name         = "cf_%[1]s"
  type         = %[2]q
  object_types = ["tenancy.tenant"]
  %[3]s
}

resource "netbox_tenant" "test" {
  name = "tenant-%[1]s"
  slug = "tenant-%[1]s"

  custom_fields = [
    { name = netbox_custom_field.test.name, type = %[2]q, value = %[4]s },
  ]
}
`, suffix, cfType, related, value)
	}
	var steps []resource.TestStep
	for _, value := range values {
		steps = append(steps,
			resource.TestStep{Config: config(value)},
			resource.TestStep{Config: config(value), PlanOnly: true},
		)
	}
	// The type hint makes the import seed the custom field. It has no configured
	// spelling to keep, so the last value must be written as the provider reads it.
	return append(steps, resource.TestStep{
		Config:          config(values[len(values)-1]),
		ResourceName:    "netbox_tenant.test",
		ImportState:     true,
		ImportStateKind: resource.ImportBlockWithResourceIdentity,
	})
}

func testAccCustomFieldValues(t *testing.T, cfType string, values ...string) {
	t.Helper()
	// NOTE: t.Parallel() intentionally omitted - these tests create/delete global custom fields.
	suffix := testutil.RandomCustomFieldName("v")
	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterCustomFieldCleanup("cf_" + suffix)
	cleanup.RegisterTenantCleanup("tenant-" + suffix)
	cleanup.RegisterManufacturerCleanup("a-" + suffix)
	cleanup.RegisterManufacturerCleanup("z-" + suffix)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps:                    testAccCustomFieldValueSteps(suffix, cfType, values...),
	})
}

func TestAccCustomFieldObjectValue(t *testing.T) {
	testAccCustomFieldValues(t, "object",
		`netbox_manufacturer.z.id`,
		`netbox_manufacturer.a.id`,
	)
}

// NetBox returns the objects in its own order (here by name, so a before z).
func TestAccCustomFieldMultiobjectValue(t *testing.T) {
	testAccCustomFieldValues(t, "multiobject",
		`jsonencode([netbox_manufacturer.z.id, netbox_manufacturer.a.id])`,
		`jsonencode([netbox_manufacturer.a.id])`,
		`jsonencode([])`,
		`jsonencode([tonumber(netbox_manufacturer.z.id), tonumber(netbox_manufacturer.a.id)])`,
	)
}

func TestAccCustomFieldDecimalValue(t *testing.T) {
	testAccCustomFieldValues(t, "decimal", `"1.50"`, `2.0`, `"2.0"`, `"-0.3500"`, `0.1`)
}

func TestAccCustomFieldDatetimeValue(t *testing.T) {
	testAccCustomFieldValues(t, "datetime",
		`"2026-01-02 03:04:05"`, `"2026-01-02T03:04:05+00:00"`, `"2026-01-02T03:04:05.5"`, `"2026-01-02T03:04"`, `"2026-01-02T03:04:05"`,
	)
}

// An integer above 999999 must not be read back as 1e+06.
func TestAccCustomFieldIntegerValue(t *testing.T) {
	testAccCustomFieldValues(t, "integer", `"999999"`, `"1000000"`, `4200000001`)
}
