package resources_acceptance_tests

import (
	"fmt"
	"maps"
	"regexp"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

// coolingAttributes are those of objects that the provider managed before NetBox
// had cooling. The configurations are formatted with a name and more attributes.
var coolingAttributes = map[string]struct {
	path, config string
	// The attributes have a first and a second value.
	attributes map[string][2]any
}{
	"netbox_module_type": {
		path: "dcim/module-types/",
		config: "resource \"netbox_manufacturer\" \"test\" {\n  name = %[1]q\n  slug = %[1]q\n}\n\n" +
			"resource \"netbox_module_type\" \"test\" {\n  manufacturer = netbox_manufacturer.test.id\n  model = %[1]q\n%[2]s}\n",
		attributes: map[string][2]any{"cooling_method": {"liquid", "immersion"}},
	},
	"netbox_rack_type": {
		path: "dcim/rack-types/",
		config: "resource \"netbox_manufacturer\" \"test\" {\n  name = %[1]q\n  slug = %[1]q\n}\n\n" +
			"resource \"netbox_rack_type\" \"test\" {\n  manufacturer = netbox_manufacturer.test.id\n  model = %[1]q\n  slug = %[1]q\n  form_factor = \"4-post-cabinet\"\n%[2]s}\n",
		attributes: map[string][2]any{"cooling_capability": {"hybrid", "liquid-only"}, "cooling_capacity": {40.5, 0}},
	},
	"netbox_rack": {
		path: "dcim/racks/",
		config: "resource \"netbox_site\" \"test\" {\n  name = %[1]q\n  slug = %[1]q\n}\n\n" +
			"resource \"netbox_rack\" \"test\" {\n  name = %[1]q\n  site = netbox_site.test.id\n%[2]s}\n",
		attributes: map[string][2]any{"cooling_capability": {"hybrid", "liquid-only"}, "cooling_capacity": {40.5, 0}},
	},
}

func coolingAttributesName(t *testing.T) string {
	name := testutil.RandomSlug("tf-test-cooling-attr")
	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterObjectCleanup("dcim/manufacturers/", "name", name)
	cleanup.RegisterObjectCleanup("dcim/sites/", "name", name)
	cleanup.RegisterObjectCleanup("dcim/module-types/", "model", name)
	cleanup.RegisterObjectCleanup("dcim/rack-types/", "model", name)
	cleanup.RegisterObjectCleanup("dcim/racks/", "name", name)
	return name
}

func TestAccCoolingAttributes(t *testing.T) {
	testutil.TestAccPreCheck(t)
	testutil.SkipWithout(t, netboxversion.Cooling)
	t.Parallel()

	for resourceType, tt := range coolingAttributes {
		t.Run(resourceType, func(t *testing.T) {
			t.Parallel()
			address := resourceType + ".test"
			const changed = "  description = \"changed\"\n"
			values := func(i int) string {
				config := ""
				for name, value := range tt.attributes {
					config += fmt.Sprintf("  %s = %#v\n", name, value[i])
				}
				return config
			}
			has := func(path *string, i int) resource.TestCheckFunc {
				fields := map[string]any{}
				checks := []resource.TestCheckFunc{saveAPIPath(address, tt.path, path)}
				for name, value := range tt.attributes {
					if i < 0 {
						fields[name] = nil
						checks = append(checks, resource.TestCheckNoResourceAttr(address, name))
						continue
					}
					fields[name] = value[i]
					checks = append(checks,
						resource.TestCheckResourceAttr(address, name, fmt.Sprint(value[i])),
						resource.TestCheckResourceAttr("data."+address, name, fmt.Sprint(value[i])))
				}
				return resource.ComposeTestCheckFunc(append(checks, apiFields(path, fields))...)
			}
			outside := map[string]any{}
			for name, value := range tt.attributes {
				outside[name] = value[1]
			}
			run := func(t *testing.T, steps func(config func(string) string, path *string) []resource.TestStep) {
				t.Parallel()
				name := coolingAttributesName(t)
				var path string
				resource.Test(t, resource.TestCase{
					ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
					Steps: steps(func(attributes string) string {
						return fmt.Sprintf(tt.config, name, attributes) + fmt.Sprintf("\ndata %q \"test\" {\n  id = %s.id\n  depends_on = [%[2]s]\n}\n", resourceType, address)
					}, &path),
				})
			}
			t.Run("configured", func(t *testing.T) {
				run(t, func(config func(string) string, path *string) []resource.TestStep {
					update := expectAction(address, plancheck.ResourceActionUpdate)
					return []resource.TestStep{
						{Config: config(values(0)), Check: has(path, 0)},
						{ResourceName: address, Config: config(values(0)), ImportState: true, ImportStateKind: resource.ImportBlockWithID},
						{ResourceName: address, Config: config(values(0)), ImportState: true, ImportStateKind: resource.ImportBlockWithResourceIdentity},
						{Config: config(values(1)), ConfigPlanChecks: update, Check: has(path, 1)},
						{Config: config(""), ConfigPlanChecks: update, Check: has(path, -1)},
						// What somebody sets after that isn't Terraform's.
						{PreConfig: patchAPI(t, path, outside), Config: config(changed), Check: has(path, 1)},
					}
				})
			})
			t.Run("never configured", func(t *testing.T) {
				run(t, func(config func(string) string, path *string) []resource.TestStep {
					return []resource.TestStep{
						{Config: config(""), Check: has(path, -1)},
						{PreConfig: patchAPI(t, path, outside), Config: config(""), ConfigPlanChecks: expectAction(address, plancheck.ResourceActionNoop)},
						{Config: config(changed), Check: has(path, 1)},
					}
				})
			})
		})
	}
}

// NetBox copies both from the rack type whenever it saves the rack.
func TestAccCoolingAttributes_fromRackType(t *testing.T) {
	testutil.TestAccPreCheck(t)
	testutil.SkipWithout(t, netboxversion.Cooling)
	t.Parallel()

	name := coolingAttributesName(t)
	config := func(rackType, rack string) string {
		return fmt.Sprintf(coolingAttributes["netbox_rack_type"].config, name, rackType) + "\n" + fmt.Sprintf(coolingAttributes["netbox_rack"].config, name, rack)
	}
	const (
		first    = "  cooling_capability = \"hybrid\"\n  cooling_capacity = 40.5\n"
		second   = "  cooling_capability = \"liquid-only\"\n  cooling_capacity = 60\n"
		hasType  = "  rack_type = netbox_rack_type.test.id\n"
		changed  = "  description = \"changed\"\n"
		changed2 = "  description = \"changed again\"\n"
	)
	has := func(capability, capacity string) resource.TestCheckFunc {
		return resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttr("netbox_rack.test", "cooling_capability", capability),
			resource.TestCheckResourceAttr("netbox_rack.test", "cooling_capacity", capacity))
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config(first, ""), Check: resource.TestCheckNoResourceAttr("netbox_rack.test", "cooling_capability")},
			// The same as the rack type's.
			{Config: config(first, hasType+first), Check: has("hybrid", "40.5")},
			// Removing them doesn't plan to clear what the rack type decides.
			{Config: config(first, hasType), Check: has("hybrid", "40.5")},
			{Config: config(second, hasType+changed), Check: has("liquid-only", "60")},
			// NetBox keeps what it copied when the rack loses its type.
			{Config: config(second, changed2), Check: has("liquid-only", "60")},
			{Config: config(second, changed2+first), Check: has("hybrid", "40.5")},
		},
	})
}

