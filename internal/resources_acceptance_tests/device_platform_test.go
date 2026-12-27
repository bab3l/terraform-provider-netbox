package resources_acceptance_tests

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// platformTest has a device whose type has a default platform, which NetBox
// gives to a new device without one.
type platformTest struct {
	t      *testing.T
	name   string
	device string
	// platforms are the IDs of the default platform and the other one.
	platforms map[string]int64
}

func newPlatformTest(t *testing.T) *platformTest {
	return &platformTest{t: t, name: testutil.RandomSlug("tf-test-platform"), platforms: map[string]int64{}}
}

const (
	withOtherPlatform = "  platform = netbox_platform.other.id\n"
	defaultPlatform   = "  default_platform = netbox_platform.default.id\n"
)

func (p *platformTest) config(typeAttributes, deviceAttributes string) string {
	return fmt.Sprintf(`
resource "netbox_manufacturer" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_platform" "default" {
  name = "%[1]s-default"
  slug = "%[1]s-default"
}

resource "netbox_platform" "other" {
  name = "%[1]s-other"
  slug = "%[1]s-other"
}

resource "netbox_device_type" "test" {
  manufacturer = netbox_manufacturer.test.id
  model        = %[1]q
  slug         = %[1]q
%[2]s}

resource "netbox_device_role" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_site" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_device" "test" {
  name        = %[1]q
  device_type = netbox_device_type.test.id
  role        = netbox_device_role.test.id
  site        = netbox_site.test.id
%[3]s}
`, p.name, typeAttributes, deviceAttributes)
}

// step applies a configuration, expects the action in the plan, and compares the
// platform in NetBox and in the state with want: "default", "other" or "".
func (p *platformTest) step(typeAttributes, deviceAttributes string, action plancheck.ResourceActionType, want string) resource.TestStep {
	return resource.TestStep{
		Config:                   p.config(typeAttributes, deviceAttributes),
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		ConfigPlanChecks:         expectAction("netbox_device.test", action),
		Check: func(s *terraform.State) error {
			for _, name := range []string{"default", "other"} {
				id, err := refStateID(s, "netbox_platform."+name)
				if err != nil {
					return err
				}
				p.platforms[name] = id
			}
			if err := saveAPIPath("netbox_device.test", "dcim/devices/", &p.device)(s); err != nil {
				return err
			}
			_, device, err := netboxAPI(http.MethodGet, p.device, nil)
			if err != nil {
				return err
			}
			got := ""
			if platform, ok := device["platform"].(map[string]any); ok {
				got = fmt.Sprint(platform["id"])
			}
			if want == "" {
				if got != "" {
					return fmt.Errorf("NetBox has the platform %s, want none", got)
				}
				return resource.TestCheckNoResourceAttr("netbox_device.test", "platform")(s)
			}
			if id := fmt.Sprint(p.platforms[want]); got != id {
				return fmt.Errorf("NetBox has the platform %q, want %s", got, id)
			}
			return resource.TestCheckResourceAttrPair("netbox_device.test", "platform", "netbox_platform."+want, "id")(s)
		},
	}
}

// changed sets the platform outside Terraform before the step.
func (p *platformTest) changed(platform string, step resource.TestStep) resource.TestStep {
	step.PreConfig = func() {
		if _, _, err := netboxAPI(http.MethodPatch, p.device, map[string]any{"platform": p.platforms[platform]}); err != nil {
			p.t.Fatal(err)
		}
	}
	return step
}

func TestAccDeviceResource_platform(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()

	const (
		create = plancheck.ResourceActionCreate
		noop   = plancheck.ResourceActionNoop
		update = plancheck.ResourceActionUpdate
	)
	for name, steps := range map[string]func(p *platformTest) []resource.TestStep{
		"from the device type": func(p *platformTest) []resource.TestStep {
			return []resource.TestStep{
				p.step(defaultPlatform, "", create, "default"),
				p.step(defaultPlatform, withChange, update, "default"),
				p.changed("other", p.step(defaultPlatform, withChange, noop, "other")),
				// Configuring it takes it over.
				p.step(defaultPlatform, withOtherPlatform, update, "other"),
				p.step(defaultPlatform, "", update, ""),
				p.changed("other", p.step(defaultPlatform, "", update, "")),
			}
		},
		"configured": func(p *platformTest) []resource.TestStep {
			return []resource.TestStep{
				p.step(defaultPlatform, withOtherPlatform, create, "other"),
				p.step(defaultPlatform, "", update, ""),
				p.step(defaultPlatform, withChange, update, ""),
			}
		},
		"none": func(p *platformTest) []resource.TestStep {
			return []resource.TestStep{
				p.step("", "", create, ""),
				p.changed("other", p.step("", "", update, "")),
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			resource.Test(t, resource.TestCase{Steps: steps(newPlatformTest(t))})
		})
	}
}

// v0.2.0 removes a platform that isn't configured, whoever set it. It isn't
// parallel because it sets an environment variable.
func TestAccDeviceResource_platformUpgrade(t *testing.T) {
	testutil.TestAccPreCheck(t)
	// The state has to belong to the same provider before and after the upgrade.
	t.Setenv("TF_ACC_PROVIDER_NAMESPACE", "bab3l")

	const (
		create   = plancheck.ResourceActionCreate
		noop     = plancheck.ResourceActionNoop
		update   = plancheck.ResourceActionUpdate
		provider = "terraform {\n  required_providers {\n    netbox = {\n      source = \"bab3l/netbox\"\n%s    }\n  }\n}\n"
	)
	old := func(step resource.TestStep) resource.TestStep {
		step.Config = fmt.Sprintf(provider, "      version = \"0.2.0\"\n") + step.Config
		step.ProtoV6ProviderFactories = nil
		step.ExternalProviders = map[string]resource.ExternalProvider{"netbox": {Source: "bab3l/netbox", VersionConstraint: "0.2.0"}}
		return step
	}
	upgraded := func(step resource.TestStep) resource.TestStep {
		step.Config = fmt.Sprintf(provider, "") + step.Config
		return step
	}
	for name, steps := range map[string]func(p *platformTest) []resource.TestStep{
		"never configured": func(p *platformTest) []resource.TestStep {
			return []resource.TestStep{
				old(p.step("", "", create, "")),
				old(p.changed("other", p.step("", "", update, ""))),
				upgraded(p.step("", "", noop, "")),
				upgraded(p.changed("other", p.step("", "", update, ""))),
			}
		},
		"removed": func(p *platformTest) []resource.TestStep {
			return []resource.TestStep{
				old(p.step("", withOtherPlatform, create, "other")),
				upgraded(p.step("", "", update, "")),
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{Steps: steps(newPlatformTest(t))})
		})
	}
}
