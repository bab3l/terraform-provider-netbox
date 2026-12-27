package resources_acceptance_tests

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// coolingObjects are the resources for cooling, with expressions for their
// attributes. They may refer to the objects in coolingSupport.
var coolingObjects = map[string]struct {
	path     string
	template bool
	// comments is whether the object has comments, instead of a label.
	comments bool
	required map[string]string
	// attributes are optional, with a first and a second value.
	attributes map[string][2]string
	// support has more objects that the attributes refer to.
	support string
}{
	"netbox_cooling_source": {
		path: "dcim/cooling-sources/", comments: true,
		required: map[string]string{"site": "netbox_site.test.id", "type": `"chiller"`},
		attributes: map[string][2]string{
			"location":         {"netbox_location.test.id", "netbox_location.other.slug"},
			"fluid_type":       {`"water"`, `"dielectric"`},
			"cooling_capacity": {"350.5", "0"},
		},
	},
	"netbox_cooling_feed": {
		path: "dcim/cooling-feeds/", comments: true,
		required: map[string]string{"cooling_source": "netbox_cooling_source.support.id"},
		attributes: map[string][2]string{
			"rack":             {"netbox_rack.test.id", "netbox_rack.other.name"},
			"tenant":           {"netbox_tenant.test.id", "netbox_tenant.other.slug"},
			"cooling_capacity": {"40", "12.25"},
			"max_flow":         {"100", "2.75"},
			"max_flow_unit":    {`"lpm"`, `"gpm"`},
		},
		support: `
resource "netbox_cooling_source" "support" {
  name = netbox_site.test.name
  site = netbox_site.test.id
  type = "cooling-tower"
}
`,
	},
	"netbox_cooling_intake": {
		path:     "dcim/cooling-intakes/",
		required: map[string]string{"device": "netbox_device.test.id"},
		attributes: map[string][2]string{
			"type":            {`"uqd"`, `"camlock"`},
			"diameter":        {"25", "0.75"},
			"diameter_unit":   {`"mm"`, `"in"`},
			"max_flow":        {"8.5", "2"},
			"max_flow_unit":   {`"lpm"`, `"gpm"`},
			"cooling_outflow": {"netbox_cooling_outflow.support[0].id", "netbox_cooling_outflow.support[1].id"},
		},
		support: `
resource "netbox_cooling_outflow" "support" {
  count  = 2
  name   = "support${count.index}"
  device = netbox_device.other.id
}
`,
	},
	"netbox_cooling_outflow": {
		path:     "dcim/cooling-outflows/",
		required: map[string]string{"device": "netbox_device.test.id"},
		attributes: map[string][2]string{
			"type":           {`"uqd"`, `"camlock"`},
			"diameter":       {"25", "0.75"},
			"diameter_unit":  {`"mm"`, `"in"`},
			"cooling_intake": {"netbox_cooling_intake.support[0].id", "netbox_cooling_intake.support[1].id"},
		},
		support: `
resource "netbox_cooling_intake" "support" {
  count  = 2
  name   = "support${count.index}"
  device = netbox_device.test.id
}
`,
	},
	"netbox_cooling_intake_template": {
		path: "dcim/cooling-intake-templates/", template: true,
		required: map[string]string{"device_type": "netbox_device_type.test.id"},
		attributes: map[string][2]string{
			"type":          {`"uqd"`, `"camlock"`},
			"diameter":      {"25", "0.75"},
			"diameter_unit": {`"mm"`, `"in"`},
			"max_flow":      {"8.5", "2"},
			"max_flow_unit": {`"lpm"`, `"gpm"`},
		},
	},
	"netbox_cooling_outflow_template": {
		path: "dcim/cooling-outflow-templates/", template: true,
		required: map[string]string{"device_type": "netbox_device_type.test.id"},
		attributes: map[string][2]string{
			"type":           {`"uqd"`, `"camlock"`},
			"diameter":       {"25", "0.75"},
			"diameter_unit":  {`"mm"`, `"in"`},
			"cooling_intake": {"netbox_cooling_intake_template.support[0].id", "netbox_cooling_intake_template.support[1].id"},
		},
		support: `
resource "netbox_cooling_intake_template" "support" {
  count       = 2
  name        = "support${count.index}"
  device_type = netbox_device_type.test.id
}
`,
	},
}

