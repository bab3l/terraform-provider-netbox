package datasources_acceptance_tests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// Two provider networks have a virtual circuit with the same circuit ID.
func TestAccVirtualCircuitDataSources_lookups(t *testing.T) {
	t.Parallel()

	name := testutil.RandomSlug("tf-test-vc-ds")
	registerMACAddressDataSourceCleanup(t, name, name)
	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterTenantCleanup(name)
	cleanup.RegisterVirtualCircuitCleanup(name)
	cleanup.RegisterVirtualCircuitCleanup(name+"-2", name)

	objects := fmt.Sprintf(`
resource "netbox_provider" "a" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_provider" "b" {
  name = "%[1]s-2"
  slug = "%[1]s-2"
}

resource "netbox_provider_network" "a" {
  circuit_provider = netbox_provider.a.id
  name             = %[1]q
}

resource "netbox_provider_network" "b" {
  circuit_provider = netbox_provider.b.id
  name             = "%[1]s-2"
}

resource "netbox_provider_account" "a" {
  circuit_provider = netbox_provider.a.id
  account          = %[1]q
}

resource "netbox_tenant" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_virtual_circuit_type" "test" {
  name        = %[1]q
  slug        = %[1]q
  color       = "aa1409"
  description = "EVPN"
}

resource "netbox_virtual_circuit" "a" {
  cid              = %[1]q
  provider_network = netbox_provider_network.a.id
  provider_account = netbox_provider_account.a.id
  type             = netbox_virtual_circuit_type.test.id
  tenant           = netbox_tenant.test.id
  status           = "offline"
  description      = "First"
  comments         = "Comment"
}

resource "netbox_virtual_circuit" "b" {
  cid              = %[1]q
  provider_network = netbox_provider_network.b.id
  type             = netbox_virtual_circuit_type.test.id
}

resource "netbox_site" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_manufacturer" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_device_type" "test" {
  model        = %[1]q
  slug         = %[1]q
  manufacturer = netbox_manufacturer.test.id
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

resource "netbox_interface" "test" {
  device = netbox_device.test.id
  name   = "virtual"
  type   = "virtual"
}

resource "netbox_virtual_circuit_termination" "test" {
  virtual_circuit = netbox_virtual_circuit.a.id
  interface       = netbox_interface.test.id
  role            = "spoke"
  description     = "Branch"
}
`, name)

	const (
		circuitType = "data.netbox_virtual_circuit_type."
		circuit     = "data.netbox_virtual_circuit."
		termination = "data.netbox_virtual_circuit_termination."
	)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		CheckDestroy:             testutil.CheckVirtualCircuitsAndVLANTranslationDestroy,
		Steps: []resource.TestStep{
			{
				Config:      objects + "data \"netbox_virtual_circuit\" \"test\" {\n  id = 1\n  provider_network = 1\n}\n",
				ExpectError: regexp.MustCompile(`Invalid Attribute Combination`),
			},
			{
				Config: objects + `
data "netbox_virtual_circuit_type" "by_id" {
  id = netbox_virtual_circuit_type.test.id
}

data "netbox_virtual_circuit_type" "by_name" {
  name = netbox_virtual_circuit_type.test.name
}

data "netbox_virtual_circuit_type" "by_slug" {
  slug = netbox_virtual_circuit_type.test.slug
}

data "netbox_virtual_circuit" "by_id" {
  id = netbox_virtual_circuit.a.id
}

data "netbox_virtual_circuit" "by_cid" {
  cid              = netbox_virtual_circuit.b.cid
  provider_network = netbox_provider_network.b.name
}

data "netbox_virtual_circuit_termination" "by_id" {
  id = netbox_virtual_circuit_termination.test.id
}

data "netbox_virtual_circuit_termination" "by_interface" {
  interface = netbox_virtual_circuit_termination.test.interface
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(circuitType+"by_id", "name", name),
					resource.TestCheckResourceAttr(circuitType+"by_id", "slug", name),
					resource.TestCheckResourceAttr(circuitType+"by_id", "color", "aa1409"),
					resource.TestCheckResourceAttr(circuitType+"by_id", "description", "EVPN"),
					resource.TestCheckResourceAttr(circuitType+"by_id", "display_name", name),
					resource.TestCheckResourceAttrPair(circuitType+"by_name", "id", "netbox_virtual_circuit_type.test", "id"),
					resource.TestCheckResourceAttrPair(circuitType+"by_slug", "id", "netbox_virtual_circuit_type.test", "id"),

					resource.TestCheckResourceAttr(circuit+"by_id", "cid", name),
					resource.TestCheckResourceAttrPair(circuit+"by_id", "provider_network", "netbox_provider_network.a", "id"),
					resource.TestCheckResourceAttrPair(circuit+"by_id", "provider_account", "netbox_provider_account.a", "id"),
					resource.TestCheckResourceAttrPair(circuit+"by_id", "type", "netbox_virtual_circuit_type.test", "id"),
					resource.TestCheckResourceAttrPair(circuit+"by_id", "tenant", "netbox_tenant.test", "id"),
					resource.TestCheckResourceAttr(circuit+"by_id", "status", "offline"),
					resource.TestCheckResourceAttr(circuit+"by_id", "description", "First"),
					resource.TestCheckResourceAttr(circuit+"by_id", "comments", "Comment"),
					resource.TestCheckResourceAttrPair(circuit+"by_cid", "id", "netbox_virtual_circuit.b", "id"),
					resource.TestCheckResourceAttr(circuit+"by_cid", "provider_network", name+"-2"),
					resource.TestCheckNoResourceAttr(circuit+"by_cid", "provider_account"),
					resource.TestCheckNoResourceAttr(circuit+"by_cid", "tenant"),

					resource.TestCheckResourceAttrPair(termination+"by_id", "virtual_circuit", "netbox_virtual_circuit.a", "id"),
					resource.TestCheckResourceAttrPair(termination+"by_id", "interface", "netbox_interface.test", "id"),
					resource.TestCheckResourceAttr(termination+"by_id", "role", "spoke"),
					resource.TestCheckResourceAttr(termination+"by_id", "description", "Branch"),
					resource.TestCheckResourceAttrPair(termination+"by_interface", "id", "netbox_virtual_circuit_termination.test", "id"),
				),
			},
			{
				Config:      objects + fmt.Sprintf("data \"netbox_virtual_circuit\" \"test\" {\n  cid = %q\n  depends_on = [netbox_virtual_circuit.a, netbox_virtual_circuit.b]\n}\n", name),
				ExpectError: regexp.MustCompile(`More than one virtual circuit found`),
			},
			{
				Config:      objects + fmt.Sprintf("data \"netbox_virtual_circuit\" \"test\" {\n  cid = \"%s-missing\"\n}\n", name),
				ExpectError: regexp.MustCompile(`No virtual circuit found`),
			},
		},
	})
}

// The policy and rule data sources, and the policy in the interface data sources.
func TestAccVLANTranslationDataSources_lookups(t *testing.T) {
	t.Parallel()

	name, mac := testutil.RandomSlug("tf-test-vt-ds"), testutil.RandomMACAddress()
	testutil.NewCleanupResource(t).RegisterVLANTranslationPolicyCleanup(name)
	registerMACAddressDataSourceCleanup(t, name, name)

	objects := fmt.Sprintf(`
resource "netbox_vlan_translation_policy" "test" {
  name        = %q
  description = "Customer A"
}

resource "netbox_vlan_translation_rule" "b" {
  policy     = netbox_vlan_translation_policy.test.id
  local_vid  = 20
  remote_vid = 200
}

resource "netbox_vlan_translation_rule" "a" {
  policy      = netbox_vlan_translation_policy.test.id
  local_vid   = 10
  remote_vid  = 100
  description = "Voice"

  depends_on = [netbox_vlan_translation_rule.b]
}
`, name)
	const (
		policy = "data.netbox_vlan_translation_policy."
		rule   = "data.netbox_vlan_translation_rule."
	)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		CheckDestroy:             testutil.CheckVirtualCircuitsAndVLANTranslationDestroy,
		Steps: []resource.TestStep{
			{
				Config: objects + `
data "netbox_vlan_translation_policy" "by_id" {
  id         = netbox_vlan_translation_policy.test.id
  depends_on = [netbox_vlan_translation_rule.a]
}

data "netbox_vlan_translation_policy" "by_name" {
  name = netbox_vlan_translation_policy.test.name
}

data "netbox_vlan_translation_rule" "by_id" {
  id = netbox_vlan_translation_rule.a.id
}

data "netbox_vlan_translation_rule" "by_local_vid" {
  policy    = netbox_vlan_translation_policy.test.id
  local_vid = netbox_vlan_translation_rule.a.local_vid
}

data "netbox_vlan_translation_rule" "by_remote_vid" {
  policy     = netbox_vlan_translation_policy.test.name
  remote_vid = netbox_vlan_translation_rule.b.remote_vid
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(policy+"by_id", "name", name),
					resource.TestCheckResourceAttr(policy+"by_id", "description", "Customer A"),
					resource.TestCheckResourceAttr(policy+"by_id", "display_name", name),
					resource.TestCheckNoResourceAttr(policy+"by_id", "comments"),
					resource.TestCheckResourceAttr(policy+"by_id", "rules.#", "2"),
					resource.TestCheckResourceAttrPair(policy+"by_id", "rules.0.id", "netbox_vlan_translation_rule.a", "id"),
					resource.TestCheckResourceAttr(policy+"by_id", "rules.0.local_vid", "10"),
					resource.TestCheckResourceAttr(policy+"by_id", "rules.0.remote_vid", "100"),
					resource.TestCheckResourceAttr(policy+"by_id", "rules.0.description", "Voice"),
					resource.TestCheckResourceAttrPair(policy+"by_id", "rules.1.id", "netbox_vlan_translation_rule.b", "id"),
					resource.TestCheckResourceAttrPair(policy+"by_name", "id", "netbox_vlan_translation_policy.test", "id"),

					resource.TestCheckResourceAttrPair(rule+"by_id", "policy", "netbox_vlan_translation_policy.test", "id"),
					resource.TestCheckResourceAttr(rule+"by_id", "local_vid", "10"),
					resource.TestCheckResourceAttr(rule+"by_id", "remote_vid", "100"),
					resource.TestCheckResourceAttr(rule+"by_id", "description", "Voice"),
					resource.TestCheckResourceAttrPair(rule+"by_local_vid", "id", "netbox_vlan_translation_rule.a", "id"),
					resource.TestCheckResourceAttrPair(rule+"by_remote_vid", "id", "netbox_vlan_translation_rule.b", "id"),
					resource.TestCheckResourceAttr(rule+"by_remote_vid", "policy", name),
				),
			},
			{
				Config:      objects + "data \"netbox_vlan_translation_rule\" \"test\" {\n  policy = netbox_vlan_translation_policy.test.id\n  local_vid = 30\n}\n",
				ExpectError: regexp.MustCompile(`No VLAN translation rule found`),
			},
			{
				Config:      objects + "data \"netbox_vlan_translation_rule\" \"test\" {\n  policy = netbox_vlan_translation_policy.test.id\n}\n",
				ExpectError: regexp.MustCompile(`Invalid Attribute Combination`),
			},
			{
				// The policy of an interface, and interfaces by policy.
				Config: objects + macAddressDataSourceConfig(name, name, mac) + `
resource "netbox_interface" "translated" {
  device                  = netbox_device.test.id
  name                    = "translated"
  type                    = "virtual"
  vlan_translation_policy = netbox_vlan_translation_policy.test.id
}

resource "netbox_vm_interface" "translated" {
  virtual_machine         = netbox_virtual_machine.test.id
  name                    = "translated"
  vlan_translation_policy = netbox_vlan_translation_policy.test.id
}

data "netbox_interface" "translated" {
  id = netbox_interface.translated.id
}

data "netbox_interface" "none" {
  id = netbox_interface.test.id
}

data "netbox_vm_interface" "translated" {
  id = netbox_vm_interface.translated.id
}

data "netbox_vm_interface" "none" {
  id = netbox_vm_interface.test.id
}

data "netbox_interfaces" "by_policy_id" {
  filter {
    name   = "vlan_translation_policy_id"
    values = [netbox_vlan_translation_policy.test.id]
  }
  depends_on = [netbox_interface.translated]
}

data "netbox_interfaces" "by_policy" {
  filter {
    name   = "vlan_translation_policy"
    values = [netbox_vlan_translation_policy.test.name]
  }
  depends_on = [netbox_interface.translated]
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("data.netbox_interface.translated", "vlan_translation_policy", "netbox_vlan_translation_policy.test", "id"),
					resource.TestCheckNoResourceAttr("data.netbox_interface.none", "vlan_translation_policy"),
					resource.TestCheckResourceAttrPair("data.netbox_vm_interface.translated", "vlan_translation_policy", "netbox_vlan_translation_policy.test", "id"),
					resource.TestCheckNoResourceAttr("data.netbox_vm_interface.none", "vlan_translation_policy"),
					resource.TestCheckResourceAttr("data.netbox_interfaces.by_policy_id", "interfaces.#", "1"),
					resource.TestCheckResourceAttrPair("data.netbox_interfaces.by_policy_id", "interfaces.0.id", "netbox_interface.translated", "id"),
					resource.TestCheckResourceAttrPair("data.netbox_interfaces.by_policy_id", "interfaces.0.vlan_translation_policy", "netbox_vlan_translation_policy.test", "id"),
					resource.TestCheckResourceAttr("data.netbox_interfaces.by_policy", "interfaces.#", "1"),
				),
			},
		},
	})
}
