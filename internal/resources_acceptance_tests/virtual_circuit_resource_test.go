package resources_acceptance_tests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

// virtualCircuitBase has what virtual circuits refer to. All names are the same.
const virtualCircuitBase = `
resource "netbox_provider" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_provider_network" "test" {
  circuit_provider = netbox_provider.test.id
  name             = %[1]q
}

resource "netbox_provider_account" "test" {
  circuit_provider = netbox_provider.test.id
  account          = %[1]q
}

resource "netbox_virtual_circuit_type" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_tenant" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_tag" "test" {
  name = %[1]q
  slug = %[1]q
}
`

// virtualCircuitDevice is a device without interfaces.
const virtualCircuitDevice = `
resource "netbox_site" "test" {
  name = %[1]q
  slug = %[1]q
}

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

resource "netbox_device" "test" {
  name        = %[1]q
  device_type = netbox_device_type.test.id
  role        = netbox_device_role.test.id
  site        = netbox_site.test.id
}
`

// virtualCircuitInterfaces are interfaces of the types that can terminate a
// virtual circuit, and a physical one, which can't.
const virtualCircuitInterfaces = `
resource "netbox_interface" "virtual" {
  device = netbox_device.test.id
  name   = "virtual"
  type   = "virtual"
}

resource "netbox_interface" "lag" {
  device = netbox_device.test.id
  name   = "lag"
  type   = "lag"
}

resource "netbox_interface" "bridge" {
  device = netbox_device.test.id
  name   = "bridge"
  type   = "bridge"
}

resource "netbox_interface" "physical" {
  device = netbox_device.test.id
  name   = "physical"
  type   = "1000base-t"
}
`

func virtualCircuitCleanup(t *testing.T, name string) {
	t.Helper()
	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterTagCleanup(name)
	cleanup.RegisterTenantCleanup(name)
	cleanup.RegisterVirtualCircuitCleanup(name, name, name+"-2")
}

func virtualCircuitDeviceCleanup(t *testing.T, name string) {
	t.Helper()
	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterSiteCleanup(name)
	cleanup.RegisterManufacturerCleanup(name)
	cleanup.RegisterDeviceTypeCleanup(name)
	cleanup.RegisterDeviceRoleCleanup(name)
	cleanup.RegisterDeviceCleanup(name)
}

func virtualCircuitTestCase(steps ...resource.TestStep) resource.TestCase {
	return resource.TestCase{
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		CheckDestroy:             testutil.CheckVirtualCircuitsAndVLANTranslationDestroy,
		Steps:                    steps,
	}
}

// importSteps import a resource by ID, and by identity with an empty plan.
func importSteps(address string, ignore ...string) []resource.TestStep {
	return []resource.TestStep{
		{
			ResourceName:            address,
			ImportState:             true,
			ImportStateVerify:       true,
			ImportStateVerifyIgnore: ignore,
		},
		{
			ResourceName:    address,
			ImportState:     true,
			ImportStateKind: resource.ImportBlockWithResourceIdentity,
		},
	}
}

func TestAccVirtualCircuitTypeResource_full(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()

	const address = "netbox_virtual_circuit_type.test"
	name := testutil.RandomSlug("tf-test-vct")
	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterTagCleanup(name)
	cleanup.RegisterVirtualCircuitCleanup(name)
	cleanup.RegisterVirtualCircuitCleanup(name + "-2")

	config := func(slug, attributes string) string {
		return fmt.Sprintf(`
resource "netbox_tag" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_virtual_circuit_type" "test" {
  name = %[2]q
  slug = %[2]q
  %[3]s
}
`, name, slug, attributes)
	}
	full := config(name, `color       = "aa1409"
  description = "EVPN"
  tags        = [netbox_tag.test.slug]`)

	steps := []resource.TestStep{{
		Config: full,
		Check: resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckResourceAttr(address, "name", name),
			resource.TestCheckResourceAttr(address, "slug", name),
			resource.TestCheckResourceAttr(address, "color", "aa1409"),
			resource.TestCheckResourceAttr(address, "description", "EVPN"),
			resource.TestCheckTypeSetElemAttr(address, "tags.*", name),
		),
	}}
	steps = append(steps, importSteps(address, "tags")...)
	steps = append(steps, resource.TestStep{
		Config:           config(name+"-2", "tags = []"),
		ConfigPlanChecks: expectAction(address, plancheck.ResourceActionUpdate),
		Check: resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckResourceAttr(address, "slug", name+"-2"),
			resource.TestCheckNoResourceAttr(address, "color"),
			resource.TestCheckNoResourceAttr(address, "description"),
			resource.TestCheckResourceAttr(address, "tags.#", "0"),
		),
	})
	resource.Test(t, virtualCircuitTestCase(steps...))
}

