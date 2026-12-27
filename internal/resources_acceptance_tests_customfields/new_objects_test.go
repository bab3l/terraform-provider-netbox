//go:build customfields
// +build customfields

package resources_acceptance_tests_customfields

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

// newObject is a resource, with the name or description %[1]q.
type newObject struct {
	// supported reports the release that has the object. Nil means all.
	supported *netboxversion.Capability
	// objectType is what custom fields and dataSource what the data source calls it.
	objectType, dataSource string
	path, attributes       string
	// base holds what the object needs.
	base string
	// notImported are the attributes that an import by identity leaves out.
	notImported []string
}

func newObjects() map[string]newObject {
	since := func(capability netboxversion.Capability) *netboxversion.Capability { return &capability }
	const nameAndSlug = "name = %[1]q\n  slug = %[1]q"
	return map[string]newObject{
		"netbox_rack_group":           {since(netboxversion.RackGroups), "dcim.rackgroup", "netbox_rack_group", "dcim/rack-groups/", nameAndSlug, "", nil},
		"netbox_cable_bundle":         {since(netboxversion.CableBundles), "dcim.cablebundle", "netbox_cable_bundle", "dcim/cable-bundles/", "name = %[1]q", "", nil},
		"netbox_module_bay_type":      {since(netboxversion.ModuleBayTypes), "dcim.modulebaytype", "netbox_module_bay_type", "dcim/module-bay-types/", nameAndSlug, "", nil},
		"netbox_virtual_machine_type": {since(netboxversion.VirtualMachineTypes), "virtualization.virtualmachinetype", "netbox_virtual_machine_type", "virtualization/virtual-machine-types/", nameAndSlug, "", nil},
		"netbox_module_type_profile":  {since(netboxversion.ModuleTypeProfiles), "dcim.moduletypeprofile", "netbox_module_type_profile", "dcim/module-type-profiles/", "name = %[1]q", "", nil},
		// NetBox doesn't store the parent of an allocated address or prefix.
		"netbox_available_ip_address": {nil, "ipam.ipaddress", "netbox_ip_address", "ipam/ip-addresses/", "prefix_id = netbox_prefix.base.id", newObjectsPrefix, []string{"prefix_id", "tags"}},
		"netbox_available_prefix":     {nil, "ipam.prefix", "netbox_prefix", "ipam/prefixes/", "parent_prefix_id = netbox_prefix.base.id\n  prefix_length = 28", newObjectsPrefix, []string{"parent_prefix_id", "tags"}},
		"netbox_available_vlan":       {nil, "ipam.vlan", "netbox_vlan", "ipam/vlans/", "name = %[1]q\n  group = netbox_vlan_group.base.id", "resource \"netbox_vlan_group\" \"base\" {\n  name = %[1]q\n  slug = %[1]q\n}\n", []string{"tags"}},
	}
}

const newObjectsPrefix = `
resource "netbox_vrf" "base" {
  name = %[1]q
}

resource "netbox_prefix" "base" {
  prefix      = "10.0.0.0/24"
  vrf         = netbox_vrf.base.id
  description = %[1]q
}
`

