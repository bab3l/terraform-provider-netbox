package resources_acceptance_tests

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const (
	profileSchemaFormatted = `<<-EOT
{
  "type": "object",
  "required": [ "cores" ],
  "properties": {
    "speed": { "type": "number", "title": "Speed <GHz>" },
    "cores": { "type": "integer" }
  }
}
EOT`
	profileSchemaCompact = `jsonencode({ type = "object", properties = { cores = { type = "integer" }, speed = { title = "Speed <GHz>", type = "number" } }, required = ["cores"] })`
	profileSchemaChanged = `jsonencode({ properties = { cores = { type = "integer", minimum = 1 } } })`
)

// profileTypes are the kinds of profile. usedBy is a configuration with an
// object that has the attributes to test.
var profileTypes = map[string]struct {
	capability     netboxversion.Capability
	path           string
	identity       bool
	usedBy, usedIn string
}{
	"netbox_module_type_profile": {
		netboxversion.ModuleTypeProfiles, "dcim/module-type-profiles/", true, "netbox_module_type",
		"resource \"netbox_manufacturer\" \"test\" {\n  name = %[1]q\n  slug = %[1]q\n}\n\nresource \"netbox_module_type\" \"test\" {\n  manufacturer = netbox_manufacturer.test.id\n  model = %[1]q\n%[2]s}\n",
	},
	"netbox_config_context_profile": {
		netboxversion.ConfigContextProfiles, "extras/config-context-profiles/", false, "netbox_config_context",
		"resource \"netbox_config_context\" \"test\" {\n  name = %[1]q\n  data = jsonencode({ cores = 1 })\n%[2]s}\n",
	},
}

func profileConfig(resourceType, label, name, attributes string) string {
	return fmt.Sprintf("resource %q %q {\n  name = %q\n%s}\n\n", resourceType, label, name, attributes)
}

func profileCleanup(t *testing.T, name string) {
	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterObjectCleanup("extras/tags/", "slug", name)
	for _, profile := range profileTypes {
		if since := profile.capability.Since(); testutil.NetBoxAtLeast(t, since.Major, since.Minor) {
			for _, suffix := range []string{"", "-2"} {
				cleanup.RegisterObjectCleanup(profile.path, "name", name+suffix)
			}
		}
	}
	cleanup.RegisterObjectCleanup("dcim/manufacturers/", "slug", name)
	cleanup.RegisterObjectCleanup("dcim/module-types/", "model", name)
	cleanup.RegisterObjectCleanup("extras/config-contexts/", "name", name)
}

// profileFields compares JSON fields of an object in NetBox. A related object is
// compared by its name.
func profileFields(path *string, want map[string]any) resource.TestCheckFunc {
	return func(*terraform.State) error {
		_, got, err := netboxAPI("GET", *path, nil)
		if err != nil {
			return err
		}
		for field, value := range want {
			current := got[field]
			if related, ok := current.(map[string]any); ok && field == "profile" {
				current = related["name"]
			}
			if text, ok := value.(string); ok && json.Valid([]byte(text)) {
				if err := json.Unmarshal([]byte(text), &value); err != nil {
					return err
				}
			}
			if !reflect.DeepEqual(current, value) {
				return fmt.Errorf("NetBox has %s = %v, want %v", field, current, value)
			}
		}
		return nil
	}
}

