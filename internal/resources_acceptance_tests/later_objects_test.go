package resources_acceptance_tests

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// laterObjects are objects that a later NetBox release added, with a name,
// description, comments and tags, and the attributes that only some of them have.
var laterObjects = map[string]struct {
	capability netboxversion.Capability
	path       string
	slug       bool
	// attributes have a first and a second value, as expressions. They may refer
	// to the objects in laterObjectsSupport.
	attributes map[string][2]string
}{
	"netbox_rack_group":   {capability: netboxversion.RackGroups, path: "dcim/rack-groups/", slug: true},
	"netbox_cable_bundle": {capability: netboxversion.CableBundles, path: "dcim/cable-bundles/"},
	"netbox_module_bay_type": {
		capability: netboxversion.ModuleBayTypes, path: "dcim/module-bay-types/", slug: true,
		attributes: map[string][2]string{
			"manufacturer": {"netbox_manufacturer.test.id", "netbox_manufacturer.other.slug"},
			"color":        {`"aa1409"`, `"00ff00"`},
		},
	},
	"netbox_virtual_machine_type": {
		capability: netboxversion.VirtualMachineTypes, path: "virtualization/virtual-machine-types/", slug: true,
		attributes: map[string][2]string{
			"default_platform": {"netbox_platform.test.id", "netbox_platform.other.slug"},
			"default_vcpus":    {"1.5", "4"},
			"default_memory":   {"2048", "0"},
		},
	},
}

const laterObjectsSupport = `
resource "netbox_tag" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_manufacturer" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_manufacturer" "other" {
  name = "%[1]s-other"
  slug = "%[1]s-other"
}

resource "netbox_platform" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_platform" "other" {
  name = "%[1]s-other"
  slug = "%[1]s-other"
}
`

// laterObjectConfig returns a resource with the attributes' first or second
// value, or without them if the index is negative.
func laterObjectConfig(resourceType, name string, index int) string {
	object := laterObjects[resourceType]
	config := fmt.Sprintf("resource %q \"test\" {\n  name = %q\n", resourceType, name)
	if object.slug {
		config += fmt.Sprintf("  slug = %q\n", name)
	}
	if index >= 0 {
		for _, attribute := range slices.Sorted(maps.Keys(object.attributes)) {
			config += fmt.Sprintf("  %s = %s\n", attribute, object.attributes[attribute][index])
		}
		config += fmt.Sprintf("  description = \"Description %[1]d\"\n  comments = \"Comments %[1]d\"\n  tags = [netbox_tag.test.slug]\n", index)
	}
	return config + "}\n"
}

func laterObjectCleanup(t *testing.T, name string) {
	cleanup := testutil.NewCleanupResource(t)
	for _, suffix := range []string{"", "-other", "-2"} {
		for _, path := range []string{"extras/tags/", "dcim/manufacturers/", "dcim/platforms/"} {
			cleanup.RegisterObjectCleanup(path, "name", name+suffix)
		}
		for _, object := range laterObjects {
			if since := object.capability.Since(); testutil.NetBoxAtLeast(t, since.Major, since.Minor) {
				cleanup.RegisterObjectCleanup(object.path, "name", name+suffix)
			}
		}
	}
}