// coolingSupport returns two of each object that cooling objects refer to.
func coolingSupport(name string) string {
	config := fmt.Sprintf(`
resource "netbox_tag" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_site" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_manufacturer" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_device_role" "test" {
  name = %[1]q
  slug = %[1]q
}
`, name)
	for label, name := range map[string]string{"test": name, "other": name + "-other"} {
		config += fmt.Sprintf(`
resource "netbox_location" %[1]q {
  name = %[2]q
  slug = %[2]q
  site = netbox_site.test.id
}

resource "netbox_rack" %[1]q {
  name = %[2]q
  site = netbox_site.test.id
}

resource "netbox_tenant" %[1]q {
  name = %[2]q
  slug = %[2]q
}

resource "netbox_device_type" %[1]q {
  model        = %[2]q
  slug         = %[2]q
  manufacturer = netbox_manufacturer.test.id
}

resource "netbox_module_type" %[1]q {
  model        = %[2]q
  manufacturer = netbox_manufacturer.test.id
}

resource "netbox_device" %[1]q {
  name        = %[2]q
  site        = netbox_site.test.id
  role        = netbox_device_role.test.id
  device_type = netbox_device_type.%[1]s.id
}
`, label, name)
	}
	return config
}

// coolingConfig returns the resource with the attributes' first or second
// value, or without them if the index is negative.
func coolingConfig(resourceType, name string, index int) string {
	object := coolingObjects[resourceType]
	config := object.support + fmt.Sprintf("resource %q \"test\" {\n  name = %q\n", resourceType, name)
	for _, attribute := range slices.Sorted(maps.Keys(object.required)) {
		config += fmt.Sprintf("  %s = %s\n", attribute, object.required[attribute])
	}
	if index >= 0 {
		for _, attribute := range slices.Sorted(maps.Keys(object.attributes)) {
			config += fmt.Sprintf("  %s = %s\n", attribute, object.attributes[attribute][index])
		}
		config += fmt.Sprintf("  description = \"Description %d\"\n", index)
		if object.comments {
			config += fmt.Sprintf("  comments = \"Some comments %d\"\n", index)
		} else {
			config += fmt.Sprintf("  label = \"Label %d\"\n", index)
		}
		if !object.template {
			config += "  tags = [netbox_tag.test.slug]\n"
		}
	}
	// The object keeps the tag when the attribute is removed, and NetBox may fail
	// to delete a tag at the same time as an object that has it.
	return config + "  depends_on = [netbox_tag.test]\n}\n"
}

// coolingCleanup deletes what a failed test leaves. Deleting a device or device
// type deletes its components.
func coolingCleanup(t *testing.T, name string) {
	cleanup := testutil.NewCleanupResource(t)
	for _, object := range []struct{ path, field string }{
		// In reverse: what others refer to comes first.
		{"extras/tags/", "name"}, {"dcim/manufacturers/", "name"}, {"dcim/device-roles/", "name"}, {"tenancy/tenants/", "name"},
		{"dcim/sites/", "name"}, {"dcim/locations/", "name"}, {"dcim/racks/", "name"},
		{"dcim/module-types/", "model"}, {"dcim/device-types/", "model"}, {"dcim/devices/", "name"},
		{"dcim/cooling-sources/", "name"}, {"dcim/cooling-feeds/", "name"},
	} {
		for _, suffix := range []string{"", "-other", "-2"} {
			cleanup.RegisterObjectCleanup(object.path, object.field, name+suffix)
		}
	}
}

func coolingName(t *testing.T) string {
	t.Helper()
	testutil.SkipWithout(t, netboxversion.Cooling)
	name := testutil.RandomSlug("tf-test-cooling")
	coolingCleanup(t, name)
	return name
}

func coolingTest(t *testing.T, resourceType string, steps ...resource.TestStep) {
	t.Helper()
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		CheckDestroy:             testutil.CheckObjectsDestroyed(resourceType, coolingObjects[resourceType].path),
		Steps:                    steps,
	})
}