func TestAccProfiles_full(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()
	for resourceType, profile := range profileTypes {
		t.Run(resourceType, func(t *testing.T) {
			testutil.SkipWithout(t, profile.capability)
			t.Parallel()
			address := resourceType + ".test"
			name := testutil.RandomSlug("tf-test-profile")
			profileCleanup(t, name)
			var path string
			tag := fmt.Sprintf("resource \"netbox_tag\" \"test\" {\n  name = %[1]q\n  slug = %[1]q\n}\n\n", name)
			config := func(name, attributes string) string {
				return tag + profileConfig(resourceType, "test", name, attributes)
			}
			other := "  description = \"Description\"\n  comments = \"Comments\"\n"
			tagged := resource.TestCheckNoResourceAttr(address, "tags")
			if resourceType != "netbox_config_context_profile" || testutil.NetBoxAtLeast(t, 4, 5) {
				other += "  tags = [netbox_tag.test.slug]\n"
				tagged = resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(address, "tags.#", "1"),
					resource.TestCheckTypeSetElemAttr(address, "tags.*", name),
				)
			}
			minimal, full := config(name, ""), config(name, "  schema = "+profileSchemaFormatted+"\n"+other)
			importBlock := func(config string, kind resource.ImportStateKind) resource.TestStep {
				return resource.TestStep{Config: config, ResourceName: address, ImportState: true, ImportStateKind: kind}
			}
			empty := resource.ComposeTestCheckFunc(
				resource.TestCheckNoResourceAttr(address, "schema"),
				resource.TestCheckNoResourceAttr(address, "description"),
				resource.TestCheckNoResourceAttr(address, "comments"),
				profileFields(&path, map[string]any{"schema": nil, "description": "", "comments": ""}),
			)
			steps := []resource.TestStep{
				{Config: minimal, Check: resource.ComposeTestCheckFunc(saveAPIPath(address, profile.path, &path), empty)},
				importBlock(minimal, resource.ImportBlockWithID),
				{
					Config: full, ConfigPlanChecks: expectAction(address, plancheck.ResourceActionUpdate),
					Check: resource.ComposeTestCheckFunc(
						resource.TestCheckResourceAttr(address, "description", "Description"),
						resource.TestCheckResourceAttr(address, "comments", "Comments"),
						tagged,
						profileFields(&path, map[string]any{
							"schema": `{"type":"object","required":["cores"],"properties":{"cores":{"type":"integer"},"speed":{"type":"number","title":"Speed <GHz>"}}}`,
						}),
					),
				},
				importBlock(full, resource.ImportBlockWithID),
				{
					Config:           config(name, "  schema = "+profileSchemaCompact+"\n"+other),
					ConfigPlanChecks: expectAction(address, plancheck.ResourceActionNoop),
				},
				{
					Config:           config(name+"-2", "  schema = "+profileSchemaChanged+"\n"+other),
					ConfigPlanChecks: expectAction(address, plancheck.ResourceActionUpdate),
					Check: resource.ComposeTestCheckFunc(
						resource.TestCheckResourceAttr(address, "name", name+"-2"),
						profileFields(&path, map[string]any{"schema": `{"properties":{"cores":{"type":"integer","minimum":1}}}`}),
					),
				},
				{
					// Changed in NetBox.
					PreConfig:        patchAPI(t, &path, map[string]any{"schema": map[string]any{"properties": map[string]any{"x": map[string]any{"type": "string"}}}}),
					Config:           config(name+"-2", "  schema = "+profileSchemaChanged+"\n"+other),
					ConfigPlanChecks: expectAction(address, plancheck.ResourceActionUpdate),
					Check:            profileFields(&path, map[string]any{"schema": `{"properties":{"cores":{"type":"integer","minimum":1}}}`}),
				},
				{Config: config(name, "  tags = []\n"), ConfigPlanChecks: expectAction(address, plancheck.ResourceActionUpdate), Check: empty},
			}
			if profile.identity {
				steps = slices.Insert(steps, 4, importBlock(full, resource.ImportBlockWithResourceIdentity))
			}
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
				CheckDestroy:             testutil.CheckObjectsDestroyed(resourceType, profile.path),
				Steps:                    steps,
			})
		})
	}
}

func TestAccProfiles_externalDeletion(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()
	for resourceType, profile := range profileTypes {
		t.Run(resourceType, func(t *testing.T) {
			testutil.SkipWithout(t, profile.capability)
			t.Parallel()
			name := testutil.RandomSlug("tf-test-profile-del")
			profileCleanup(t, name)
			testutil.RunExternalDeletionTest(t, testutil.ExternalDeletionTestConfig{
				ResourceName: resourceType,
				Config:       func() string { return profileConfig(resourceType, "test", name, "") },
				DeleteFunc:   func(_ context.Context, id string) error { return testutil.DeleteObject(profile.path, id) },
				CheckDestroy: testutil.CheckObjectsDestroyed(resourceType, profile.path),
			})
		})
	}
}

func TestAccProfiles_invalidConfig(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()
	for name, tt := range map[string]struct{ config, message string }{
		"schema is a list":           {profileConfig("netbox_module_type_profile", "test", "x", "  schema = jsonencode([])\n"), "must be a JSON object"},
		"schema isn't JSON":          {profileConfig("netbox_config_context_profile", "test", "x", "  schema = \"{\"\n"), "must be a JSON object"},
		"attributes without profile": {"resource \"netbox_module_type\" \"test\" {\n  manufacturer = 1\n  model = \"x\"\n  attributes = \"{}\"\n}\n", "Invalid Attribute Combination"},
		"attributes are null":        {"resource \"netbox_module_type\" \"test\" {\n  manufacturer = 1\n  model = \"x\"\n  profile = 1\n  attributes = jsonencode(null)\n}\n", "must be a JSON object"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
				Steps:                    []resource.TestStep{{Config: tt.config, PlanOnly: true, ExpectError: regexp.MustCompile(tt.message)}},
			})
		})
	}
}

