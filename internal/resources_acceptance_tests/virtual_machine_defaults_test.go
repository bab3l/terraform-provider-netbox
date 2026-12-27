package resources_acceptance_tests

import (
	"fmt"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// vmDefaultsTest has a virtual machine and two types with defaults, which NetBox
// gives to a new virtual machine that leaves them out.
type vmDefaultsTest struct {
	t    *testing.T
	name string
	path string
	// platforms are the IDs of the types' platforms.
	platforms map[string]int64
}

// vmHardware is what a type decides: the name of the platform resource, or ""
// for none, and the vCPUs and memory, or 0 for none.
type vmHardware struct {
	platform string
	vcpus    float64
	memory   int
}

var (
	vmDefaultsSmall = vmHardware{"small", 1.5, 2048}
	vmDefaultsNone  = vmHardware{}
)

const (
	vmTypeSmall = "  virtual_machine_type = netbox_virtual_machine_type.small.id\n"
	vmTypeLarge = "  virtual_machine_type = netbox_virtual_machine_type.large.slug\n"
	vmTypeEmpty = "  virtual_machine_type = netbox_virtual_machine_type.empty.id\n"
	vmOwnValues = "  platform = netbox_platform.large.id\n  vcpus = 2\n  memory = 512\n"
)

func (v *vmDefaultsTest) config(attributes string) string {
	return fmt.Sprintf(`
resource "netbox_platform" "small" {
  name = "%[1]s-small"
  slug = "%[1]s-small"
}

resource "netbox_platform" "large" {
  name = "%[1]s-large"
  slug = "%[1]s-large"
}

resource "netbox_virtual_machine_type" "small" {
  name             = "%[1]s-small"
  slug             = "%[1]s-small"
  default_platform = netbox_platform.small.id
  default_vcpus    = 1.5
  default_memory   = 2048
}

resource "netbox_virtual_machine_type" "large" {
  name             = "%[1]s-large"
  slug             = "%[1]s-large"
  default_platform = netbox_platform.large.id
  default_vcpus    = 16
  default_memory   = 65536
}

resource "netbox_virtual_machine_type" "empty" {
  name = "%[1]s-empty"
  slug = "%[1]s-empty"
}

resource "netbox_site" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_virtual_machine" "test" {
  name = %[1]q
  site = netbox_site.test.id
%[2]s}
`, v.name, attributes)
}

// step applies a configuration, expects the action in the plan, and compares the
// values in NetBox and in the state with want.
func (v *vmDefaultsTest) step(attributes string, action plancheck.ResourceActionType, want vmHardware) resource.TestStep {
	const address = "netbox_virtual_machine.test"
	return resource.TestStep{
		Config:           v.config(attributes),
		ConfigPlanChecks: expectAction(address, action),
		Check: func(s *terraform.State) error {
			for _, name := range []string{"small", "large"} {
				id, err := refStateID(s, "netbox_platform."+name)
				if err != nil {
					return err
				}
				v.platforms[name] = id
			}
			if err := saveAPIPath(address, "virtualization/virtual-machines/", &v.path)(s); err != nil {
				return err
			}
			_, vm, err := netboxAPI("GET", v.path, nil)
			if err != nil {
				return err
			}
			got := map[string]any{"platform": nil, "vcpus": vm["vcpus"], "memory": vm["memory"]}
			if platform, ok := vm["platform"].(map[string]any); ok {
				got["platform"] = platform["id"]
			}
			expected := map[string]any{"platform": nil, "vcpus": nil, "memory": nil}
			if want.platform != "" {
				expected["platform"] = v.platforms[want.platform]
			}
			if want.vcpus != 0 {
				expected["vcpus"] = want.vcpus
			}
			if want.memory != 0 {
				expected["memory"] = want.memory
			}
			for attribute, value := range expected {
				if fmt.Sprint(got[attribute]) != fmt.Sprint(value) {
					return fmt.Errorf("NetBox has %s = %v, want %v", attribute, got[attribute], value)
				}
				check := resource.TestCheckResourceAttr(address, attribute, fmt.Sprint(value))
				if value == nil {
					check = resource.TestCheckNoResourceAttr(address, attribute)
				}
				if err := check(s); err != nil {
					return err
				}
			}
			return nil
		},
	}
}

// changed sets fields outside Terraform before the step.
func (v *vmDefaultsTest) changed(fields map[string]any, step resource.TestStep) resource.TestStep {
	step.PreConfig = patchAPI(v.t, &v.path, fields)
	return step
}

func TestAccVirtualMachineResource_typeDefaults(t *testing.T) {
	testutil.SkipWithout(t, netboxversion.VirtualMachineTypes)
	t.Parallel()

	const (
		create = plancheck.ResourceActionCreate
		noop   = plancheck.ResourceActionNoop
		update = plancheck.ResourceActionUpdate
	)
	own := vmHardware{"large", 2, 512}
	for name, steps := range map[string]func(v *vmDefaultsTest) []resource.TestStep{
		"inherited": func(v *vmDefaultsTest) []resource.TestStep {
			return []resource.TestStep{
				v.step(vmTypeSmall, create, vmDefaultsSmall),
				v.step(vmTypeSmall, noop, vmDefaultsSmall),
				v.step(vmTypeSmall+withChange, update, vmDefaultsSmall),
				// NetBox applies the defaults only to a new virtual machine.
				v.step(vmTypeLarge+withChange, update, vmDefaultsSmall),
				v.step(withChange, update, vmDefaultsSmall),
				v.changed(map[string]any{"memory": 4096}, v.step(withChange, noop, vmHardware{"small", 1.5, 4096})),
				// Configuring them takes them over.
				v.step(vmTypeSmall+vmOwnValues, update, own),
				v.step(vmTypeSmall, update, vmDefaultsNone),
				v.step(vmTypeSmall, noop, vmDefaultsNone),
				v.changed(map[string]any{"memory": 4096}, v.step(vmTypeSmall, update, vmDefaultsNone)),
			}
		},
		"configured": func(v *vmDefaultsTest) []resource.TestStep {
			return []resource.TestStep{
				v.step(vmTypeSmall+vmOwnValues, create, own),
				v.step(vmTypeSmall, update, vmDefaultsNone),
			}
		},
		"some configured": func(v *vmDefaultsTest) []resource.TestStep {
			return []resource.TestStep{
				v.step(vmTypeSmall+"  memory = 512\n", create, vmHardware{"small", 1.5, 512}),
				v.step(vmTypeSmall+withChange, update, vmHardware{"small", 1.5, 0}),
			}
		},
		"type without defaults": func(v *vmDefaultsTest) []resource.TestStep {
			return []resource.TestStep{
				v.step(vmTypeEmpty, create, vmDefaultsNone),
				v.changed(map[string]any{"vcpus": 3}, v.step(vmTypeEmpty, update, vmDefaultsNone)),
			}
		},
		"type added later": func(v *vmDefaultsTest) []resource.TestStep {
			return []resource.TestStep{
				v.step("", create, vmDefaultsNone),
				v.step(vmTypeSmall, update, vmDefaultsNone),
				v.step(vmTypeSmall, noop, vmDefaultsNone),
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
				Steps:                    steps(&vmDefaultsTest{t: t, name: testutil.RandomSlug("tf-test-vm-defaults"), platforms: map[string]int64{}}),
			})
		})
	}
}