func TestAccCoolingAttributes_unsupportedRelease(t *testing.T) {
	testutil.TestAccPreCheck(t)
	configs := map[string]string{}
	for resourceType, tt := range coolingAttributes {
		for name := range maps.Keys(tt.attributes) {
			configs[resourceType+"."+name] = fmt.Sprintf(tt.config, "tf-test-unsupported", fmt.Sprintf("  %s = %#v\n", name, tt.attributes[name][0]))
		}
	}
	testutil.TestUnsupportedRelease(t, netboxversion.Cooling, configs)
}

// NetBox replaces what a rack configures by the values of its rack type.
func TestAccRackResource_otherValueThanRackType(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()

	const hasType = "  rack_type = netbox_rack_type.test.id\n"
	for name, tt := range map[string]struct {
		cooling        bool
		rackType, rack string
		want           string
		// fixed has attributes for both that agree.
		fixedType, fixedRack string
	}{
		"form factor": {
			rack: "  form_factor = \"wall-frame\"\n", want: `form_factor from the rack type,\s+which\s+has\s+"4-post-cabinet"`,
			fixedRack: "  form_factor = \"4-post-cabinet\"\n",
		},
		"only in the rack type": {
			rackType: "  outer_width = 600\n  outer_unit = \"mm\"\n", want: `the\s+rack\s+has\s+no\s+value`,
			fixedType: "  outer_width = 600\n  outer_unit = \"mm\"\n", fixedRack: "  outer_width = 600\n  outer_unit = \"mm\"\n",
		},
		"cooling": {
			cooling: true, rackType: "  cooling_capacity = 40.5\n", rack: "  cooling_capacity = 60\n", want: `cooling_capacity from the\s+rack\s+type`,
			// The rack type changes in the same apply to what the rack has.
			fixedType: "  cooling_capacity = 60\n", fixedRack: "  cooling_capacity = 60\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if tt.cooling {
				testutil.SkipWithout(t, netboxversion.Cooling)
			}
			objectName := coolingAttributesName(t)
			config := func(rackType, rack string) string {
				return fmt.Sprintf(coolingAttributes["netbox_rack_type"].config, objectName, rackType) + "\n" +
					fmt.Sprintf(coolingAttributes["netbox_rack"].config, objectName, hasType+rack)
			}
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{
					{Config: config(tt.rackType, tt.rack), ExpectError: regexp.MustCompile(tt.want)},
					{Config: config(tt.fixedType, tt.fixedRack)},
				},
			})
		})
	}
}