func TestAccVirtualCircuitResource_full(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()

	const address = "netbox_virtual_circuit.test"
	name := testutil.RandomSlug("tf-test-vc")
	virtualCircuitCleanup(t, name)

	config := func(cid, attributes string) string {
		return fmt.Sprintf(virtualCircuitBase+`
resource "netbox_virtual_circuit" "test" {
  cid              = %[2]q
  provider_network = netbox_provider_network.test.id
  type             = netbox_virtual_circuit_type.test.id
  %[3]s
}
`, name, cid, attributes)
	}
	full := config(name, `provider_account = netbox_provider_account.test.id
  tenant           = netbox_tenant.test.id
  status           = "planned"
  description      = "Between the data centers"
  comments         = "Ordered"
  tags             = [netbox_tag.test.slug]`)

	steps := []resource.TestStep{{
		Config: full,
		Check: resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckResourceAttr(address, "cid", name),
			resource.TestCheckResourceAttrPair(address, "provider_network", "netbox_provider_network.test", "id"),
			resource.TestCheckResourceAttrPair(address, "provider_account", "netbox_provider_account.test", "id"),
			resource.TestCheckResourceAttrPair(address, "type", "netbox_virtual_circuit_type.test", "id"),
			resource.TestCheckResourceAttrPair(address, "tenant", "netbox_tenant.test", "id"),
			resource.TestCheckResourceAttr(address, "status", "planned"),
			resource.TestCheckResourceAttr(address, "description", "Between the data centers"),
			resource.TestCheckResourceAttr(address, "comments", "Ordered"),
			resource.TestCheckTypeSetElemAttr(address, "tags.*", name),
		),
	}}
	steps = append(steps, importSteps(address, "tags")...)
	steps = append(steps, resource.TestStep{
		Config:           config(name+"-2", "tags = []"),
		ConfigPlanChecks: expectAction(address, plancheck.ResourceActionUpdate),
		Check: resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckResourceAttr(address, "cid", name+"-2"),
			resource.TestCheckResourceAttr(address, "status", "active"),
			resource.TestCheckNoResourceAttr(address, "provider_account"),
			resource.TestCheckNoResourceAttr(address, "tenant"),
			resource.TestCheckNoResourceAttr(address, "description"),
			resource.TestCheckNoResourceAttr(address, "comments"),
			resource.TestCheckResourceAttr(address, "tags.#", "0"),
		),
	})
	resource.Test(t, virtualCircuitTestCase(steps...))
}

// References by name stay as they are configured. The account number is looked up
// at the provider of the provider network: another provider has the same one.
func TestAccVirtualCircuitResource_references(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()

	const address = "netbox_virtual_circuit.test"
	name := testutil.RandomSlug("tf-test-vc-ref")
	testutil.NewCleanupResource(t).RegisterProviderCleanup(name + "-other")
	virtualCircuitCleanup(t, name)

	resource.Test(t, virtualCircuitTestCase(resource.TestStep{
		Config: fmt.Sprintf(virtualCircuitBase+`
resource "netbox_provider" "other" {
  name = "%[1]s-other"
  slug = "%[1]s-other"
}

resource "netbox_provider_account" "other" {
  circuit_provider = netbox_provider.other.id
  account          = %[1]q
}

resource "netbox_virtual_circuit" "test" {
  cid              = %[1]q
  provider_network = netbox_provider_network.test.name
  provider_account = netbox_provider_account.test.account
  type             = netbox_virtual_circuit_type.test.slug
  tenant           = netbox_tenant.test.slug

  depends_on = [netbox_provider_account.other]
}

data "netbox_virtual_circuit" "test" {
  id = netbox_virtual_circuit.test.id
}
`, name),
		Check: resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckResourceAttr(address, "provider_network", name),
			resource.TestCheckResourceAttr(address, "provider_account", name),
			resource.TestCheckResourceAttr(address, "type", name),
			resource.TestCheckResourceAttr(address, "tenant", name),
			resource.TestCheckResourceAttrPair("data.netbox_virtual_circuit.test", "provider_account", "netbox_provider_account.test", "id"),
		),
	}))
}

