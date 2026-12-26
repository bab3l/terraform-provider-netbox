package resources_acceptance_tests

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const (
	contextInConfig = `{"managed":true}`
	contextOutside  = `{"set":"outside Terraform"}`
)

// localContextResource is a resource with a local_context_data attribute.
type localContextResource struct {
	resourceType, path string
	// config returns a configuration without the attribute.
	config func(name string) string
	// create creates the object in NetBox, and returns its ID and the
	// configuration that matches it.
	create func(t *testing.T, name string) (int64, string)
}

func (r localContextResource) address() string { return r.resourceType + ".test" }

// with adds local_context_data to a configuration.
func (r localContextResource) with(config, value string) string {
	return withAttribute(config, r.resourceType, "local_context_data", "jsonencode("+value+")")
}

// describe adds a description to a configuration, as an unrelated change.
func (r localContextResource) describe(config, value string) string {
	return withAttribute(config, r.resourceType, "description", fmt.Sprintf("%q", value))
}

// set changes the value outside Terraform.
func (r localContextResource) set(t *testing.T, id *int64, value string) func() {
	return func() {
		t.Helper()
		if _, _, err := netboxAPI(http.MethodPatch, fmt.Sprintf("%s%d/", r.path, *id), map[string]any{"local_context_data": json.RawMessage(value)}); err != nil {
			t.Fatal(err)
		}
	}
}

// check compares the value in NetBox and in the state with want. It also saves
// the ID of the object.
func (r localContextResource) check(id *int64, want string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		var err error
		if *id, err = refStateID(s, r.address()); err != nil {
			return err
		}
		_, object, err := netboxAPI(http.MethodGet, fmt.Sprintf("%s%d/", r.path, *id), nil)
		if err != nil {
			return err
		}
		got, err := json.Marshal(object["local_context_data"])
		if err != nil {
			return err
		}
		if !utils.JSONEqual(string(got), want) {
			return fmt.Errorf("NetBox has local_context_data %s, want %s", got, want)
		}
		if want == "null" {
			return resource.TestCheckNoResourceAttr(r.address(), "local_context_data")(s)
		}
		state := s.RootModule().Resources[r.address()].Primary.Attributes["local_context_data"]
		if !utils.JSONEqual(state, want) {
			return fmt.Errorf("the state has local_context_data %q, want %s", state, want)
		}
		return nil
	}
}

var localContextResources = []localContextResource{
	{
		resourceType: "netbox_device", path: "dcim/devices/",
		config: func(name string) string {
			return testAccDeviceResourceConfig_minimal(name, name, name, name, name, name, name, name, name)
		},
		create: func(t *testing.T, name string) (int64, string) {
			named := map[string]any{"name": name, "slug": name}
			manufacturer := createInNetBox(t, "dcim/manufacturers/", named)
			deviceType := createInNetBox(t, "dcim/device-types/", map[string]any{"model": name, "slug": name, "manufacturer": manufacturer})
			role := createInNetBox(t, "dcim/device-roles/", map[string]any{"name": name, "slug": name, "color": "aa1409"})
			site := createInNetBox(t, "dcim/sites/", named)
			id := createInNetBox(t, "dcim/devices/", map[string]any{"name": name, "device_type": deviceType, "role": role, "site": site})
			return id, fmt.Sprintf("resource \"netbox_device\" \"test\" {\n  name = %q\n  device_type = %d\n  role = %d\n  site = %d\n}\n", name, deviceType, role, site)
		},
	},
	{
		resourceType: "netbox_virtual_machine", path: "virtualization/virtual-machines/",
		config: func(name string) string {
			return testAccVirtualMachineResourceConfig_basic(name, name, name, name)
		},
		create: func(t *testing.T, name string) (int64, string) {
			clusterType := createInNetBox(t, "virtualization/cluster-types/", map[string]any{"name": name, "slug": name})
			cluster := createInNetBox(t, "virtualization/clusters/", map[string]any{"name": name, "type": clusterType})
			id := createInNetBox(t, "virtualization/virtual-machines/", map[string]any{"name": name, "cluster": cluster})
			return id, fmt.Sprintf("resource \"netbox_virtual_machine\" \"test\" {\n  name = %q\n  cluster = %d\n}\n", name, cluster)
		},
	},
}

func localContextCleanup(t *testing.T, name string) {
	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterManufacturerCleanup(name)
	cleanup.RegisterSiteCleanup(name)
	cleanup.RegisterDeviceRoleCleanup(name)
	cleanup.RegisterDeviceTypeCleanup(name)
	cleanup.RegisterDeviceCleanup(name)
	cleanup.RegisterClusterTypeCleanup(name)
	cleanup.RegisterClusterCleanup(name)
	cleanup.RegisterVirtualMachineCleanup(name)
}