func TestAccProfiles_unsupportedRelease(t *testing.T) {
	testutil.TestAccPreCheck(t)
	if testutil.NetBoxAtLeast(t, 4, 4) && !testutil.NetBoxAtLeast(t, 4, 5) {
		testutil.TestUnsupportedRelease(t, netboxversion.ConfigContextProfileTags, map[string]string{
			"tags": profileConfig("netbox_config_context_profile", "test", "tf-test-unsupported", "  tags = [\"x\"]\n"),
		})
	}
	for resourceType, profile := range profileTypes {
		if since := profile.capability.Since(); !testutil.NetBoxAtLeast(t, since.Major, since.Minor) {
			testutil.TestUnsupportedRelease(t, profile.capability, map[string]string{
				resourceType:   profileConfig(resourceType, "test", "tf-test-unsupported", ""),
				profile.usedBy: fmt.Sprintf(profile.usedIn, "tf-test-unsupported", "  profile = \"1\"\n"),
			})
		}
	}
}

// A profile can be assigned by ID or name, and removed. One that was assigned
// outside Terraform is kept.
func TestAccProfiles_assignment(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()
	for resourceType, profile := range profileTypes {
		t.Run(profile.usedBy, func(t *testing.T) {
			testutil.SkipWithout(t, profile.capability)
			t.Parallel()
			address := profile.usedBy + ".test"
			objects := "dcim/module-types/"
			if profile.usedBy == "netbox_config_context" {
				objects = "extras/config-contexts/"
			}
			name := testutil.RandomSlug("tf-test-profile-use")
			profileCleanup(t, name)
			outside := createInNetBox(t, profile.path, map[string]any{"name": name + "-outside"})
			var path string
			profiles := profileConfig(resourceType, "a", name, "") + profileConfig(resourceType, "b", name+"-2", "")
			config := func(attributes string) string { return profiles + fmt.Sprintf(profile.usedIn, name, attributes) }
			has := func(want any) resource.TestCheckFunc { return profileFields(&path, map[string]any{"profile": want}) }
			update := expectAction(address, plancheck.ResourceActionUpdate)
			byID := config("  profile = " + resourceType + ".a.id\n")

			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{
					{
						Config: config(""),
						Check: resource.ComposeTestCheckFunc(saveAPIPath(address, objects, &path), has(nil),
							resource.TestCheckNoResourceAttr(address, "profile")),
					},
					{
						PreConfig:        patchAPI(t, &path, map[string]any{"profile": outside}),
						Config:           config(""),
						ConfigPlanChecks: expectAction(address, plancheck.ResourceActionNoop),
					},
					{Config: config("  description = \"changed\"\n"), ConfigPlanChecks: update, Check: has(name + "-outside")},
					{Config: byID, ConfigPlanChecks: update, Check: resource.ComposeTestCheckFunc(has(name), resource.TestCheckResourceAttrPair(address, "profile", resourceType+".a", "id"))},
					{Config: byID, ResourceName: address, ImportState: true, ImportStateKind: resource.ImportBlockWithID},
					{
						Config:           config("  profile = " + resourceType + ".b.name\n"),
						ConfigPlanChecks: update,
						Check:            resource.ComposeTestCheckFunc(has(name+"-2"), resource.TestCheckResourceAttr(address, "profile", name+"-2")),
					},
					{Config: config(""), ConfigPlanChecks: update, Check: resource.ComposeTestCheckFunc(has(nil), resource.TestCheckNoResourceAttr(address, "profile"))},
				},
			})
		})
	}
}

