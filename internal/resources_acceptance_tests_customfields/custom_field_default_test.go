//go:build customfields
// +build customfields

package resources_acceptance_tests_customfields

import (
	"context"
	"fmt"
	"testing"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// A default is a string attribute, but NetBox wants a value of the field's type.
func TestAccCustomFieldResource_default(t *testing.T) {
	// NOTE: t.Parallel() intentionally omitted - this test creates/deletes global custom fields.
	for _, tc := range []struct {
		cfType    string
		value     string // HCL
		respelled string // HCL that means the same
		drift     any    // set through the API
	}{
		{"text", `"42"`, `"42"`, "43"},
		{"text", `"\"quoted\""`, `"\"quoted\""`, "quoted"},
		{"longtext", `jsonencode({ a = 1 })`, `jsonencode({ a = 1 })`, "{}"},
		{"integer", `"42"`, `42`, 43},
		{"integer", `"1000000"`, `1000000`, 1000001},
		{"decimal", `"1.5"`, `"1.50"`, 1.6},
		{"boolean", `"true"`, `true`, false},
		{"date", `"2026-01-02"`, `"2026-01-02"`, "2026-01-03"},
		{"json", `jsonencode({ a = 1, b = ["x"] })`, `"{ \"b\": [\"x\"], \"a\": 1 }"`, map[string]any{"a": 2}},
		{"select", `"alpha"`, `"alpha"`, "bravo"},
		{"multiselect", `jsonencode(["alpha", "bravo"])`, `"alpha,bravo"`, []string{"bravo"}},
		{"object", `netbox_manufacturer.test.id`, `netbox_manufacturer.test.id`, nil},
		{"multiobject", `"[${netbox_manufacturer.test.id}]"`, `jsonencode([netbox_manufacturer.test.id])`, nil},
	} {
		t.Run(tc.cfType, func(t *testing.T) {
			name := testutil.RandomCustomFieldName("cf_default")
			cleanup := testutil.NewCleanupResource(t)
			cleanup.RegisterCustomFieldCleanup(name)
			cleanup.RegisterManufacturerCleanup(name)

			extra := ""
			switch tc.cfType {
			case "select", "multiselect":
				extra = "choice_set = netbox_custom_field_choice_set.test.name"
			case "object", "multiobject":
				extra = `related_object_type = "dcim.manufacturer"`
			}
			config := func(value string) string {
				return fmt.Sprintf(`
resource "netbox_custom_field_choice_set" "test" {
  name = %[1]q
  extra_choices = [
    { value = "alpha", label = "Alpha" },
    { value = "bravo", label = "Bravo" },
  ]
}

resource "netbox_manufacturer" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_custom_field" "test" {
  name         = %[1]q
  type         = %[2]q
  object_types = ["tenancy.contactgroup"]
  default      = %[3]s
  %[4]s
}
`, name, tc.cfType, value, extra)
			}

			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { testutil.TestAccPreCheck(t) },
				ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{
					{Config: config(tc.value)},
					{Config: config(tc.value), PlanOnly: true},
					{Config: config(tc.respelled), PlanOnly: true},
					{Config: config(tc.value), ResourceName: "netbox_custom_field.test", ImportState: true, ImportStateVerify: true},
					{
						PreConfig:          func() { setCustomFieldDefault(t, name, tc.drift) },
						Config:             config(tc.value),
						PlanOnly:           true,
						ExpectNonEmptyPlan: true,
					},
					{Config: config(tc.value)},
					{Config: config("null"), Check: resource.TestCheckNoResourceAttr("netbox_custom_field.test", "default")},
					{Config: config("null"), PlanOnly: true},
				},
			})
		})
	}
}

func setCustomFieldDefault(t *testing.T, name string, value any) {
	t.Helper()
	client, err := testutil.GetSharedClient()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	fields, resp, err := client.ExtrasAPI.ExtrasCustomFieldsList(ctx).Name([]string{name}).Execute()
	if err != nil || len(fields.GetResults()) != 1 {
		t.Fatalf("custom field %s: %v", name, err)
	}
	_ = resp.Body.Close()
	patch := netbox.PatchedWritableCustomFieldRequest{Default: value}
	_, resp, err = client.ExtrasAPI.ExtrasCustomFieldsPartialUpdate(ctx, fields.GetResults()[0].GetId()).PatchedWritableCustomFieldRequest(patch).Execute()
	if err != nil {
		t.Fatalf("setting the default: %v", err)
	}
	_ = resp.Body.Close()
}