// Every step also checks that the plan after it is empty.
func TestAccLocalContextData(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()
	const (
		noop   = plancheck.ResourceActionNoop
		update = plancheck.ResourceActionUpdate
	)

	for _, r := range localContextResources {
		run := func(test string, steps func(t *testing.T, name string, id *int64) []resource.TestStep) {
			t.Run(r.resourceType+"/"+test, func(t *testing.T) {
				t.Parallel()
				name := testutil.RandomSlug("tf-test-context")
				localContextCleanup(t, name)
				resource.Test(t, resource.TestCase{
					ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
					Steps:                    steps(t, name, new(int64)),
				})
			})
		}

		run("removed", func(_ *testing.T, name string, id *int64) []resource.TestStep {
			base := r.config(name)
			return []resource.TestStep{
				{Config: r.with(base, contextInConfig), Check: r.check(id, contextInConfig)},
				{Config: base, ConfigPlanChecks: expectAction(r.address(), update), Check: r.check(id, "null")},
				{Config: base, PlanOnly: true},
				{Config: r.with(base, contextInConfig), ConfigPlanChecks: expectAction(r.address(), update), Check: r.check(id, contextInConfig)},
				{
					Config:           r.describe(base, "changed too"),
					ConfigPlanChecks: expectAction(r.address(), update),
					Check: resource.ComposeTestCheckFunc(
						r.check(id, "null"),
						resource.TestCheckResourceAttr(r.address(), "description", "changed too"),
					),
				},
			}
		})

		run("empty object", func(_ *testing.T, name string, id *int64) []resource.TestStep {
			base := r.config(name)
			return []resource.TestStep{
				{Config: r.with(base, "{}"), Check: r.check(id, "{}")},
				{Config: r.with(base, "{}"), PlanOnly: true},
				{Config: withAttribute(base, r.resourceType, "local_context_data", `"{ }"`), ConfigPlanChecks: expectAction(r.address(), noop)},
				{Config: base, ConfigPlanChecks: expectAction(r.address(), update), Check: r.check(id, "null")},
			}
		})

		run("never configured", func(t *testing.T, name string, id *int64) []resource.TestStep {
			base := r.config(name)
			return []resource.TestStep{
				{Config: base, Check: r.check(id, "null")},
				{
					PreConfig: r.set(t, id, contextOutside), Config: base,
					ConfigPlanChecks: expectAction(r.address(), noop), Check: r.check(id, contextOutside),
				},
				{
					Config:           r.describe(base, "changed"),
					ConfigPlanChecks: expectAction(r.address(), update), Check: r.check(id, contextOutside),
				},
				// Configuring it takes it over.
				{Config: r.with(base, contextInConfig), Check: r.check(id, contextInConfig)},
				{Config: base, Check: r.check(id, "null")},
				// What is set after the removal isn't Terraform's either.
				{
					PreConfig: r.set(t, id, contextOutside), Config: base,
					ConfigPlanChecks: expectAction(r.address(), noop), Check: r.check(id, contextOutside),
				},
			}
		})

		run("cleared outside Terraform", func(t *testing.T, name string, id *int64) []resource.TestStep {
			base := r.config(name)
			return []resource.TestStep{
				{Config: r.with(base, contextInConfig), Check: r.check(id, contextInConfig)},
				{
					PreConfig: r.set(t, id, "null"), Config: r.with(base, contextInConfig),
					ConfigPlanChecks: expectAction(r.address(), update), Check: r.check(id, contextInConfig),
				},
				{
					PreConfig: r.set(t, id, "null"), Config: base,
					ConfigPlanChecks: expectAction(r.address(), noop), Check: r.check(id, "null"),
				},
				{
					PreConfig: r.set(t, id, contextOutside), Config: base,
					ConfigPlanChecks: expectAction(r.address(), noop), Check: r.check(id, contextOutside),
				},
			}
		})

		// An import can't know whether the value was meant to be managed.
		t.Run(r.resourceType+"/imported", func(t *testing.T) {
			t.Parallel()
			id, base := r.create(t, testutil.RandomSlug("tf-test-context"))
			r.set(t, &id, contextOutside)()
			imported := fmt.Sprintf("import {\n  to = %s\n  id = \"%d\"\n}\n", r.address(), id)
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{
					{Config: base + imported, ConfigPlanChecks: expectAction(r.address(), noop), Check: r.check(&id, contextOutside)},
					// Configured as it is, so nothing is applied and Terraform
					// doesn't get to record that it is managed now.
					{Config: r.with(base, contextOutside), ConfigPlanChecks: expectAction(r.address(), noop)},
					{Config: base, ConfigPlanChecks: expectAction(r.address(), noop), Check: r.check(&id, contextOutside)},
					// Any update records it.
					{Config: r.describe(r.with(base, contextOutside), "changed"), Check: r.check(&id, contextOutside)},
					{Config: base, ConfigPlanChecks: expectAction(r.address(), update), Check: r.check(&id, "null")},
				},
			})
		})
	}
}

