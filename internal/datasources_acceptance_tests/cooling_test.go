package datasources_acceptance_tests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// coolingDataSources have the attribute that narrows a search by name, with its
// value for the object to find, and more attributes to compare.
var coolingDataSources = map[string]struct {
	parent, parentID string
	values           map[string]string
	references       map[string]string
}{
	"cooling_source": {
		"site_id", "netbox_site.test[0].id",
		map[string]string{"type": "chiller", "status": "planned", "fluid_type": "water", "cooling_capacity": "350.5"},
		map[string]string{"location_id": "netbox_location.test.id"},
	},
	"cooling_feed": {
		"cooling_source_id", "netbox_cooling_source.test[0].id",
		map[string]string{"status": "active", "max_flow": "100", "max_flow_unit": "lpm", "cooling_capacity": "40"},
		map[string]string{"rack_id": "netbox_rack.test.id", "tenant_id": "netbox_tenant.test.id"},
	},
	"cooling_intake": {
		"device_id", "netbox_device.test[0].id",
		map[string]string{"type": "uqd", "diameter": "25", "diameter_unit": "mm", "max_flow": "8.5", "max_flow_unit": "lpm", "label": "Label", "cooling_outflow": "supply"},
		map[string]string{"cooling_outflow_id": "netbox_cooling_outflow.supply.id"},
	},
	"cooling_outflow": {
		"device_id", "netbox_device.test[0].id",
		map[string]string{"type": "uqd", "diameter": "25", "diameter_unit": "mm", "label": "Label"},
		map[string]string{"cooling_intake_id": "netbox_cooling_intake.test[0].id"},
	},
	"cooling_intake_template": {
		"device_type_id", "netbox_device_type.test[0].id",
		map[string]string{"type": "uqd", "diameter": "25", "diameter_unit": "mm", "max_flow": "8.5", "max_flow_unit": "lpm", "label": "Label"}, nil,
	},
	"cooling_outflow_template": {
		"device_type_id", "netbox_device_type.test[0].id",
		map[string]string{"type": "uqd", "diameter": "25", "diameter_unit": "mm", "label": "Label"},
		map[string]string{"cooling_intake_id": "netbox_cooling_intake_template.test[0].id"},
	},
}

// coolingObjectsConfig has two of each cooling object with the same name and
// another parent. Only the first has the optional attributes.
func coolingObjectsConfig(name string) string {
	return fmt.Sprintf(`
locals {
  first = [true, null]
}

resource "netbox_site" "test" {
  count = 2
  name  = "%[1]s-${count.index}"
  slug  = "%[1]s-${count.index}"
}

resource "netbox_location" "test" {
  name = %[1]q
  slug = %[1]q
  site = netbox_site.test[0].id
}

resource "netbox_rack" "test" {
  name = %[1]q
  site = netbox_site.test[0].id
}

resource "netbox_tenant" "test" {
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
  count          = 2
  model          = "%[1]s-${count.index}"
  slug           = "%[1]s-${count.index}"
  manufacturer   = netbox_manufacturer.test.id
  cooling_method = "liquid"
}

resource "netbox_device" "test" {
  count          = 2
  name           = "%[1]s-${count.index}"
  site           = netbox_site.test[0].id
  role           = netbox_device_role.test.id
  device_type    = netbox_device_type.test[count.index].id
  cooling_method = "hybrid"
}

resource "netbox_cooling_source" "test" {
  count            = 2
  name             = %[1]q
  site             = netbox_site.test[count.index].id
  type             = "chiller"
  status           = "planned"
  location         = local.first[count.index] == null ? null : netbox_location.test.id
  fluid_type       = "water"
  cooling_capacity = 350.5
  description      = "Description"
}

resource "netbox_cooling_feed" "test" {
  count            = 2
  name             = %[1]q
  cooling_source   = netbox_cooling_source.test[count.index].id
  rack             = local.first[count.index] == null ? null : netbox_rack.test.id
  tenant           = netbox_tenant.test.id
  cooling_capacity = 40
  max_flow         = 100
  max_flow_unit    = "lpm"
  description      = "Description"
}

resource "netbox_cooling_outflow" "supply" {
  name   = "supply"
  device = netbox_device.test[1].id
}

resource "netbox_cooling_intake" "test" {
  count           = 2
  name            = %[1]q
  device          = netbox_device.test[count.index].id
  label           = "Label"
  type            = "uqd"
  diameter        = 25
  diameter_unit   = "mm"
  max_flow        = 8.5
  max_flow_unit   = "lpm"
  cooling_outflow = local.first[count.index] == null ? null : netbox_cooling_outflow.supply.id
  description     = "Description"
}

resource "netbox_cooling_outflow" "test" {
  count          = 2
  name           = %[1]q
  device         = netbox_device.test[count.index].id
  label          = "Label"
  type           = "uqd"
  diameter       = 25
  diameter_unit  = "mm"
  cooling_intake = netbox_cooling_intake.test[count.index].id
  description    = "Description"
}

resource "netbox_cooling_intake_template" "test" {
  count         = 2
  name          = %[1]q
  device_type   = netbox_device_type.test[count.index].id
  label         = "Label"
  type          = "uqd"
  diameter      = 25
  diameter_unit = "mm"
  max_flow      = 8.5
  max_flow_unit = "lpm"
  description   = "Description"
  depends_on    = [netbox_device.test] # which would get copies
}

resource "netbox_cooling_outflow_template" "test" {
  count          = 2
  name           = %[1]q
  device_type    = netbox_device_type.test[count.index].id
  label          = "Label"
  type           = "uqd"
  diameter       = 25
  diameter_unit  = "mm"
  cooling_intake = netbox_cooling_intake_template.test[count.index].id
  description    = "Description"
  depends_on     = [netbox_device.test]
}
`, name)
}

