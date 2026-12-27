package resources_acceptance_tests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

// runServicePortTests runs a test for a service and for a service template.
// config returns a configuration with the resource "test" and its data source.
func runServicePortTests(t *testing.T, test func(t *testing.T, resourceType string, config func(ports string) string)) {
	t.Helper()
	t.Parallel()
	for _, resourceType := range []string{"netbox_service", "netbox_service_template"} {
		t.Run(resourceType, func(t *testing.T) {
			t.Parallel()
			testutil.TestAccPreCheck(t)
			name := testutil.RandomSlug("tf-test-ports")
			cleanup := testutil.NewCleanupResource(t)
			base, parent := "", ""
			if resourceType == "netbox_service" {
				cleanup.RegisterClusterTypeCleanup(name)
				cleanup.RegisterClusterCleanup(name)
				cleanup.RegisterVirtualMachineCleanup(name)
				base = fmt.Sprintf(`
resource "netbox_cluster_type" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_cluster" "test" {
  name = %[1]q
  type = netbox_cluster_type.test.id
}

resource "netbox_virtual_machine" "test" {
  name    = %[1]q
  cluster = netbox_cluster.test.id
}
`, name)
				parent = "parent_object_type = \"virtualization.virtualmachine\"\n  parent_object_id = netbox_virtual_machine.test.id"
			}
			test(t, resourceType, func(ports string) string {
				return base + fmt.Sprintf(`
resource %[1]q "test" {
  name = %[2]q
  %[3]s
  %[4]s
}

data %[1]q "test" {
  id = %[1]s.test.id
}
`, resourceType, name, parent, ports)
			})
		})
	}
}

func checkServicePorts(resourceType, protocol string, ports []string, mappings ...string) resource.TestCheckFunc {
	var checks []resource.TestCheckFunc
	for _, address := range []string{resourceType + ".test", "data." + resourceType + ".test"} {
		if protocol == "" {
			checks = append(checks, resource.TestCheckNoResourceAttr(address, "protocol"), resource.TestCheckNoResourceAttr(address, "ports.#"))
		} else {
			checks = append(checks, resource.TestCheckResourceAttr(address, "protocol", protocol),
				resource.TestCheckResourceAttr(address, "ports.#", fmt.Sprint(len(ports))))
		}
		checks = append(checks, resource.TestCheckResourceAttr(address, "port_mappings.#", fmt.Sprint(len(mappings))))
		for _, mapping := range mappings {
			checks = append(checks, resource.TestCheckTypeSetElemAttr(address, "port_mappings.*", mapping))
		}
	}
	for i, port := range ports {
		checks = append(checks, resource.TestCheckResourceAttr(resourceType+".test", fmt.Sprintf("ports.%d", i), port))
	}
	return resource.ComposeTestCheckFunc(checks...)
}

// Ports with one protocol work in both forms on every release, and changing the
// form is no change.
func TestAccServicePortMappings_oneProtocol(t *testing.T) {
	runServicePortTests(t, func(t *testing.T, resourceType string, config func(string) string) {
		address := resourceType + ".test"
		noChange := resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionNoop)}}
		resource.Test(t, resource.TestCase{
			ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
			Steps: []resource.TestStep{
				{
					// NetBox 4.7 sorts the ports.
					Config: config("protocol = \"tcp\"\n  ports = [443, 80]"),
					Check:  checkServicePorts(resourceType, "tcp", []string{"443", "80"}, "tcp/80", "tcp/443"),
				},
				{
					Config:           config(`port_mappings = ["tcp/80", "tcp/443"]`),
					ConfigPlanChecks: noChange,
				},
				{
					Config:           config("protocol = \"tcp\"\n  ports = [443, 80]"),
					ConfigPlanChecks: noChange,
				},
				{
					Config: config(`port_mappings = ["udp/53"]`),
					Check:  checkServicePorts(resourceType, "udp", []string{"53"}, "udp/53"),
				},
				{
					ResourceName:      address,
					ImportState:       true,
					ImportStateVerify: true,
				},
				{
					Config: config("protocol = \"sctp\"\n  ports = [53, 54]"),
					Check:  checkServicePorts(resourceType, "sctp", []string{"53", "54"}, "sctp/53", "sctp/54"),
				},
			},
		})
	})
}

func TestAccServicePortMappings_severalProtocols(t *testing.T) {
	runServicePortTests(t, func(t *testing.T, resourceType string, config func(string) string) {
		dns := config(`port_mappings = ["udp/53", "tcp/53"]`)
		if !testutil.NetBoxAtLeast(t, 4, 7) {
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
				Steps:                    []resource.TestStep{{Config: dns, ExpectError: regexp.MustCompile(`Requires NetBox 4\.7 or later`)}},
			})
			return
		}
		resource.Test(t, resource.TestCase{
			ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
			Steps: []resource.TestStep{
				{
					Config: dns,
					Check:  checkServicePorts(resourceType, "", nil, "tcp/53", "udp/53"),
				},
				{
					ResourceName:      resourceType + ".test",
					ImportState:       true,
					ImportStateVerify: true,
				},
				{
					Config: config(`port_mappings = ["udp/53", "tcp/53", "tcp/853"]`),
					Check:  checkServicePorts(resourceType, "", nil, "tcp/53", "udp/53", "tcp/853"),
				},
				{
					Config: config("protocol = \"tcp\"\n  ports = [53]"),
					Check:  checkServicePorts(resourceType, "tcp", []string{"53"}, "tcp/53"),
				},
				{
					Config: config(`port_mappings = ["udp/53", "tcp/53"]`),
					Check:  checkServicePorts(resourceType, "", nil, "tcp/53", "udp/53"),
				},
			},
		})
	})
}

// A template whose protocol came from port_mappings gets the default protocol
// when it changes to ports without one.
func TestAccServicePortMappings_templateDefaultProtocol(t *testing.T) {
	t.Parallel()
	name := testutil.RandomSlug("tf-test-ports")
	config := func(ports string) string {
		return fmt.Sprintf("resource \"netbox_service_template\" \"test\" {\n  name = %q\n  %s\n}\n", name, ports)
	}
	check := func(protocol string) resource.TestCheckFunc {
		return resource.TestCheckResourceAttr("netbox_service_template.test", "protocol", protocol)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config("ports = [53]"), Check: check("tcp")},
			{Config: config(`port_mappings = ["udp/53"]`), Check: check("udp")},
			{Config: config("ports = [53]"), Check: check("tcp")},
		},
	})
}
