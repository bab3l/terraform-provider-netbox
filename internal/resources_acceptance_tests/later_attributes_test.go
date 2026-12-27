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

const laterDeviceConfig = `
resource "netbox_manufacturer" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_device_type" "test" {
  manufacturer = netbox_manufacturer.test.id
  model        = %[1]q
  slug         = %[1]q
}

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
}
`

// laterAttributes are relations that a later NetBox release added to objects the
// provider already managed.
var laterAttributes = map[string]struct {
	capability netboxversion.Capability
	// path is the one of the object, relatedPath of what the attribute refers to.
	resourceType, path, attribute, relatedPath string
	set                                        bool
	// config is formatted with a name and the attributes to test.
	config string
}{
	"rack group": {
		capability: netboxversion.RackGroups, resourceType: "netbox_rack", path: "dcim/racks/",
		attribute: "group", relatedPath: "dcim/rack-groups/",
		config: "resource \"netbox_site\" \"test\" {\n  name = %[1]q\n  slug = %[1]q\n}\n\nresource \"netbox_rack\" \"test\" {\n  name = %[1]q\n  site = netbox_site.test.id\n%[2]s}\n",
	},
	// TestAccOwner has the other resources with an owner.
	"site owner": {
		capability: netboxversion.Owners, resourceType: "netbox_site", path: "dcim/sites/",
		attribute: "owner", relatedPath: "users/owners/",
		config: "resource \"netbox_site\" \"test\" {\n  name = %[1]q\n  slug = %[1]q\n%[2]s}\n",
	},
	"cable bundle": {
		capability: netboxversion.CableBundles, resourceType: "netbox_cable", path: "dcim/cables/",
		attribute: "bundle", relatedPath: "dcim/cable-bundles/",
		config: laterDeviceConfig + `
resource "netbox_interface" "a" {
  device = netbox_device.test.id
  name   = "a"
  type   = "1000base-t"
}

resource "netbox_interface" "b" {
  device = netbox_device.test.id
  name   = "b"
  type   = "1000base-t"
}

resource "netbox_cable" "test" {
  a_terminations = [{ object_type = "dcim.interface", object_id = netbox_interface.a.id }]
  b_terminations = [{ object_type = "dcim.interface", object_id = netbox_interface.b.id }]
%[2]s}
`,
	},
	"virtual machine type": {
		capability: netboxversion.VirtualMachineTypes, resourceType: "netbox_virtual_machine", path: "virtualization/virtual-machines/",
		attribute: "virtual_machine_type", relatedPath: "virtualization/virtual-machine-types/",
		config: "resource \"netbox_cluster_type\" \"test\" {\n  name = %[1]q\n  slug = %[1]q\n}\n\nresource \"netbox_cluster\" \"test\" {\n  name = %[1]q\n  type = netbox_cluster_type.test.id\n}\n\n" +
			"resource \"netbox_virtual_machine\" \"test\" {\n  name    = %[1]q\n  cluster = netbox_cluster.test.id\n%[2]s}\n",
	},
	"module bay": {
		capability: netboxversion.ModuleBayTypes, resourceType: "netbox_module_bay", path: "dcim/module-bays/",
		attribute: "module_bay_types", relatedPath: "dcim/module-bay-types/", set: true,
		config: laterDeviceConfig + "\nresource \"netbox_module_bay\" \"test\" {\n  device = netbox_device.test.id\n  name   = %[1]q\n%[2]s}\n",
	},
	"module bay template": {
		capability: netboxversion.ModuleBayTypes, resourceType: "netbox_module_bay_template", path: "dcim/module-bay-templates/",
		attribute: "module_bay_types", relatedPath: "dcim/module-bay-types/", set: true,
		config: "resource \"netbox_manufacturer\" \"test\" {\n  name = %[1]q\n  slug = %[1]q\n}\n\nresource \"netbox_device_type\" \"test\" {\n  manufacturer = netbox_manufacturer.test.id\n  model        = %[1]q\n  slug         = %[1]q\n}\n\n" +
			"resource \"netbox_module_bay_template\" \"test\" {\n  device_type = netbox_device_type.test.id\n  name        = %[1]q\n%[2]s}\n",
	},
	"module type": {
		capability: netboxversion.ModuleBayTypes, resourceType: "netbox_module_type", path: "dcim/module-types/",
		attribute: "module_bay_types", relatedPath: "dcim/module-bay-types/", set: true,
		config: "resource \"netbox_manufacturer\" \"test\" {\n  name = %[1]q\n  slug = %[1]q\n}\n\nresource \"netbox_module_type\" \"test\" {\n  manufacturer = netbox_manufacturer.test.id\n  model        = %[1]q\n%[2]s}\n",
	},
}

