package resources_acceptance_tests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

const outerSize = "  outer_width = 600\n  outer_unit = \"mm\"\n"

func outerHeight(height int) string { return fmt.Sprintf("  outer_height = %d\n", height) }

func TestAccRackOuterHeight(t *testing.T) {
	testutil.TestAccPreCheck(t)
	testutil.SkipWithout(t, netboxversion.RackOuterHeight)
	t.Parallel()

	const changed = "  description = \"changed\"\n"
	for _, resourceType := range []string{"netbox_rack", "netbox_rack_type"} {
		tt := coolingAttributes[resourceType]
		address := resourceType + ".test"
		run := func(t *testing.T, steps func(config func(string) string, has func(any) resource.TestCheckFunc, outside func(int) func()) []resource.TestStep) {
			t.Helper()
			name := coolingAttributesName(t)
			var path string
			config := func(attributes string) string {
				return fmt.Sprintf(tt.config, name, outerSize+attributes) + fmt.Sprintf("\ndata %q \"test\" {\n  id = %s.id\n  depends_on = [%[2]s]\n}\n", resourceType, address)
			}
			has := func(height any) resource.TestCheckFunc {
				checks := []resource.TestCheckFunc{saveAPIPath(address, tt.path, &path), apiFields(&path, map[string]any{"outer_height": height, "outer_width": 600})}
				for _, a := range []string{address, "data." + address} {
					if height == nil {
						checks = append(checks, resource.TestCheckNoResourceAttr(a, "outer_height"))
					} else {
						checks = append(checks, resource.TestCheckResourceAttr(a, "outer_height", fmt.Sprint(height)))
					}
				}
				return resource.ComposeTestCheckFunc(checks...)
			}
			outside := func(height int) func() { return patchAPI(t, &path, map[string]any{"outer_height": height}) }
			resource.Test(t, resource.TestCase{ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories, Steps: steps(config, has, outside)})
		}
		update, noop := expectAction(address, plancheck.ResourceActionUpdate), expectAction(address, plancheck.ResourceActionNoop)
		t.Run(resourceType+" configured", func(t *testing.T) {
			t.Parallel()
			run(t, func(config func(string) string, has func(any) resource.TestCheckFunc, outside func(int) func()) []resource.TestStep {
				return []resource.TestStep{
					{Config: config(outerHeight(2000)), Check: has(2000)},
					{ResourceName: address, Config: config(outerHeight(2000)), ImportState: true, ImportStateKind: resource.ImportBlockWithID},
					{ResourceName: address, Config: config(outerHeight(2000)), ImportState: true, ImportStateKind: resource.ImportBlockWithResourceIdentity},
					{Config: config(outerHeight(2100)), ConfigPlanChecks: update, Check: has(2100)},
					{PreConfig: outside(1900), Config: config(outerHeight(2100)), ConfigPlanChecks: update, Check: has(2100)},
					{Config: config(""), ConfigPlanChecks: update, Check: has(nil)},
					// What somebody sets after that isn't Terraform's.
					{PreConfig: outside(1900), Config: config(changed), Check: has(1900)},
				}
			})
		})
		t.Run(resourceType+" never configured", func(t *testing.T) {
			t.Parallel()
			run(t, func(config func(string) string, has func(any) resource.TestCheckFunc, outside func(int) func()) []resource.TestStep {
				return []resource.TestStep{
					{Config: config(""), Check: has(nil)},
					{PreConfig: outside(1900), Config: config(""), ConfigPlanChecks: noop},
					{Config: config(changed), Check: has(1900)},
				}
			})
		})
	}
}

// NetBox copies it from the rack type whenever it saves the rack.
func TestAccRackOuterHeight_fromRackType(t *testing.T) {
	testutil.TestAccPreCheck(t)
	testutil.SkipWithout(t, netboxversion.RackOuterHeight)
	t.Parallel()

	name := coolingAttributesName(t)
	config := func(rackType, rack string) string {
		return fmt.Sprintf(coolingAttributes["netbox_rack_type"].config, name, outerSize+rackType) + "\n" +
			fmt.Sprintf(coolingAttributes["netbox_rack"].config, name, "  rack_type = netbox_rack_type.test.id\n"+outerSize+rack)
	}
	has := func(height string) resource.TestCheckFunc {
		return resource.TestCheckResourceAttr("netbox_rack.test", "outer_height", height)
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config(outerHeight(2000), ""), Check: has("2000")},
			{Config: config(outerHeight(2000), outerHeight(2000)), Check: has("2000")},
			{Config: config(outerHeight(2000), outerHeight(2100)), ExpectError: regexp.MustCompile(`outer_height from the rack type,\s+which\s+has\s+2000`)},
			{Config: config(outerHeight(2100), outerHeight(2100)), Check: has("2100")},
		},
	})
}

func TestAccRackOuterHeight_unsupportedRelease(t *testing.T) {
	testutil.TestAccPreCheck(t)
	configs := map[string]string{}
	for _, resourceType := range []string{"netbox_rack", "netbox_rack_type"} {
		configs[resourceType] = fmt.Sprintf(coolingAttributes[resourceType].config, "tf-test-unsupported", outerSize+outerHeight(2000))
	}
	testutil.TestUnsupportedRelease(t, netboxversion.RackOuterHeight, configs)
}