// Custom fields in the configuration are managed; others are preserved in NetBox
// and stay out of the state. The data source shows all of them.
func TestAccNewObjects_CustomFieldsAndTags(t *testing.T) {
	testutil.TestAccPreCheck(t)
	for resourceType, object := range newObjects() {
		t.Run(resourceType, func(t *testing.T) {
			if object.supported != nil {
				testutil.SkipWithout(t, *object.supported)
			}
			name := testutil.RandomSlug("tf-test-new-cf")
			cfEnv, cfOwner := testutil.RandomCustomFieldName("tf_env"), testutil.RandomCustomFieldName("tf_owner")
			cleanup := testutil.NewCleanupResource(t)
			cleanup.RegisterCustomFieldCleanup(cfEnv)
			cleanup.RegisterCustomFieldCleanup(cfOwner)
			// In reverse: what others refer to comes first.
			for _, registration := range [][2]string{
				{"extras/tags/", "name"}, {"ipam/vlan-groups/", "name"}, {"ipam/vrfs/", "name"},
				{"ipam/prefixes/", "description"}, {object.path, "description"},
			} {
				cleanup.RegisterObjectCleanup(registration[0], registration[1], name)
			}

			address, dataSource := resourceType+".test", "data."+object.dataSource+".test"
			field := func(resourceName, value string) string {
				return fmt.Sprintf("{ name = netbox_custom_field.%s.name, type = \"text\", value = %q },", resourceName, value)
			}
			config := func(tagsAndCustomFields string) string {
				return fmt.Sprintf(`
resource "netbox_custom_field" "env" {
  name         = %[2]q
  type         = "text"
  object_types = [%[4]q]
}

resource "netbox_custom_field" "owner" {
  name         = %[3]q
  type         = "text"
  object_types = [%[4]q]
}

resource "netbox_tag" "test" {
  name = %[1]q
  slug = %[1]q
}
`+object.base+`
resource "%[5]s" "test" {
  `+object.attributes+`
  description = %[1]q
  %[7]s

  depends_on = [netbox_custom_field.env, netbox_custom_field.owner]
}

data "%[6]s" "test" {
  id         = %[5]s.test.id
  depends_on = [%[5]s.test]
}
`, name, cfEnv, cfOwner, object.objectType, resourceType, object.dataSource, tagsAndCustomFields)
			}
			const tags = "tags = [netbox_tag.test.slug]\n  "
			action := func(action plancheck.ResourceActionType) resource.ConfigPlanChecks {
				return resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, action)}}
			}

			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
				CheckDestroy:             testutil.CheckObjectsDestroyed(resourceType, object.path),
				Steps: []resource.TestStep{
					{
						Config: config(tags + "custom_fields = [" + field("env", "prod") + field("owner", "team-a") + "]"),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(address, "tags.#", "1"),
							resource.TestCheckTypeSetElemAttr(address, "tags.*", name),
							resource.TestCheckResourceAttr(address, "custom_fields.#", "2"),
							testutil.CheckCustomFieldValue(address, cfEnv, "text", "prod"),
							testutil.CheckCustomFieldValue(address, cfOwner, "text", "team-a"),
							resource.TestCheckResourceAttr(dataSource, "tags.#", "1"),
							testutil.CheckCustomFieldValue(dataSource, cfEnv, "text", "prod"),
							testutil.CheckCustomFieldValue(dataSource, cfOwner, "text", "team-a"),
						),
					},
					{
						ResourceName:       address,
						ImportState:        true,
						ImportStateKind:    resource.ImportBlockWithResourceIdentity,
						ExpectNonEmptyPlan: len(object.notImported) > 0,
						ImportPlanChecks:   resource.ImportPlanChecks{PreApply: []plancheck.PlanCheck{onlyChanges{address, object.notImported}}},
					},
					{
						// The configuration no longer owns the second field.
						Config:           config(tags + "custom_fields = [" + field("env", "staging") + "]"),
						ConfigPlanChecks: action(plancheck.ResourceActionUpdate),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(address, "tags.#", "1"),
							resource.TestCheckResourceAttr(address, "custom_fields.#", "1"),
							testutil.CheckCustomFieldValue(address, cfEnv, "text", "staging"),
							testutil.CheckCustomFieldValue(dataSource, cfEnv, "text", "staging"),
							testutil.CheckCustomFieldValue(dataSource, cfOwner, "text", "team-a"),
						),
					},
					{
						// A change of an owned field doesn't touch the other one either.
						Config:           config(tags + "custom_fields = [" + field("env", "test") + "]"),
						ConfigPlanChecks: action(plancheck.ResourceActionUpdate),
						Check: resource.ComposeTestCheckFunc(
							testutil.CheckCustomFieldValue(address, cfEnv, "text", "test"),
							testutil.CheckCustomFieldValue(dataSource, cfOwner, "text", "team-a"),
						),
					},
					{
						Config:           config("tags = []"),
						ConfigPlanChecks: action(plancheck.ResourceActionUpdate),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(address, "tags.#", "0"),
							resource.TestCheckResourceAttr(address, "custom_fields.#", "0"),
							resource.TestCheckResourceAttr(dataSource, "tags.#", "0"),
							testutil.CheckCustomFieldValue(dataSource, cfEnv, "text", "test"),
							testutil.CheckCustomFieldValue(dataSource, cfOwner, "text", "team-a"),
						),
					},
				},
			})
		})
	}
}

// onlyChanges checks that a plan changes no other attributes of a resource than
// those given.
type onlyChanges struct {
	address    string
	attributes []string
}

func (c onlyChanges) CheckPlan(_ context.Context, req plancheck.CheckPlanRequest, resp *plancheck.CheckPlanResponse) {
	for _, resourceChange := range req.Plan.ResourceChanges {
		if resourceChange.Address != c.address {
			continue
		}
		before, _ := resourceChange.Change.Before.(map[string]any)
		after, _ := resourceChange.Change.After.(map[string]any)
		if before == nil || after == nil {
			resp.Error = fmt.Errorf("the plan has no old and new values of %s: %v", c.address, resourceChange.Change.Actions)
			return
		}
		for name, value := range after {
			if !slices.Contains(c.attributes, name) && !reflect.DeepEqual(before[name], value) {
				resp.Error = fmt.Errorf("the plan changes %s of %s from %v to %v", name, c.address, before[name], value)
				return
			}
		}
		return
	}
	resp.Error = fmt.Errorf("%s is not in the plan", c.address)
}