// A termination moves to another interface and virtual circuit in place.
func TestAccVirtualCircuitTerminationResource_full(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()

	const address = "netbox_virtual_circuit_termination.test"
	name := testutil.RandomSlug("tf-test-vcterm")
	virtualCircuitCleanup(t, name)
	virtualCircuitDeviceCleanup(t, name)

	config := func(circuit, interfaceName, attributes string) string {
		return fmt.Sprintf(virtualCircuitBase+virtualCircuitDevice+virtualCircuitInterfaces+`
resource "netbox_virtual_circuit" "a" {
  cid              = %[1]q
  provider_network = netbox_provider_network.test.id
  type             = netbox_virtual_circuit_type.test.id
}

resource "netbox_virtual_circuit" "b" {
  cid              = "%[1]s-2"
  provider_network = netbox_provider_network.test.id
  type             = netbox_virtual_circuit_type.test.id
}

resource "netbox_virtual_circuit_termination" "test" {
  virtual_circuit = netbox_virtual_circuit.%[2]s.id
  interface       = netbox_interface.%[3]s.id
  %[4]s

  # After the failed update of the last step, Terraform doesn't know that the
  # termination still uses the previous interface. NetBox can fail to delete that
  # one at the same time as the virtual circuit.
  depends_on = [netbox_interface.virtual, netbox_interface.lag, netbox_interface.bridge]
}
`, name, circuit, interfaceName, attributes)
	}
	full := `role        = "hub"
  description = "Head office"
  tags        = [netbox_tag.test.slug]`

	steps := []resource.TestStep{{
		Config: config("a", "virtual", full),
		Check: resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckResourceAttrPair(address, "virtual_circuit", "netbox_virtual_circuit.a", "id"),
			resource.TestCheckResourceAttrPair(address, "interface", "netbox_interface.virtual", "id"),
			resource.TestCheckResourceAttr(address, "role", "hub"),
			resource.TestCheckResourceAttr(address, "description", "Head office"),
			resource.TestCheckTypeSetElemAttr(address, "tags.*", name),
		),
	}}
	steps = append(steps, importSteps(address, "tags")...)
	steps = append(steps,
		resource.TestStep{
			Config:           config("b", "lag", "tags = []"),
			ConfigPlanChecks: expectAction(address, plancheck.ResourceActionUpdate),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttrPair(address, "virtual_circuit", "netbox_virtual_circuit.b", "id"),
				resource.TestCheckResourceAttrPair(address, "interface", "netbox_interface.lag", "id"),
				resource.TestCheckResourceAttr(address, "role", "peer"),
				resource.TestCheckNoResourceAttr(address, "description"),
				resource.TestCheckResourceAttr(address, "tags.#", "0"),
			),
		},
		resource.TestStep{
			Config: config("b", "bridge", `role = "spoke"`),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttrPair(address, "interface", "netbox_interface.bridge", "id"),
				resource.TestCheckResourceAttr(address, "role", "spoke"),
			),
		},
		resource.TestStep{
			Config:      config("b", "physical", ""),
			ExpectError: regexp.MustCompile(`terminated\s+only\s+to\s+virtual\s+interfaces`),
		},
	)
	resource.Test(t, virtualCircuitTestCase(steps...))
}