// laterTest has an object of laterAttributes, and two it can refer to.
type laterTest struct {
	t       *testing.T
	name    string
	related [2]int64
	path    string // of the object in NetBox

	address, objects, attribute, configFormat string
	isSet                                     bool
}

func newLaterTest(t *testing.T, name string) *laterTest {
	tt := laterAttributes[name]
	l := &laterTest{
		t: t, name: testutil.RandomSlug("tf-test-later"), address: tt.resourceType + ".test", objects: tt.path,
		attribute: tt.attribute, configFormat: tt.config, isSet: tt.set,
	}
	for i := range l.related {
		body := map[string]any{"name": l.relatedName(i)}
		switch tt.attribute {
		case "bundle":
		case "owner":
			body["group"] = nil
		default:
			body["slug"] = l.relatedName(i)
		}
		l.related[i] = createInNetBox(t, tt.relatedPath, body)
	}
	return l
}

const (
	laterNone = -1
	// laterUnset leaves the attribute out of the configuration, laterEmpty sets
	// it to an empty set.
	laterUnset = ""
	laterEmpty = "[]"
)

func (l *laterTest) relatedName(i int) string { return fmt.Sprintf("%s-%d", l.name, i) }

// to returns the expression that refers to one of the related objects by ID.
func (l *laterTest) to(i int) string {
	if l.isSet {
		return fmt.Sprintf("[%d]", l.related[i])
	}
	return fmt.Sprintf("%q", fmt.Sprint(l.related[i]))
}

func (l *laterTest) config(expression, more string) string {
	if expression != laterUnset {
		more = fmt.Sprintf("  %s = %s\n", l.attribute, expression) + more
	}
	return fmt.Sprintf(l.configFormat, l.name, more)
}

// step applies a configuration, expects the action in the plan, and compares what
// NetBox and the state refer to with want.
func (l *laterTest) step(expression, more string, action plancheck.ResourceActionType, want int) resource.TestStep {
	inState := l.checkState(want)
	if expression == laterEmpty {
		inState = resource.TestCheckResourceAttr(l.address, l.attribute+".#", "0")
	}
	return resource.TestStep{
		Config:                   l.config(expression, more),
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		ConfigPlanChecks:         expectAction(l.address, action),
		Check:                    resource.ComposeTestCheckFunc(l.checkNetBox(want), inState),
	}
}

func (l *laterTest) checkState(want int) resource.TestCheckFunc {
	switch {
	case want == laterNone:
		return resource.TestCheckNoResourceAttr(l.address, l.attribute)
	case l.isSet:
		return resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttr(l.address, l.attribute+".#", "1"),
			resource.TestCheckTypeSetElemAttr(l.address, l.attribute+".*", fmt.Sprint(l.related[want])),
		)
	default:
		return resource.TestCheckResourceAttr(l.address, l.attribute, fmt.Sprint(l.related[want]))
	}
}

func (l *laterTest) checkNetBox(want int) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		if err := saveAPIPath(l.address, l.objects, &l.path)(s); err != nil {
			return err
		}
		_, object, err := netboxAPI("GET", l.path, nil)
		if err != nil {
			return err
		}
		related, _ := object[l.attribute].([]any)
		if one, ok := object[l.attribute].(map[string]any); ok {
			related = []any{one}
		}
		if want == laterNone {
			if len(related) > 0 {
				return fmt.Errorf("NetBox has %s = %v, want none", l.attribute, related)
			}
			return nil
		}
		if len(related) != 1 || int64(related[0].(map[string]any)["id"].(float64)) != l.related[want] {
			return fmt.Errorf("NetBox has %s = %v, want %d", l.attribute, related, l.related[want])
		}
		return nil
	}
}

// outside refers to a related object outside Terraform before the step.
func (l *laterTest) outside(i int, step resource.TestStep) resource.TestStep {
	step.PreConfig = func() {
		var value any = l.related[i]
		if l.isSet {
			value = []int64{l.related[i]}
		}
		if _, _, err := netboxAPI("PATCH", l.path, map[string]any{l.attribute: value}); err != nil {
			l.t.Fatal(err)
		}
	}
	return step
}