func TestAccModuleTypeResource_attributes(t *testing.T) {
	testutil.TestAccPreCheck(t)
	testutil.SkipWithout(t, netboxversion.ModuleTypeProfiles)
	t.Parallel()

	const address = "netbox_module_type.test"
	name := testutil.RandomSlug("tf-test-attributes")
	profileCleanup(t, name)
	var path string
	profiles := profileConfig("netbox_module_type_profile", "strict", name, "  schema = "+profileSchemaCompact+"\n") +
		profileConfig("netbox_module_type_profile", "other", name+"-2",
			"  schema = jsonencode({ type = \"object\", properties = { ports = { type = \"integer\" } }, additionalProperties = false })\n")
	config := func(profile, attributes, more string) string {
		if attributes != "" {
			more += "  attributes = " + attributes + "\n"
		}
		if profile != "" {
			more += "  profile = netbox_module_type_profile." + profile + ".id\n"
		}
		return profiles + fmt.Sprintf(profileTypes["netbox_module_type_profile"].usedIn, name, more)
	}
	has := func(profile, attributes any) resource.TestCheckFunc {
		return profileFields(&path, map[string]any{"profile": profile, "attributes": attributes})
	}
	update := expectAction(address, plancheck.ResourceActionUpdate)
	both := config("strict", "jsonencode({ cores = 8, speed = 2.5 })", "")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config("strict", `jsonencode({ cores = "many" })`, ""), ExpectError: regexp.MustCompile(`is\s+not\s+of\s+type\s+'integer'`)},
			{Config: both, Check: resource.ComposeTestCheckFunc(saveAPIPath(address, "dcim/module-types/", &path), has(name, `{"cores":8,"speed":2.5}`))},
			{Config: both, ResourceName: address, ImportState: true, ImportStateKind: resource.ImportBlockWithID},
			{Config: both, ResourceName: address, ImportState: true, ImportStateKind: resource.ImportBlockWithResourceIdentity},
			{
				Config:           config("strict", "<<-EOT\n{ \"speed\": 2.5,\n  \"cores\": 8 }\nEOT", ""),
				ConfigPlanChecks: expectAction(address, plancheck.ResourceActionNoop),
			},
			// NetBox refuses this after the provider cleared the old values.
			{Config: config("strict", "jsonencode({ speed = 3 })", ""), ExpectError: regexp.MustCompile(`'cores'\s+is\s+a\s+required\s+property`)},
			{Config: both, ConfigPlanChecks: expectAction(address, plancheck.ResourceActionNoop), Check: has(name, `{"cores":8,"speed":2.5}`)},
			// NetBox only adds the attributes it is sent to those it has.
			{Config: config("strict", "jsonencode({ cores = 4 })", ""), ConfigPlanChecks: update, Check: has(name, `{"cores":4}`)},
			{Config: config("other", "jsonencode({ ports = 2 })", ""), ConfigPlanChecks: update, Check: has(name+"-2", `{"ports":2}`)},
			{
				Config: config("other", "", ""), ConfigPlanChecks: update,
				Check: resource.ComposeTestCheckFunc(has(name+"-2", `{}`), resource.TestCheckNoResourceAttr(address, "attributes")),
			},
			{
				// Set outside Terraform: kept, until the profile is removed.
				PreConfig:        patchAPI(t, &path, map[string]any{"attributes": map[string]any{"ports": 5}}),
				Config:           config("other", "", ""),
				ConfigPlanChecks: expectAction(address, plancheck.ResourceActionNoop),
			},
			{Config: config("other", "", "  description = \"changed\"\n"), ConfigPlanChecks: update, Check: has(name+"-2", `{"ports":5}`)},
			{
				Config: config("", "", ""), ConfigPlanChecks: update,
				Check: resource.ComposeTestCheckFunc(has(nil, nil),
					resource.TestCheckNoResourceAttr(address, "profile"), resource.TestCheckNoResourceAttr(address, "attributes")),
			},
			// A schema for an object rejects null, which NetBox has here.
			{Config: config("other", "", ""), ConfigPlanChecks: update, Check: has(name+"-2", `{}`)},
			{Config: config("other", `"{}"`, ""), Check: resource.TestCheckResourceAttr(address, "attributes", "{}")},
		},
	})
}

func TestAccConfigContextResource_profileSchema(t *testing.T) {
	testutil.TestAccPreCheck(t)
	testutil.SkipWithout(t, netboxversion.ConfigContextProfiles)
	t.Parallel()

	name := testutil.RandomSlug("tf-test-profile-data")
	profileCleanup(t, name)
	config := func(data string) string {
		return profileConfig("netbox_config_context_profile", "test", name, "  schema = "+profileSchemaCompact+"\n") +
			fmt.Sprintf("resource \"netbox_config_context\" \"test\" {\n  name = %q\n  profile = netbox_config_context_profile.test.id\n  data = jsonencode(%s)\n}\n", name, data)
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config("{ speed = 1 }"), ExpectError: regexp.MustCompile(`'cores'\s+is\s+a\s+required\s+property`)},
			{Config: config("{ cores = 1 }"), Check: resource.TestCheckResourceAttrPair("netbox_config_context.test", "profile", "netbox_config_context_profile.test", "id")},
		},
	})
}