func TestAccCooling_full(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()
	for resourceType, object := range coolingObjects {
		t.Run(resourceType, func(t *testing.T) {
			testutil.SkipWithout(t, netboxversion.Cooling)
			t.Parallel()
			address := resourceType + ".test"
			name := coolingName(t)
			support := coolingSupport(name)
			var path string

			check := func(name string, index int) resource.TestCheckFunc {
				checks := []resource.TestCheckFunc{
					saveAPIPath(address, object.path, &path),
					resource.TestCheckResourceAttr(address, "name", name),
				}
				text := map[string]string{"description": "Description", "label": "Label"}
				if object.comments {
					delete(text, "label")
					text["comments"] = "Some comments"
				}
				if index < 0 {
					empty := map[string]any{}
					for attribute := range text {
						empty[attribute] = ""
						checks = append(checks, resource.TestCheckNoResourceAttr(address, attribute))
					}
					for attribute := range object.attributes {
						empty[attribute] = nil
						checks = append(checks, resource.TestCheckNoResourceAttr(address, attribute))
					}
					return resource.ComposeTestCheckFunc(append(checks, apiFields(&path, empty))...)
				}
				for attribute, prefix := range text {
					checks = append(checks, resource.TestCheckResourceAttr(address, attribute, fmt.Sprintf("%s %d", prefix, index)))
				}
				for attribute, values := range object.attributes {
					if strings.HasPrefix(values[index], "netbox_") {
						checks = append(checks, resource.TestCheckResourceAttrSet(address, attribute))
					} else {
						checks = append(checks, resource.TestCheckResourceAttr(address, attribute, strings.Trim(values[index], `"`)))
					}
				}
				if !object.template {
					checks = append(checks, resource.TestCheckResourceAttr(address, "tags.#", "1"))
				}
				return resource.ComposeTestCheckFunc(checks...)
			}
			importBlock := func(config string, kind resource.ImportStateKind) resource.TestStep {
				return resource.TestStep{Config: config, ResourceName: address, ImportState: true, ImportStateKind: kind}
			}
			minimal := support + coolingConfig(resourceType, name, -1)
			first := support + coolingConfig(resourceType, name, 0)
			second := resource.TestStep{
				Config:           support + coolingConfig(resourceType, name+"-2", 1),
				ConfigPlanChecks: expectAction(address, plancheck.ResourceActionUpdate),
				Check:            check(name+"-2", 1),
			}
			steps := []resource.TestStep{
				{Config: minimal, Check: check(name, -1)},
				importBlock(minimal, resource.ImportBlockWithID),
				{Config: first, ConfigPlanChecks: expectAction(address, plancheck.ResourceActionUpdate), Check: check(name, 0)},
				importBlock(first, resource.ImportBlockWithID),
			}
			if !object.template {
				steps = append(steps, importBlock(first, resource.ImportBlockWithResourceIdentity))

				// The provider has no attribute for the owner, and must keep it.
				owner := createInNetBox(t, "users/owners/", map[string]any{"name": name, "group": nil})
				second.PreConfig = patchAPI(t, &path, map[string]any{"owner": owner})
				second.Check = resource.ComposeTestCheckFunc(second.Check, func(*terraform.State) error {
					_, got, err := netboxAPI(http.MethodGet, path, nil)
					if err != nil {
						return err
					}
					if _, current, ok := sameFields(got, map[string]any{"owner": owner}); !ok {
						return fmt.Errorf("owner = %v, want %v", current, owner)
					}
					return nil
				})
			}
			steps = append(steps, second,
				resource.TestStep{Config: minimal, ConfigPlanChecks: expectAction(address, plancheck.ResourceActionUpdate), Check: check(name, -1)})
			coolingTest(t, resourceType, steps...)
		})
	}
}

func TestAccCooling_externalDeletion(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()
	for resourceType, object := range coolingObjects {
		t.Run(resourceType, func(t *testing.T) {
			testutil.SkipWithout(t, netboxversion.Cooling)
			t.Parallel()
			name := coolingName(t)
			testutil.RunExternalDeletionTest(t, testutil.ExternalDeletionTestConfig{
				ResourceName: resourceType,
				Config:       func() string { return coolingSupport(name) + coolingConfig(resourceType, name, -1) },
				DeleteFunc:   func(_ context.Context, id string) error { return testutil.DeleteObject(object.path, id) },
				CheckDestroy: testutil.CheckObjectsDestroyed(resourceType, object.path),
			})
		})
	}
}

