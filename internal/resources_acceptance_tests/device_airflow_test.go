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

// airflowTest has a device whose type has the airflow front-to-rear, which
// NetBox copies to a new device without one.
type airflowTest struct {
	t    *testing.T
	name string
	id   int64
}

func newAirflowTest(t *testing.T) *airflowTest {
	return &airflowTest{t: t, name: testutil.RandomSlug("tf-test-airflow")}
}

const (
	inheritedAirflow = "front-to-rear"
	otherAirflow     = "rear-to-front"
)

// config returns the configuration, with more attributes for the device.
func (a *airflowTest) config(attributes string) string {
	return fmt.Sprintf(`
resource "netbox_manufacturer" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_device_type" "test" {
  manufacturer = netbox_manufacturer.test.id
  model        = %[1]q
  slug         = %[1]q
  airflow      = %[2]q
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
%[3]s}
`, a.name, inheritedAirflow, attributes)
}

// step applies a configuration, expects the action in the plan, and compares the
// airflow in NetBox and in the state with want.
func (a *airflowTest) step(attributes string, action plancheck.ResourceActionType, want string) resource.TestStep {
	return resource.TestStep{
		Config:                   a.config(attributes),
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
			plancheck.ExpectResourceAction("netbox_device.test", action),
		}},
		Check: resource.ComposeTestCheckFunc(a.checkNetBox(want), func(s *terraform.State) error {
			if want == "" {
				return resource.TestCheckNoResourceAttr("netbox_device.test", "airflow")(s)
			}
			return resource.TestCheckResourceAttr("netbox_device.test", "airflow", want)(s)
		}),
	}
}

func (a *airflowTest) checkNetBox(want string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		var err error
		if a.id, err = refStateID(s, "netbox_device.test"); err != nil {
			return err
		}
		_, device, err := netboxAPI(http.MethodGet, fmt.Sprintf("dcim/devices/%d/", a.id), nil)
		if err != nil {
			return err
		}
		got := ""
		if airflow, ok := device["airflow"].(map[string]any); ok {
			got = airflow["value"].(string)
		}
		if got != want {
			return fmt.Errorf("NetBox has the airflow %q, want %q", got, want)
		}
		return nil
	}
}

// set changes the airflow outside Terraform.
func (a *airflowTest) set(value string) func() {
	return func() {
		if _, _, err := netboxAPI(http.MethodPatch, fmt.Sprintf("dcim/devices/%d/", a.id), map[string]any{"airflow": value}); err != nil {
			a.t.Fatal(err)
		}
	}
}

const (
	airflowCreate = plancheck.ResourceActionCreate
	airflowNoop   = plancheck.ResourceActionNoop
	airflowUpdate = plancheck.ResourceActionUpdate

	withOther   = "  airflow = \"" + otherAirflow + "\"\n"
	withChange  = "  description = \"changed\"\n"
	withChange2 = "  description = \"changed again\"\n"
)

func TestAccDeviceResource_airflow(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()

	tests := map[string]func(a *airflowTest) []resource.TestStep{
		"never configured": func(a *airflowTest) []resource.TestStep {
			outside := a.step(withChange, airflowNoop, otherAirflow)
			outside.PreConfig = a.set(otherAirflow)
			return []resource.TestStep{
				a.step("", airflowCreate, inheritedAirflow),
				a.step(withChange, airflowUpdate, inheritedAirflow),
				outside,
				a.step(withChange2, airflowUpdate, otherAirflow),
			}
		},
		"configured": func(a *airflowTest) []resource.TestStep {
			outside := a.step(withOther, airflowUpdate, otherAirflow)
			outside.PreConfig = a.set(inheritedAirflow)
			setAgain := a.step(withChange2, airflowUpdate, inheritedAirflow)
			setAgain.PreConfig = a.set(inheritedAirflow)
			return []resource.TestStep{
				a.step(withOther, airflowCreate, otherAirflow),
				outside,
				a.step(withOther+withChange, airflowUpdate, otherAirflow),
				a.step(withChange, airflowUpdate, ""),
				// What somebody sets after that isn't Terraform's.
				setAgain,
			}
		},
	}
	for name, steps := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			resource.Test(t, resource.TestCase{Steps: steps(newAirflowTest(t))})
		})
	}
}