func TestAccLaterObjects_full(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()
	for resourceType, object := range laterObjects {
		t.Run(resourceType, func(t *testing.T) {
			testutil.SkipWithout(t, object.capability)
			t.Parallel()
			address := resourceType + ".test"
			name := testutil.RandomSlug("tf-test-later-obj")
			owner := createInNetBox(t, "users/owners/", map[string]any{"name": name, "group": nil})
			laterObjectCleanup(t, name)
			var path string
			support := fmt.Sprintf(laterObjectsSupport, name)

			check := func(name string, index int) resource.TestCheckFunc {
				checks := []resource.TestCheckFunc{
					resource.TestCheckResourceAttrSet(address, "id"),
					resource.TestCheckResourceAttr(address, "name", name),
				}
				if object.slug {
					checks = append(checks, resource.TestCheckResourceAttr(address, "slug", name))
				}
				fields := []string{"description", "comments"}
				for _, attribute := range slices.Concat(fields, slices.Collect(maps.Keys(object.attributes))) {
					if index < 0 {
						checks = append(checks, resource.TestCheckNoResourceAttr(address, attribute))
					} else {
						checks = append(checks, resource.TestCheckResourceAttrSet(address, attribute))
					}
				}
				if index < 0 {
					empty := map[string]any{"description": "", "comments": ""}
					for attribute := range object.attributes {
						empty[attribute] = nil
					}
					if _, ok := empty["color"]; ok {
						empty["color"] = ""
					}
					return resource.ComposeTestCheckFunc(append(checks,
						resource.TestCheckNoResourceAttr(address, "tags"),
						saveAPIPath(address, object.path, &path), apiFields(&path, empty))...)
				}
				return resource.ComposeTestCheckFunc(append(checks,
					resource.TestCheckResourceAttr(address, "description", fmt.Sprintf("Description %d", index)),
					resource.TestCheckResourceAttr(address, "comments", fmt.Sprintf("Comments %d", index)),
					resource.TestCheckResourceAttr(address, "tags.#", "1"))...)
			}
			importBlock := func(config string, kind resource.ImportStateKind) resource.TestStep {
				return resource.TestStep{Config: config, ResourceName: address, ImportState: true, ImportStateKind: kind}
			}
			// An object keeps a tag that is removed from the configuration, and
			// NetBox can fail to delete it at the same time as the tag.
			config := func(name string, index int) string {
				return support + strings.TrimSuffix(laterObjectConfig(resourceType, name, index), "}\n") + "  depends_on = [netbox_tag.test]\n}\n"
			}
			minimal := config(name, -1)
			first := config(name, 0)

			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { testutil.TestAccPreCheck(t) },
				ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
				CheckDestroy:             testutil.CheckObjectsDestroyed(resourceType, object.path),
				Steps: []resource.TestStep{
					{Config: minimal, Check: resource.ComposeTestCheckFunc(check(name, -1), saveAPIPath(address, object.path, &path))},
					importBlock(minimal, resource.ImportBlockWithID),
					{Config: first, ConfigPlanChecks: expectAction(address, plancheck.ResourceActionUpdate), Check: check(name, 0)},
					importBlock(first, resource.ImportBlockWithID),
					importBlock(first, resource.ImportBlockWithResourceIdentity),
					{
						Config:           config(name+"-2", 1),
						ConfigPlanChecks: expectAction(address, plancheck.ResourceActionUpdate),
						// The provider has no attribute for the owner, and must keep it.
						PreConfig: patchAPI(t, &path, map[string]any{"owner": owner}),
						Check: resource.ComposeTestCheckFunc(check(name+"-2", 1), func(*terraform.State) error {
							_, got, err := netboxAPI("GET", path, nil)
							if err != nil {
								return err
							}
							if field, current, ok := sameFields(got, map[string]any{"owner": owner}); !ok {
								return fmt.Errorf("%s = %v, want %v", field, current, owner)
							}
							return nil
						}),
					},
					{Config: minimal, ConfigPlanChecks: expectAction(address, plancheck.ResourceActionUpdate), Check: check(name, -1)},
				},
			})
		})
	}
}

func TestAccLaterObjects_externalDeletion(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()
	for resourceType, object := range laterObjects {
		t.Run(resourceType, func(t *testing.T) {
			testutil.SkipWithout(t, object.capability)
			t.Parallel()
			name := testutil.RandomSlug("tf-test-later-del")
			laterObjectCleanup(t, name)
			testutil.RunExternalDeletionTest(t, testutil.ExternalDeletionTestConfig{
				ResourceName: resourceType,
				Config:       func() string { return laterObjectConfig(resourceType, name, -1) },
				DeleteFunc:   func(_ context.Context, id string) error { return testutil.DeleteObject(object.path, id) },
				CheckDestroy: testutil.CheckObjectsDestroyed(resourceType, object.path),
			})
		})
	}
}

func TestAccLaterObjects_unsupportedRelease(t *testing.T) {
	testutil.TestAccPreCheck(t)
	for resourceType, object := range laterObjects {
		if since := object.capability.Since(); !testutil.NetBoxAtLeast(t, since.Major, since.Minor) {
			testutil.TestUnsupportedRelease(t, object.capability, map[string]string{
				resourceType: laterObjectConfig(resourceType, "tf-test-unsupported", -1),
			})
		}
	}
}