// NetBox can't move a component or template, so another parent replaces it.
// Writing the same parent another way doesn't.
func TestAccCooling_parentChange(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()
	component := []string{"device = netbox_device.test.id", "device = netbox_device.test.name", "device = netbox_device.other.id"}
	template := []string{
		"device_type = netbox_device_type.test.id", "device_type = netbox_device_type.test.slug", "device_type = netbox_device_type.other.id",
		"module_type = netbox_module_type.test.id",
	}
	for resourceType, parents := range map[string][]string{
		"netbox_cooling_intake":           component,
		"netbox_cooling_outflow":          component,
		"netbox_cooling_intake_template":  template,
		"netbox_cooling_outflow_template": template,
	} {
		t.Run(resourceType, func(t *testing.T) {
			testutil.SkipWithout(t, netboxversion.Cooling)
			t.Parallel()
			name := coolingName(t)
			var steps []resource.TestStep
			for i, parent := range parents {
				action := plancheck.ResourceActionReplace
				switch i {
				case 0:
					action = plancheck.ResourceActionCreate
				case 1:
					action = plancheck.ResourceActionUpdate
				}
				steps = append(steps, resource.TestStep{
					Config:           coolingSupport(name) + fmt.Sprintf("resource %q \"test\" {\n  name = \"cooling\"\n  %s\n}\n", resourceType, parent),
					ConfigPlanChecks: expectAction(resourceType+".test", action),
				})
			}
			coolingTest(t, resourceType, steps...)
		})
	}
}

// A new device gets the components of its type's templates, connected like them.
func TestAccCooling_templatesCopied(t *testing.T) {
	testutil.TestAccPreCheck(t)
	testutil.SkipWithout(t, netboxversion.Cooling)
	t.Parallel()
	name := coolingName(t)
	coolingTest(t, "netbox_cooling_outflow_template", resource.TestStep{
		Config: coolingSupport(name) + fmt.Sprintf(`
resource "netbox_cooling_intake_template" "test" {
  name          = "supply"
  device_type   = netbox_device_type.test.id
  type          = "uqd"
  max_flow      = 1.5
  max_flow_unit = "lpm"
}

resource "netbox_cooling_outflow_template" "test" {
  name           = "return"
  device_type    = netbox_device_type.test.id
  cooling_intake = netbox_cooling_intake_template.test.id
}

resource "netbox_device" "copy" {
  name        = "%s-2"
  site        = netbox_site.test.id
  role        = netbox_device_role.test.id
  device_type = netbox_device_type.test.id
  depends_on  = [netbox_cooling_intake_template.test, netbox_cooling_outflow_template.test]
}

data "netbox_cooling_intake" "test" {
  name      = "supply"
  device_id = netbox_device.copy.id
}

data "netbox_cooling_outflow" "test" {
  name      = "return"
  device_id = netbox_device.copy.id
}
`, name),
		Check: resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttr("data.netbox_cooling_intake.test", "type", "uqd"),
			resource.TestCheckResourceAttr("data.netbox_cooling_intake.test", "max_flow", "1.5"),
			resource.TestCheckResourceAttrPair("data.netbox_cooling_outflow.test", "cooling_intake_id", "data.netbox_cooling_intake.test", "id"),
		),
	})
}

// The configuration errors don't depend on the NetBox release.
func TestAccCooling_invalid(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()
	for name, tt := range map[string]struct{ config, want string }{
		"quantity without unit": {`resource "netbox_cooling_intake" "test" {
  name     = "test"
  device   = "1"
  diameter = 5
}`, "diameter_unit"},
		"unit without quantity": {`resource "netbox_cooling_feed" "test" {
  name           = "test"
  cooling_source = "1"
  max_flow_unit  = "lpm"
}`, "max_flow"},
		"zero quantity": {`resource "netbox_cooling_outflow" "test" {
  name          = "test"
  device        = "1"
  diameter      = 0
  diameter_unit = "mm"
}`, "at least 0.01"},
		"template without parent": {`resource "netbox_cooling_intake_template" "test" {
  name = "test"
}`, "device_type"},
		"template with two parents": {`resource "netbox_cooling_outflow_template" "test" {
  name        = "test"
  device_type = "1"
  module_type = "1"
}`, "device_type"},
		"cooling method": {`resource "netbox_device_type" "test" {
  model          = "test"
  slug           = "test"
  manufacturer   = "1"
  cooling_method = "wind"
}`, "cooling_method"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
				Steps:                    []resource.TestStep{{Config: tt.config, PlanOnly: true, ExpectError: regexp.MustCompile(tt.want)}},
			})
		})
	}
}

