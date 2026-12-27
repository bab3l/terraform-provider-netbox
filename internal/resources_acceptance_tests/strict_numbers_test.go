package resources_acceptance_tests

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

// numericStringResource is a resource whose quantities are strings.
type numericStringResource struct {
	name   string
	parent string            // configuration the resource depends on
	attrs  map[string]string // all attributes with valid values
	other  map[string]string // the quantities in a spelling that NetBox doesn't return
	valid  map[string]string // the quantities, as HCL expressions, and the value in state
	bad    map[string]string // attribute to a value that is not a valid quantity
}

func numericStringResources(prefix string) []numericStringResource {
	return []numericStringResource{
		{
			name: "virtual_disk",
			parent: fmt.Sprintf(`
resource "netbox_cluster_type" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_cluster" "test" {
  name = %[1]q
  type = netbox_cluster_type.test.id
}

resource "netbox_virtual_machine" "test" {
  name    = %[1]q
  cluster = netbox_cluster.test.id
}
`, prefix),
			attrs: map[string]string{"name": `"disk"`, "virtual_machine": "netbox_virtual_machine.test.id", "size": `"100"`},
			other: map[string]string{"size": "0100"},
			valid: map[string]string{"size": "100"},
			bad:   map[string]string{"size": "100GB"},
		},
		{
			name: "asn_range",
			parent: fmt.Sprintf(`
resource "netbox_rir" "test" {
  name = %[1]q
  slug = %[1]q
}
`, prefix),
			attrs: map[string]string{"name": fmt.Sprintf("%q", prefix), "slug": fmt.Sprintf("%q", prefix), "rir": "netbox_rir.test.id", "start": `"4200000000"`, "end": `"4294967295"`},
			other: map[string]string{"start": "04200000000", "end": "04294967295"},
			valid: map[string]string{"start": "4200000000", "end": "4294967295"},
			bad:   map[string]string{"start": "4200000000x", "end": "4294967296"},
		},
		{
			name: "rack",
			parent: fmt.Sprintf(`
resource "netbox_site" "test" {
  name = %[1]q
  slug = %[1]q
}
`, prefix),
			attrs: map[string]string{
				"name": fmt.Sprintf("%q", prefix), "site": "netbox_site.test.id", "outer_unit": `"mm"`, "weight_unit": `"kg"`,
				"width": `"19"`, "u_height": `"42"`, "starting_unit": `"1"`, "weight": `"12.5"`, "max_weight": `"1000"`,
				"outer_width": `"600"`, "outer_depth": `"1000"`, "mounting_depth": `"900"`,
			},
			other: map[string]string{
				"u_height": "042", "starting_unit": "01", "weight": "12.50", "max_weight": "01000",
				"outer_width": "0600", "outer_depth": "01000", "mounting_depth": "0900",
			},
			valid: map[string]string{
				"width": "19", "u_height": "42", "starting_unit": "1", "weight": "12.5", "max_weight": "1000",
				"outer_width": "600", "outer_depth": "1000", "mounting_depth": "900",
			},
			bad: map[string]string{
				"width": "19in", "u_height": "42U", "starting_unit": "one", "weight": "12.5kg", "max_weight": "3000000000",
				"outer_width": "60.5", "outer_depth": "", "mounting_depth": "900 mm",
			},
		},
	}
}

func (n numericStringResource) address() string { return "netbox_" + n.name + ".test" }

// config returns the configuration with some of the attributes replaced by
// other HCL expressions.
func (n numericStringResource) config(replace map[string]string) string {
	var b strings.Builder
	b.WriteString(n.parent)
	fmt.Fprintf(&b, "\nresource \"netbox_%s\" \"test\" {\n", n.name)
	for name, value := range n.attrs {
		if other, ok := replace[name]; ok {
			value = other
		}
		fmt.Fprintf(&b, "  %s = %s\n", name, value)
	}
	b.WriteString("}\n")
	return b.String()
}

// viaTerraformData returns the configuration with one attribute set to a value
// that Terraform learns only during apply.
func (n numericStringResource) viaTerraformData(attribute, value string) string {
	return fmt.Sprintf(`
resource "terraform_data" "value" {
  input            = %[1]q
  triggers_replace = %[1]q
}
`, value) + n.config(map[string]string{attribute: "terraform_data.value.output"})
}