func TestAccCoolingDataSources(t *testing.T) {
	testutil.TestAccPreCheck(t)
	testutil.SkipWithout(t, netboxversion.Cooling)
	t.Parallel()

	name := testutil.RandomSlug("tf-test-cooling-ds")
	cleanup := testutil.NewCleanupResource(t)
	for _, object := range []struct{ path, field string }{
		// In reverse: what others refer to comes first.
		{"dcim/manufacturers/", "name"}, {"dcim/device-roles/", "name"}, {"tenancy/tenants/", "name"},
		{"dcim/sites/", "name"}, {"dcim/locations/", "name"}, {"dcim/racks/", "name"}, {"dcim/device-types/", "model"},
		{"dcim/devices/", "name"}, {"dcim/cooling-sources/", "name"}, {"dcim/cooling-feeds/", "name"},
	} {
		for _, suffix := range []string{"", "-0", "-1"} {
			cleanup.RegisterObjectCleanup(object.path, object.field, name+suffix)
		}
	}

	objects := coolingObjectsConfig(name)
	lookups := `
data "netbox_device" "test" {
  id = netbox_device.test[0].id
}

data "netbox_device_type" "test" {
  id = netbox_device_type.test[0].id
}
`
	checks := []resource.TestCheckFunc{
		resource.TestCheckResourceAttr("data.netbox_device.test", "cooling_method", "hybrid"),
		resource.TestCheckResourceAttr("data.netbox_device_type.test", "cooling_method", "liquid"),
	}
	var ambiguous []resource.TestStep
	for typeName, object := range coolingDataSources {
		lookups += fmt.Sprintf(`
data "netbox_%[1]s" "id" {
  id = netbox_%[1]s.test[0].id
}

data "netbox_%[1]s" "name" {
  name = netbox_%[1]s.test[0].name
  %[2]s = %[3]s
}
`, typeName, object.parent, object.parentID)
		for _, lookup := range []string{"id", "name"} {
			address := "data.netbox_" + typeName + "." + lookup
			pair := func(attribute, reference string) resource.TestCheckFunc {
				reference = regexp.MustCompile(`\[(\d)\]`).ReplaceAllString(reference, ".$1")
				return resource.TestCheckResourceAttrPair(address, attribute, reference[:len(reference)-len(".id")], "id")
			}
			checks = append(checks,
				pair("id", "netbox_"+typeName+".test[0].id"), pair(object.parent, object.parentID),
				resource.TestCheckResourceAttr(address, "name", name),
				resource.TestCheckResourceAttrSet(address, "display_name"),
				resource.TestCheckResourceAttr(address, "description", "Description"))
			for attribute, value := range object.values {
				checks = append(checks, resource.TestCheckResourceAttr(address, attribute, value))
			}
			for attribute, reference := range object.references {
				checks = append(checks, pair(attribute, reference))
			}
		}
		ambiguous = append(ambiguous,
			resource.TestStep{
				Config:      objects + fmt.Sprintf("data \"netbox_%[1]s\" \"test\" {\n  name = netbox_%[1]s.test[0].name\n}\n", typeName),
				ExpectError: regexp.MustCompile("Multiple cooling .* found"),
			},
			resource.TestStep{
				Config:      objects + fmt.Sprintf("data \"netbox_%s\" \"test\" {\n  name = \"%s-missing\"\n}\n", typeName, name),
				ExpectError: regexp.MustCompile("No matching cooling .* found"),
			})
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps:                    append([]resource.TestStep{{Config: objects + lookups, Check: resource.ComposeAggregateTestCheckFunc(checks...)}}, ambiguous...),
	})
}

func TestAccCoolingDataSources_unsupportedRelease(t *testing.T) {
	testutil.TestAccPreCheck(t)
	configs := map[string]string{}
	for typeName := range coolingDataSources {
		configs[typeName] = fmt.Sprintf("data \"netbox_%s\" \"test\" {\n  id = \"1\"\n}\n", typeName)
	}
	testutil.TestUnsupportedRelease(t, netboxversion.Cooling, configs)
}