// State written by v0.2.0 doesn't tell whether the value came from the
// configuration.
func TestAccLocalContextData_upgrade(t *testing.T) {
	testutil.TestAccPreCheck(t)
	// The state has to belong to the same provider before and after the upgrade.
	// This is also why the test isn't parallel.
	t.Setenv("TF_ACC_PROVIDER_NAMESPACE", "bab3l")

	header := func(version string) string {
		return "terraform {\n  required_providers {\n    netbox = {\n      source = \"bab3l/netbox\"\n" + version + "    }\n  }\n}\n"
	}
	// Both resources are in one configuration, because every step with the old
	// provider downloads it.
	device, vm := localContextResources[0], localContextResources[1]
	var deviceID, vmID int64
	each := func(change func(r localContextResource, config string) string, name string) string {
		return change(vm, change(device, device.config(name)+vm.config(name)))
	}
	step := func(config string, action plancheck.ResourceActionType, want string) resource.TestStep {
		return resource.TestStep{
			Config: header("") + config, ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
			ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
				plancheck.ExpectResourceAction(device.address(), action),
				plancheck.ExpectResourceAction(vm.address(), action),
			}},
			Check: resource.ComposeTestCheckFunc(device.check(&deviceID, want), vm.check(&vmID, want)),
		}
	}
	old := func(config string, action plancheck.ResourceActionType, want string) resource.TestStep {
		before := step(config, action, want)
		before.Config = header("      version = \"0.2.0\"\n") + config
		before.ProtoV6ProviderFactories = nil
		before.ExternalProviders = map[string]resource.ExternalProvider{"netbox": {Source: "bab3l/netbox", VersionConstraint: "0.2.0"}}
		return before
	}
	const (
		create = plancheck.ResourceActionCreate
		noop   = plancheck.ResourceActionNoop
		update = plancheck.ResourceActionUpdate
	)
	without := func(_ localContextResource, config string) string { return config }
	with := func(value string) func(localContextResource, string) string {
		return func(r localContextResource, config string) string { return r.with(config, value) }
	}
	described := func(change func(localContextResource, string) string) func(localContextResource, string) string {
		return func(r localContextResource, config string) string { return r.describe(change(r, config), "changed") }
	}

	run := func(test string, steps func(t *testing.T, name string) []resource.TestStep) {
		t.Run(test, func(t *testing.T) {
			name := testutil.RandomSlug("tf-test-context")
			localContextCleanup(t, name)
			resource.Test(t, resource.TestCase{Steps: steps(t, name)})
		})
	}

	run("never configured", func(t *testing.T, name string) []resource.TestStep {
		setOutside := old(each(without, name), noop, contextOutside)
		setOutside.PreConfig = func() {
			device.set(t, &deviceID, contextOutside)()
			vm.set(t, &vmID, contextOutside)()
		}
		return []resource.TestStep{
			old(each(without, name), create, "null"),
			setOutside,
			step(each(without, name), noop, contextOutside),
			step(each(described(without), name), update, contextOutside),
		}
	})

	// Removed before anything was updated: kept, with a warning that says how to
	// clear it.
	run("removed right after the upgrade", func(_ *testing.T, name string) []resource.TestStep {
		return []resource.TestStep{
			old(each(with(contextInConfig), name), create, contextInConfig),
			step(each(with(contextInConfig), name), noop, contextInConfig),
			step(each(without, name), noop, contextInConfig),
			step(each(with("{}"), name), update, "{}"),
			step(each(without, name), update, "null"),
		}
	})

	run("removed after an update", func(_ *testing.T, name string) []resource.TestStep {
		return []resource.TestStep{
			old(each(with(contextInConfig), name), create, contextInConfig),
			step(each(described(with(contextInConfig)), name), update, contextInConfig),
			step(each(without, name), update, "null"),
		}
	})
}