func forNumericStringResources(t *testing.T, test func(t *testing.T, n numericStringResource, run func(steps ...resource.TestStep))) {
	t.Parallel()
	for i := range numericStringResources("") {
		prefix := testutil.RandomSlug("tf-test-num")
		n := numericStringResources(prefix)[i]
		t.Run(n.name, func(t *testing.T) {
			t.Parallel()
			test(t, n, func(steps ...resource.TestStep) {
				t.Helper()
				resource.Test(t, resource.TestCase{
					PreCheck:                 func() { testutil.TestAccPreCheck(t) },
					ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
					Steps:                    steps,
				})
			})
		})
	}
}

// invalidNumber matches the error for a value, which Terraform may wrap.
func invalidNumber(attribute, value string) *regexp.Regexp {
	return regexp.MustCompile(`(?s)\s` + attribute + `\s.*[Gg]ot:?\s+["']?` + strings.ReplaceAll(regexp.QuoteMeta(value), " ", `\s+`))
}

// Quantities can be written as strings or as numbers, and as numbers that are
// known only during apply.
func TestAccNumericStrings_valid(t *testing.T) {
	forNumericStringResources(t, func(t *testing.T, n numericStringResource, run func(steps ...resource.TestStep)) {
		var checks []resource.TestCheckFunc
		for attribute, value := range n.valid {
			checks = append(checks, resource.TestCheckResourceAttr(n.address(), attribute, value))
		}
		check := resource.ComposeAggregateTestCheckFunc(checks...)
		noop := planAction(n.address(), plancheck.ResourceActionNoop)
		steps := []resource.TestStep{
			{Config: n.config(n.valid), Check: check}, // unquoted
			{Config: n.config(nil), ConfigPlanChecks: noop, Check: check},
		}
		for attribute, value := range n.valid {
			// "42.0" without quotes is the number 42.
			if !strings.Contains(value, ".") {
				value += ".0"
			}
			steps = append(steps, resource.TestStep{Config: n.config(map[string]string{attribute: value}), ConfigPlanChecks: noop, Check: check})
		}
		run(append(steps, resource.TestStep{
			Config: n.viaTerraformData(firstKey(n.valid), n.valid[firstKey(n.valid)]), Check: check})...)
	})
}

func firstKey(m map[string]string) string {
	first := ""
	for key := range m {
		if first == "" || key < first {
			first = key
		}
	}
	return first
}

// A value that isn't a number is an error in the plan, not a part of it or
// nothing at all.
func TestAccNumericStrings_invalid(t *testing.T) {
	forNumericStringResources(t, func(t *testing.T, n numericStringResource, run func(steps ...resource.TestStep)) {
		var steps []resource.TestStep
		for attribute, value := range n.bad {
			steps = append(steps, resource.TestStep{
				Config:      n.config(map[string]string{attribute: fmt.Sprintf("%q", value)}),
				PlanOnly:    true,
				ExpectError: invalidNumber(attribute, value),
			})
		}
		run(steps...)
	})
}

// The same for a value that is known only during apply, both when the resource
// is created and when it is updated.
func TestAccNumericStrings_invalidAtApply(t *testing.T) {
	forNumericStringResources(t, func(t *testing.T, n numericStringResource, run func(steps ...resource.TestStep)) {
		var steps, update []resource.TestStep
		for attribute, value := range n.bad {
			step := resource.TestStep{Config: n.viaTerraformData(attribute, value), ExpectError: invalidNumber(attribute, value)}
			steps, update = append(steps, step), append(update, step)
		}
		steps = append(steps, resource.TestStep{Config: n.config(nil)})
		run(append(steps, update...)...)
	})
}

// NetBox returns "012.50" as 12.5. The state keeps what the configuration says,
// and a change of the number itself still shows.
func TestAccNumericStrings_otherSpelling(t *testing.T) {
	forNumericStringResources(t, func(t *testing.T, n numericStringResource, run func(steps ...resource.TestStep)) {
		quoted := map[string]string{}
		var checks []resource.TestCheckFunc
		for attribute, value := range n.other {
			quoted[attribute] = fmt.Sprintf("%q", value)
			checks = append(checks, resource.TestCheckResourceAttr(n.address(), attribute, value))
		}
		check := resource.ComposeAggregateTestCheckFunc(checks...)
		run(
			resource.TestStep{Config: n.config(quoted), Check: check},
			resource.TestStep{Config: n.config(quoted), ConfigPlanChecks: planAction(n.address(), plancheck.ResourceActionNoop)},
			resource.TestStep{Config: n.config(nil)},
			resource.TestStep{Config: n.config(quoted), Check: check},
		)
	})
}