func TestAccLaterAttributes(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()

	const (
		create = plancheck.ResourceActionCreate
		noop   = plancheck.ResourceActionNoop
		update = plancheck.ResourceActionUpdate
	)
	for name, tt := range laterAttributes {
		t.Run(name+"/configured", func(t *testing.T) {
			testutil.SkipWithout(t, tt.capability)
			t.Parallel()
			l := newLaterTest(t, name)
			steps := []resource.TestStep{
				l.step(l.to(0), "", create, 0),
				{
					Config: l.config(l.to(0), ""), ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
					ResourceName: l.address, ImportState: true, ImportStateKind: resource.ImportBlockWithID,
				},
				l.outside(1, l.step(l.to(0), "", update, 0)),
				l.step(l.to(1), withChange, update, 1),
				l.step(laterUnset, withChange, update, laterNone),
				// What somebody sets after that isn't Terraform's.
				l.outside(0, l.step(laterUnset, withChange, noop, 0)),
				l.step(laterUnset, withChange2, update, 0),
			}
			if !l.isSet {
				byName := l.step(fmt.Sprintf("%q", l.relatedName(1)), withChange2, update, 1)
				byName.Check = resource.ComposeTestCheckFunc(l.checkNetBox(1), resource.TestCheckResourceAttr(l.address, l.attribute, l.relatedName(1)))
				steps = append(steps, byName)
			}
			resource.Test(t, resource.TestCase{Steps: steps})
		})
		t.Run(name+"/not configured", func(t *testing.T) {
			testutil.SkipWithout(t, tt.capability)
			t.Parallel()
			l := newLaterTest(t, name)
			steps := []resource.TestStep{
				l.step(laterUnset, "", create, laterNone),
				l.outside(0, l.step(laterUnset, "", noop, 0)),
				l.step(laterUnset, withChange, update, 0),
				{
					Config: l.config(laterUnset, withChange), ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
					ResourceName: l.address, ImportState: true, ImportStateKind: resource.ImportBlockWithID,
				},
				// Configuring it takes it over.
				l.step(l.to(0), withChange, noop, 0),
				l.step(l.to(1), withChange, update, 1),
				l.step(laterUnset, withChange, update, laterNone),
			}
			if l.isSet {
				steps = append(steps,
					l.outside(0, l.step(laterEmpty, withChange, update, laterNone)),
					l.step(laterEmpty, withChange, noop, laterNone),
				)
			}
			resource.Test(t, resource.TestCase{Steps: steps})
		})
	}
}

// Objects that v0.2.0 manages may have a value that it didn't know about. It
// isn't parallel because it sets an environment variable.
func TestAccLaterAttributes_upgrade(t *testing.T) {
	testutil.TestAccPreCheck(t)
	// The state has to belong to the same provider before and after the upgrade.
	t.Setenv("TF_ACC_PROVIDER_NAMESPACE", "bab3l")

	const provider = "terraform {\n  required_providers {\n    netbox = {\n      source = \"bab3l/netbox\"\n%s    }\n  }\n}\n"
	for name, tt := range laterAttributes {
		t.Run(name, func(t *testing.T) {
			testutil.SkipWithout(t, tt.capability)
			l := newLaterTest(t, name)
			steps := []resource.TestStep{
				l.step(laterUnset, "", plancheck.ResourceActionCreate, laterNone),
				l.outside(0, l.step(laterUnset, "", plancheck.ResourceActionNoop, 0)),
				l.step(laterUnset, "", plancheck.ResourceActionNoop, 0),
				l.step(laterUnset, withChange, plancheck.ResourceActionUpdate, 0),
			}
			for i := range steps {
				steps[i].Config = fmt.Sprintf(provider, "") + steps[i].Config
			}
			steps[0].Config = fmt.Sprintf(provider, "      version = \"0.2.0\"\n") + l.config(laterUnset, "")
			steps[0].ProtoV6ProviderFactories = nil
			steps[0].ExternalProviders = map[string]resource.ExternalProvider{"netbox": {Source: "bab3l/netbox", VersionConstraint: "0.2.0"}}
			resource.Test(t, resource.TestCase{Steps: steps})
		})
	}
}

func TestAccLaterAttributes_unsupportedRelease(t *testing.T) {
	testutil.TestAccPreCheck(t)
	for name, tt := range laterAttributes {
		if since := tt.capability.Since(); testutil.NetBoxAtLeast(t, since.Major, since.Minor) {
			continue
		}
		value := "\"1\""
		if tt.set {
			value = "[1]"
		}
		testutil.TestUnsupportedRelease(t, tt.capability, map[string]string{
			name: fmt.Sprintf(tt.config, "tf-test-unsupported", "  "+tt.attribute+" = "+value+"\n"),
		})
	}
}
