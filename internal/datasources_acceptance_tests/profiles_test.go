package datasources_acceptance_tests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// profileDataSources are the kinds of profile, each with a configuration of an
// object that uses the profile called test.
var profileDataSources = map[string]struct {
	capability    netboxversion.Capability
	path, usedBy  string
	usedByObjects string
	config        string
}{
	"netbox_module_type_profile": {
		netboxversion.ModuleTypeProfiles, "dcim/module-type-profiles/", "netbox_module_type", "dcim/module-types/",
		"resource \"netbox_manufacturer\" \"test\" {\n  name = %[1]q\n  slug = %[1]q\n}\n\nresource \"netbox_module_type\" \"test\" {\n  manufacturer = netbox_manufacturer.test.id\n  model = %[1]q\n  profile = netbox_module_type_profile.test.id\n  attributes = jsonencode({ cores = 8 })\n}\n",
	},
	"netbox_config_context_profile": {
		netboxversion.ConfigContextProfiles, "extras/config-context-profiles/", "netbox_config_context", "extras/config-contexts/",
		"resource \"netbox_config_context\" \"test\" {\n  name = %[1]q\n  profile = netbox_config_context_profile.test.id\n  data = jsonencode({ cores = 8 })\n}\n",
	},
}

func TestAccProfileDataSources(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()
	for typeName, tt := range profileDataSources {
		t.Run(typeName, func(t *testing.T) {
			testutil.SkipWithout(t, tt.capability)
			t.Parallel()
			name := testutil.RandomSlug("tf-test-profile-ds")
			cleanup := testutil.NewCleanupResource(t)
			cleanup.RegisterObjectCleanup("extras/tags/", "slug", name)
			cleanup.RegisterObjectCleanup("dcim/manufacturers/", "slug", name)
			cleanup.RegisterObjectCleanup(tt.path, "name", name)
			field := "name"
			if tt.usedBy == "netbox_module_type" {
				field = "model"
			}
			cleanup.RegisterObjectCleanup(tt.usedByObjects, field, name)

			// NetBox 4.4 doesn't save the tags of config context profiles.
			tags, tagCount := "tags = [netbox_tag.test.slug]", "1"
			if typeName == "netbox_config_context_profile" && !testutil.NetBoxAtLeast(t, 4, 5) {
				tags, tagCount = "", "0"
			}
			config := fmt.Sprintf(`
resource "netbox_tag" "test" {
  name = %[1]q
  slug = %[1]q
}

resource %[2]q "test" {
  name        = %[1]q
  schema      = jsonencode({ properties = { cores = { type = "integer" } } })
  description = "Description"
  comments    = "Comments"
  %[4]s
}

data %[2]q "by_id" {
  id = %[2]s.test.id
}

data %[2]q "by_name" {
  name = %[2]s.test.name
}

data %[3]q "test" {
  id = %[3]s.test.id
}
`, name, typeName, tt.usedBy, tags) + fmt.Sprintf(tt.config, name)

			var checks []resource.TestCheckFunc
			for _, address := range []string{"data." + typeName + ".by_id", "data." + typeName + ".by_name"} {
				checks = append(checks,
					resource.TestCheckResourceAttrPair(address, "id", typeName+".test", "id"),
					resource.TestCheckResourceAttr(address, "name", name),
					resource.TestCheckResourceAttr(address, "display_name", name),
					resource.TestCheckResourceAttr(address, "schema", `{"properties":{"cores":{"type":"integer"}}}`),
					resource.TestCheckResourceAttr(address, "description", "Description"),
					resource.TestCheckResourceAttr(address, "comments", "Comments"),
					resource.TestCheckResourceAttr(address, "tags.#", tagCount),
				)
				if tags != "" {
					checks = append(checks, resource.TestCheckResourceAttr(address, "tags.0", name))
				}
			}
			user := "data." + tt.usedBy + ".test"
			checks = append(checks,
				resource.TestCheckResourceAttr(user, "profile", name),
				resource.TestCheckResourceAttrPair(user, "profile_id", typeName+".test", "id"),
			)
			if tt.usedBy == "netbox_module_type" {
				checks = append(checks, resource.TestCheckResourceAttr(user, "attributes", `{"cores":8}`))
			}
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{
					{Config: config, Check: resource.ComposeTestCheckFunc(checks...)},
					{Config: fmt.Sprintf("data %q \"missing\" {\n  name = \"%s-missing\"\n}\n", typeName, name), ExpectError: regexp.MustCompile("profile not found")},
				},
			})
		})
	}
}

func TestAccProfileDataSources_unsupportedRelease(t *testing.T) {
	testutil.TestAccPreCheck(t)
	for typeName, tt := range profileDataSources {
		if since := tt.capability.Since(); !testutil.NetBoxAtLeast(t, since.Major, since.Minor) {
			testutil.TestUnsupportedRelease(t, tt.capability, map[string]string{
				typeName: fmt.Sprintf("data %q \"test\" {\n  name = \"x\"\n}\n", typeName),
			})
		}
	}
}