func TestAccCooling_unsupportedRelease(t *testing.T) {
	testutil.TestAccPreCheck(t)
	component := "name = \"test\"\n  device = \"1\""
	template := "name = \"test\"\n  device_type = \"1\""
	configs := map[string]string{}
	for resourceType, attributes := range map[string]string{
		"netbox_cooling_source":           "name = \"test\"\n  site = \"1\"\n  type = \"chiller\"",
		"netbox_cooling_feed":             "name = \"test\"\n  cooling_source = \"1\"",
		"netbox_cooling_intake":           component,
		"netbox_cooling_outflow":          component,
		"netbox_cooling_intake_template":  template,
		"netbox_cooling_outflow_template": template,
		"netbox_device_type":              "model = \"test\"\n  slug = \"test\"\n  manufacturer = \"1\"\n  cooling_method = \"air\"",
		"netbox_device":                   "name = \"test\"\n  site = \"1\"\n  role = \"1\"\n  device_type = \"1\"\n  cooling_method = \"air\"",
	} {
		configs[resourceType] = fmt.Sprintf("resource %q \"test\" {\n  %s\n}\n", resourceType, attributes)
	}
	testutil.TestUnsupportedRelease(t, netboxversion.Cooling, configs)
}

// The cooling method is cleared when it is removed if Terraform set it, and kept
// if it came from the device type or from outside Terraform.
func TestAccCoolingMethod(t *testing.T) {
	testutil.TestAccPreCheck(t)
	testutil.SkipWithout(t, netboxversion.Cooling)
	t.Parallel()

	const device, deviceType = "netbox_device.test", "netbox_device_type.test"
	config := func(name, typeAttributes, deviceAttributes string) string {
		return fmt.Sprintf(`
resource "netbox_site" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_manufacturer" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_device_role" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_device_type" "test" {
  model        = %[1]q
  slug         = %[1]q
  manufacturer = netbox_manufacturer.test.id
  %[2]s
}

resource "netbox_device" "test" {
  name        = %[1]q
  site        = netbox_site.test.id
  role        = netbox_device_role.test.id
  device_type = netbox_device_type.test.id
  %[3]s
}
`, name, typeAttributes, deviceAttributes)
	}
	method := func(value string) string { return fmt.Sprintf("cooling_method = %q\n", value) }
	const changed = "description = \"changed\"\n"

	var typePath, devicePath string
	check := func(typeWant, deviceWant string) resource.TestCheckFunc {
		checks := []resource.TestCheckFunc{
			saveAPIPath(deviceType, "dcim/device-types/", &typePath),
			saveAPIPath(device, "dcim/devices/", &devicePath),
		}
		for address, tt := range map[string]struct {
			path *string
			want string
		}{deviceType: {&typePath, typeWant}, device: {&devicePath, deviceWant}} {
			if tt.want == "" {
				checks = append(checks, resource.TestCheckNoResourceAttr(address, "cooling_method"), apiFields(tt.path, map[string]any{"cooling_method": nil}))
			} else {
				checks = append(checks, resource.TestCheckResourceAttr(address, "cooling_method", tt.want), apiFields(tt.path, map[string]any{"cooling_method": tt.want}))
			}
		}
		return resource.ComposeTestCheckFunc(checks...)
	}
	importStep := func(config, address string) resource.TestStep {
		return resource.TestStep{Config: config, ResourceName: address, ImportState: true, ImportStateKind: resource.ImportBlockWithID}
	}

	name := coolingName(t)
	inherited := config(name, method("liquid"), "")
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: inherited, Check: check("liquid", "liquid")},
			importStep(inherited, deviceType),
			importStep(inherited, device),
			// An update keeps what the device inherited.
			{Config: config(name, method("liquid"), changed), Check: check("liquid", "liquid")},
			{Config: config(name, method("hybrid"), method("air")), Check: check("hybrid", "air")},
			{Config: config(name, "", ""), Check: check("", "")},
			// What somebody sets after that isn't Terraform's.
			{
				PreConfig: func() {
					patchAPI(t, &typePath, map[string]any{"cooling_method": "immersion"})()
					patchAPI(t, &devicePath, map[string]any{"cooling_method": "immersion"})()
				},
				Config: config(name, changed, changed), Check: check("immersion", "immersion"),
			},
		},
	})
}