func TestAccVirtualCircuitResources_externalDeletion(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()

	for resourceType, body := range map[string]string{
		"netbox_virtual_circuit_type": "",
		"netbox_virtual_circuit": `
resource "netbox_virtual_circuit" "test" {
  cid              = %[1]q
  provider_network = netbox_provider_network.test.id
  type             = netbox_virtual_circuit_type.test.id
}
`,
		"netbox_virtual_circuit_termination": virtualCircuitDevice + virtualCircuitInterfaces + `
resource "netbox_virtual_circuit" "test" {
  cid              = %[1]q
  provider_network = netbox_provider_network.test.id
  type             = netbox_virtual_circuit_type.test.id
}

resource "netbox_virtual_circuit_termination" "test" {
  virtual_circuit = netbox_virtual_circuit.test.id
  interface       = netbox_interface.virtual.id
}
`,
	} {
		t.Run(resourceType, func(t *testing.T) {
			t.Parallel()
			name := testutil.RandomSlug("tf-test-vc-del")
			virtualCircuitCleanup(t, name)
			virtualCircuitDeviceCleanup(t, name)
			testutil.RunExternalDeletionTest(t, testutil.ExternalDeletionTestConfig{
				ResourceName: resourceType,
				Config:       func() string { return fmt.Sprintf(virtualCircuitBase+body, name) },
				DeleteFunc:   testutil.DeleteObjectOfType(t, resourceType),
				CheckDestroy: testutil.CheckVirtualCircuitsAndVLANTranslationDestroy,
			})
		})
	}
}

// A virtual circuit of the provider is a member of a circuit group.
func TestAccVirtualCircuitResource_circuitGroup(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()

	const address = "netbox_circuit_group_assignment.test"
	name := testutil.RandomSlug("tf-test-vc-group")
	virtualCircuitCleanup(t, name)
	testutil.NewCleanupResource(t).RegisterCircuitGroupCleanup(name)

	config := func(member string) string {
		return fmt.Sprintf(virtualCircuitBase+`
resource "netbox_virtual_circuit" "a" {
  cid              = %[1]q
  provider_network = netbox_provider_network.test.id
  type             = netbox_virtual_circuit_type.test.id
}

resource "netbox_virtual_circuit" "b" {
  cid              = "%[1]s-2"
  provider_network = netbox_provider_network.test.id
  type             = netbox_virtual_circuit_type.test.id
}

resource "netbox_circuit_group" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_circuit_group_assignment" "test" {
  group_id    = netbox_circuit_group.test.id
  member_type = "circuits.virtualcircuit"
  member_id   = netbox_virtual_circuit.%[2]s.id
  priority    = "primary"
}
`, name, member)
	}
	step := func(member string, action plancheck.ResourceActionType) resource.TestStep {
		return resource.TestStep{
			Config:           config(member),
			ConfigPlanChecks: expectAction(address, action),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(address, "member_type", "circuits.virtualcircuit"),
				resource.TestCheckResourceAttrPair(address, "member_id", "netbox_virtual_circuit."+member, "id"),
				resource.TestCheckNoResourceAttr(address, "circuit_id"),
			),
		}
	}
	resource.Test(t, virtualCircuitTestCase(
		step("a", plancheck.ResourceActionCreate),
		resource.TestStep{ResourceName: address, ImportState: true, ImportStateVerify: true},
		step("b", plancheck.ResourceActionUpdate),
	))
}

func TestAccVirtualCircuitResources_validationErrors(t *testing.T) {
	invalid := func(config, message string) testutil.ValidationErrorCase {
		return testutil.ValidationErrorCase{Config: func() string { return config }, ExpectedError: regexp.MustCompile(message)}
	}
	testutil.RunMultiValidationErrorTest(t, testutil.MultiValidationErrorTestConfig{
		TestCases: map[string]testutil.ValidationErrorCase{
			"type without slug": invalid(`resource "netbox_virtual_circuit_type" "test" { name = "a" }`, `The argument "slug" is required`),
			"type color": invalid(`resource "netbox_virtual_circuit_type" "test" {
  name  = "a"
  slug  = "a"
  color = "red"
}`, `hexadecimal|length must be`),
			"circuit without network": invalid(`resource "netbox_virtual_circuit" "test" {
  cid  = "a"
  type = "1"
}`, `The argument "provider_network" is required`),
			"termination role": invalid(`resource "netbox_virtual_circuit_termination" "test" {
  virtual_circuit = "1"
  interface       = "1"
  role            = "leaf"
}`, `value must be one of`),
			"termination interface name": invalid(`resource "netbox_virtual_circuit_termination" "test" {
  virtual_circuit = "1"
  interface       = "eth0"
}`, `must be a valid integer ID`),
		},
	})
}