// Virtual machines that v0.2.0 manages have no type that Terraform knows about.
// What isn't configured is removed from them, as before. It isn't parallel
// because it sets an environment variable.
func TestAccVirtualMachineResource_hardwareUpgrade(t *testing.T) {
	testutil.TestAccPreCheck(t)
	// The state has to belong to the same provider before and after the upgrade.
	t.Setenv("TF_ACC_PROVIDER_NAMESPACE", "bab3l")

	const (
		address    = "netbox_virtual_machine.test"
		provider   = "terraform {\n  required_providers {\n    netbox = {\n      source = \"bab3l/netbox\"\n%s    }\n  }\n}\n"
		noop       = plancheck.ResourceActionNoop
		update     = plancheck.ResourceActionUpdate
		configured = "  platform = netbox_platform.test.id\n  vcpus = 2\n  memory = 512\n"
	)
	for name, tt := range map[string]struct {
		attributes string
		outside    map[string]any
	}{
		"configured":     {attributes: configured},
		"not configured": {outside: map[string]any{"vcpus": 3, "memory": 4096}},
	} {
		t.Run(name, func(t *testing.T) {
			vm := testutil.RandomSlug("tf-test-vm-upgrade")
			var path string
			config := func(source, attributes string) string {
				return fmt.Sprintf(provider, source) + fmt.Sprintf("resource \"netbox_platform\" \"test\" {\n  name = %[1]q\n  slug = %[1]q\n}\n\nresource \"netbox_site\" \"test\" {\n  name = %[1]q\n  slug = %[1]q\n}\n\n"+
					"resource \"netbox_virtual_machine\" \"test\" {\n  name = %[1]q\n  site = netbox_site.test.id\n%[2]s}\n", vm, attributes)
			}
			removed := resource.TestStep{
				Config: config("", ""), ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
				ConfigPlanChecks: expectAction(address, update),
				Check:            apiFields(&path, map[string]any{"platform": nil, "vcpus": nil, "memory": nil}),
			}
			if tt.outside != nil {
				removed.PreConfig = patchAPI(t, &path, tt.outside)
			}
			resource.Test(t, resource.TestCase{Steps: []resource.TestStep{
				{
					Config:            config("      version = \"0.2.0\"\n", tt.attributes),
					ExternalProviders: map[string]resource.ExternalProvider{"netbox": {Source: "bab3l/netbox", VersionConstraint: "0.2.0"}},
					Check:             saveAPIPath(address, "virtualization/virtual-machines/", &path),
				},
				{
					Config: config("", tt.attributes), ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
					ConfigPlanChecks: expectAction(address, noop),
				},
				removed,
			}})
		})
	}
}