// An imported device needs no further change, whether or not the configuration
// has the airflow, and one that isn't configured is kept.
func TestAccDeviceResource_airflowImport(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()

	for name, tt := range map[string]struct {
		attributes, changed, want string
	}{
		"configured":     {"  airflow = \"" + inheritedAirflow + "\"\n", withOther, otherAirflow},
		"not configured": {"", withChange, inheritedAirflow},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a := newAirflowTest(t)
			named := map[string]any{"name": a.name, "slug": a.name}
			manufacturer := createInNetBox(t, "dcim/manufacturers/", named)
			site := createInNetBox(t, "dcim/sites/", named)
			role := createInNetBox(t, "dcim/device-roles/", map[string]any{"name": a.name, "slug": a.name, "color": "ff0000"})
			deviceType := createInNetBox(t, "dcim/device-types/", map[string]any{"model": a.name, "slug": a.name, "manufacturer": manufacturer, "airflow": inheritedAirflow})
			a.id = createInNetBox(t, "dcim/devices/", map[string]any{"name": a.name, "site": site, "role": role, "device_type": deviceType})
			config := func(attributes string) string {
				return fmt.Sprintf("resource \"netbox_device\" \"test\" {\n  name = %q\n  site = \"%d\"\n  role = \"%d\"\n  device_type = \"%d\"\n%s}\n", a.name, site, role, deviceType, attributes)
			}
			applied := a.step("", airflowNoop, inheritedAirflow)
			applied.Config = config(tt.attributes)
			again := applied
			changed := a.step("", airflowUpdate, tt.want)
			changed.Config = config(tt.changed)
			resource.Test(t, resource.TestCase{Steps: []resource.TestStep{
				{
					Config: config(tt.attributes), ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
					ResourceName: "netbox_device.test", ImportState: true, ImportStatePersist: true,
					ImportStateId: fmt.Sprint(a.id),
				},
				applied, again, changed,
			}})
		})
	}
}

// State from v0.2.0 only has an airflow that was configured. It isn't parallel
// because it sets an environment variable.
func TestAccDeviceResource_airflowUpgrade(t *testing.T) {
	testutil.TestAccPreCheck(t)
	// The state has to belong to the same provider before and after the upgrade.
	t.Setenv("TF_ACC_PROVIDER_NAMESPACE", "bab3l")

	const provider = "terraform {\n  required_providers {\n    netbox = {\n      source = \"bab3l/netbox\"\n%s    }\n  }\n}\n"
	for name, tt := range map[string]struct {
		attributes, old string
		steps           func(a *airflowTest) []resource.TestStep
	}{
		"never configured": {"", inheritedAirflow, func(a *airflowTest) []resource.TestStep {
			return []resource.TestStep{
				a.step("", airflowNoop, inheritedAirflow),
				a.step("", airflowNoop, inheritedAirflow),
				a.step(withChange, airflowUpdate, inheritedAirflow),
			}
		}},
		"removed right after the upgrade": {withOther, otherAirflow, func(a *airflowTest) []resource.TestStep {
			return []resource.TestStep{a.step("", airflowUpdate, "")}
		}},
		"removed later": {withOther, otherAirflow, func(a *airflowTest) []resource.TestStep {
			return []resource.TestStep{
				a.step(withOther, airflowNoop, otherAirflow),
				a.step("", airflowUpdate, ""),
			}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			a := newAirflowTest(t)
			steps := []resource.TestStep{{
				Config:            fmt.Sprintf(provider, "      version = \"0.2.0\"\n") + a.config(tt.attributes),
				ExternalProviders: map[string]resource.ExternalProvider{"netbox": {Source: "bab3l/netbox", VersionConstraint: "0.2.0"}},
				Check:             a.checkNetBox(tt.old),
			}}
			for _, step := range tt.steps(a) {
				step.Config = fmt.Sprintf(provider, "") + step.Config
				steps = append(steps, step)
			}
			resource.Test(t, resource.TestCase{Steps: steps})
		})
	}
}
