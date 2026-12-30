package resources_acceptance_tests

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/config"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// ownedPaths has the API path of every resource with an owner.
var ownedPaths = map[string]string{
	"netbox_circuit":              "circuits/circuits/",
	"netbox_circuit_group":        "circuits/circuit-groups/",
	"netbox_circuit_type":         "circuits/circuit-types/",
	"netbox_provider":             "circuits/providers/",
	"netbox_provider_account":     "circuits/provider-accounts/",
	"netbox_provider_network":     "circuits/provider-networks/",
	"netbox_virtual_circuit":      "circuits/virtual-circuits/",
	"netbox_virtual_circuit_type": "circuits/virtual-circuit-types/",

	"netbox_cable":                  "dcim/cables/",
	"netbox_cable_bundle":           "dcim/cable-bundles/",
	"netbox_console_port":           "dcim/console-ports/",
	"netbox_console_server_port":    "dcim/console-server-ports/",
	"netbox_cooling_feed":           "dcim/cooling-feeds/",
	"netbox_cooling_intake":         "dcim/cooling-intakes/",
	"netbox_cooling_outflow":        "dcim/cooling-outflows/",
	"netbox_cooling_source":         "dcim/cooling-sources/",
	"netbox_device":                 "dcim/devices/",
	"netbox_device_bay":             "dcim/device-bays/",
	"netbox_device_role":            "dcim/device-roles/",
	"netbox_device_type":            "dcim/device-types/",
	"netbox_front_port":             "dcim/front-ports/",
	"netbox_interface":              "dcim/interfaces/",
	"netbox_inventory_item":         "dcim/inventory-items/",
	"netbox_inventory_item_role":    "dcim/inventory-item-roles/",
	"netbox_location":               "dcim/locations/",
	"netbox_mac_address":            "dcim/mac-addresses/",
	"netbox_manufacturer":           "dcim/manufacturers/",
	"netbox_module":                 "dcim/modules/",
	"netbox_module_bay":             "dcim/module-bays/",
	"netbox_module_bay_type":        "dcim/module-bay-types/",
	"netbox_module_type":            "dcim/module-types/",
	"netbox_module_type_profile":    "dcim/module-type-profiles/",
	"netbox_platform":               "dcim/platforms/",
	"netbox_power_feed":             "dcim/power-feeds/",
	"netbox_power_outlet":           "dcim/power-outlets/",
	"netbox_power_panel":            "dcim/power-panels/",
	"netbox_power_port":             "dcim/power-ports/",
	"netbox_rack":                   "dcim/racks/",
	"netbox_rack_group":             "dcim/rack-groups/",
	"netbox_rack_reservation":       "dcim/rack-reservations/",
	"netbox_rack_role":              "dcim/rack-roles/",
	"netbox_rack_type":              "dcim/rack-types/",
	"netbox_rear_port":              "dcim/rear-ports/",
	"netbox_region":                 "dcim/regions/",
	"netbox_site":                   "dcim/sites/",
	"netbox_site_group":             "dcim/site-groups/",
	"netbox_virtual_chassis":        "dcim/virtual-chassis/",
	"netbox_virtual_device_context": "dcim/virtual-device-contexts/",

	"netbox_config_context":          "extras/config-contexts/",
	"netbox_config_context_profile":  "extras/config-context-profiles/",
	"netbox_config_template":         "extras/config-templates/",
	"netbox_custom_field":            "extras/custom-fields/",
	"netbox_custom_field_choice_set": "extras/custom-field-choice-sets/",
	"netbox_custom_link":             "extras/custom-links/",
	"netbox_event_rule":              "extras/event-rules/",
	"netbox_export_template":         "extras/export-templates/",
	"netbox_webhook":                 "extras/webhooks/",

	"netbox_aggregate":               "ipam/aggregates/",
	"netbox_asn":                     "ipam/asns/",
	"netbox_asn_range":               "ipam/asn-ranges/",
	"netbox_available_ip_address":    "ipam/ip-addresses/",
	"netbox_available_prefix":        "ipam/prefixes/",
	"netbox_available_vlan":          "ipam/vlans/",
	"netbox_fhrp_group":              "ipam/fhrp-groups/",
	"netbox_ip_address":              "ipam/ip-addresses/",
	"netbox_ip_range":                "ipam/ip-ranges/",
	"netbox_prefix":                  "ipam/prefixes/",
	"netbox_rir":                     "ipam/rirs/",
	"netbox_role":                    "ipam/roles/",
	"netbox_route_target":            "ipam/route-targets/",
	"netbox_service":                 "ipam/services/",
	"netbox_service_template":        "ipam/service-templates/",
	"netbox_vlan":                    "ipam/vlans/",
	"netbox_vlan_group":              "ipam/vlan-groups/",
	"netbox_vlan_translation_policy": "ipam/vlan-translation-policies/",
	"netbox_vrf":                     "ipam/vrfs/",

	"netbox_contact":       "tenancy/contacts/",
	"netbox_contact_group": "tenancy/contact-groups/",
	"netbox_contact_role":  "tenancy/contact-roles/",
	"netbox_tenant":        "tenancy/tenants/",
	"netbox_tenant_group":  "tenancy/tenant-groups/",

	"netbox_cluster":              "virtualization/clusters/",
	"netbox_cluster_group":        "virtualization/cluster-groups/",
	"netbox_cluster_type":         "virtualization/cluster-types/",
	"netbox_virtual_disk":         "virtualization/virtual-disks/",
	"netbox_virtual_machine":      "virtualization/virtual-machines/",
	"netbox_virtual_machine_type": "virtualization/virtual-machine-types/",
	"netbox_vm_interface":         "virtualization/interfaces/",

	"netbox_ike_policy":     "vpn/ike-policies/",
	"netbox_ike_proposal":   "vpn/ike-proposals/",
	"netbox_ipsec_policy":   "vpn/ipsec-policies/",
	"netbox_ipsec_profile":  "vpn/ipsec-profiles/",
	"netbox_ipsec_proposal": "vpn/ipsec-proposals/",
	"netbox_l2vpn":          "vpn/l2vpns/",
	"netbox_tunnel":         "vpn/tunnels/",
	"netbox_tunnel_group":   "vpn/tunnel-groups/",

	"netbox_wireless_lan":       "wireless/wireless-lans/",
	"netbox_wireless_lan_group": "wireless/wireless-lan-groups/",
	"netbox_wireless_link":      "wireless/wireless-links/",
}

// ownedNamed and ownedSlugged are objects that need nothing but a name, or a
// name and a slug.
var (
	ownedNamed = map[string][]string{
		"dcim":     {"netbox_module_type_profile", "netbox_virtual_chassis"},
		"dcim 4.6": {"netbox_cable_bundle"},
		"extras":   {"netbox_config_context_profile"},
		"ipam":     {"netbox_vlan_translation_policy", "netbox_vrf"},
		"tenancy":  {"netbox_contact"},
	}
	ownedSlugged = map[string][]string{
		"circuits": {"netbox_circuit_group", "netbox_circuit_type", "netbox_provider", "netbox_virtual_circuit_type"},
		"dcim": {
			"netbox_device_role", "netbox_inventory_item_role", "netbox_manufacturer", "netbox_platform", "netbox_rack_role",
			"netbox_region", "netbox_site", "netbox_site_group",
		},
		"dcim 4.6":           {"netbox_rack_group"},
		"dcim 4.7":           {"netbox_module_bay_type"},
		"ipam":               {"netbox_rir", "netbox_role", "netbox_vlan_group"},
		"tenancy":            {"netbox_contact_group", "netbox_contact_role", "netbox_tenant", "netbox_tenant_group"},
		"virtualization":     {"netbox_cluster_group", "netbox_cluster_type"},
		"virtualization 4.6": {"netbox_virtual_machine_type"},
		"vpn":                {"netbox_tunnel_group"},
		"wireless":           {"netbox_wireless_lan_group"},
	}
)

const ownedDevice = `
resource "netbox_manufacturer" "support" {
  name = var.name
  slug = var.name
}

resource "netbox_device_type" "support" {
  manufacturer = netbox_manufacturer.support.id
  model        = var.name
  slug         = var.name
}

resource "netbox_device_role" "support" {
  name = var.name
  slug = var.name
}

resource "netbox_site" "support" {
  name = var.name
  slug = var.name
}

resource "netbox_device" "support" {
  name        = var.name
  device_type = netbox_device_type.support.id
  role        = netbox_device_role.support.id
  site        = netbox_site.support.id
}
`

// ownedObjects are the other objects, by app and the release that added them.
// COMMON stands for the attributes that every object to test has. The support
// objects have no owner.
var ownedObjects = map[string]string{
	"circuits": `
resource "netbox_circuit" "test" {
  cid              = var.name
  circuit_provider = netbox_provider.test.id
  type             = netbox_circuit_type.test.id
  COMMON
}

resource "netbox_provider_account" "test" {
  account          = var.name
  circuit_provider = netbox_provider.test.id
  COMMON
}

resource "netbox_provider_network" "test" {
  name             = var.name
  circuit_provider = netbox_provider.test.id
  COMMON
}

resource "netbox_virtual_circuit" "test" {
  cid              = var.name
  provider_network = netbox_provider_network.test.id
  type             = netbox_virtual_circuit_type.test.id
  COMMON
}
`,
	"dcim": `
resource "netbox_device_type" "test" {
  manufacturer   = netbox_manufacturer.test.id
  model          = var.name
  slug           = var.name
  subdevice_role = "parent"
  COMMON
}

resource "netbox_device" "test" {
  name        = var.name
  device_type = netbox_device_type.test.id
  role        = netbox_device_role.test.id
  site        = netbox_site.test.id
  COMMON
}

resource "netbox_interface" "test" {
  device = netbox_device.test.id
  name   = "test"
  type   = "1000base-t"
  COMMON
}

resource "netbox_interface" "support" {
  device = netbox_device.test.id
  name   = "support"
  type   = "1000base-t"
}

resource "netbox_cable" "test" {
  a_terminations = [{ object_type = "dcim.interface", object_id = netbox_interface.test.id }]
  b_terminations = [{ object_type = "dcim.interface", object_id = netbox_interface.support.id }]
  COMMON
}

resource "netbox_console_port" "test" {
  device = netbox_device.test.id
  name   = "test"
  COMMON
}

resource "netbox_console_server_port" "test" {
  device = netbox_device.test.id
  name   = "test"
  COMMON
}

resource "netbox_device_bay" "test" {
  device = netbox_device.test.id
  name   = "test"
  COMMON
}

resource "netbox_rear_port" "test" {
  device = netbox_device.test.id
  name   = "test"
  type   = "8p8c"
  COMMON
}

resource "netbox_front_port" "test" {
  device     = netbox_device.test.id
  name       = "test"
  type       = "8p8c"
  rear_ports = [{ position = 1, rear_port = netbox_rear_port.test.id, rear_port_position = 1 }]
  COMMON
}

resource "netbox_inventory_item" "test" {
  device = netbox_device.test.id
  name   = "test"
  COMMON
}

resource "netbox_location" "test" {
  name = var.name
  slug = var.name
  site = netbox_site.test.id
  COMMON
}

resource "netbox_mac_address" "test" {
  mac_address = var.mac_address
  COMMON
}

resource "netbox_module_bay" "test" {
  device = netbox_device.test.id
  name   = "test"
  COMMON
}

resource "netbox_module_type" "test" {
  manufacturer = netbox_manufacturer.test.id
  model        = var.name
  COMMON
}

resource "netbox_module" "test" {
  device      = netbox_device.test.id
  module_bay  = netbox_module_bay.test.id
  module_type = netbox_module_type.test.id
  COMMON
}

resource "netbox_power_panel" "test" {
  name = var.name
  site = netbox_site.test.id
  COMMON
}

resource "netbox_power_feed" "test" {
  name        = var.name
  power_panel = netbox_power_panel.test.id
  COMMON
}

resource "netbox_power_port" "test" {
  device = netbox_device.test.id
  name   = "test"
  COMMON
}

resource "netbox_power_outlet" "test" {
  device = netbox_device.test.id
  name   = "test"
  COMMON
}

resource "netbox_rack" "test" {
  name = var.name
  site = netbox_site.test.id
  COMMON
}

data "netbox_user" "admin" {
  username = "admin"
}

resource "netbox_rack_reservation" "test" {
  rack  = netbox_rack.test.id
  units = [1]
  user  = data.netbox_user.admin.id
  COMMON
}

resource "netbox_rack_type" "test" {
  manufacturer = netbox_manufacturer.test.id
  model        = var.name
  slug         = var.name
  form_factor  = "4-post-cabinet"
  COMMON
}

resource "netbox_virtual_device_context" "test" {
  device = netbox_device.test.id
  name   = "test"
  status = "active"
  COMMON
}
`,
	"dcim 4.6": "",
	"dcim 4.7": ownedDevice + `
resource "netbox_cooling_source" "test" {
  name = var.name
  site = netbox_site.support.id
  type = "cooling-tower"
  COMMON
}

resource "netbox_cooling_feed" "test" {
  name           = var.name
  cooling_source = netbox_cooling_source.test.id
  COMMON
}

resource "netbox_cooling_intake" "test" {
  device = netbox_device.support.id
  name   = "test"
  COMMON
}

resource "netbox_cooling_outflow" "test" {
  device = netbox_device.support.id
  name   = "test"
  COMMON
}
`,
	"extras": `
resource "netbox_config_context" "test" {
  name = var.name
  data = jsonencode({ a = 1 })
  # Without an assignment it would apply to every device.
  tenants = [netbox_tenant.support.id]
  COMMON
}

resource "netbox_tenant" "support" {
  name = var.name
  slug = var.name
}

resource "netbox_config_template" "test" {
  name          = var.name
  template_code = "test"
  COMMON
}

# No other test uses this object type.
resource "netbox_custom_field" "test" {
  name         = replace(var.name, "-", "_")
  object_types = ["vpn.tunneltermination"]
  type         = "text"
  COMMON
}

resource "netbox_custom_field_choice_set" "test" {
  name          = var.name
  extra_choices = [{ value = "a", label = "A" }]
  COMMON
}

# It has no description.
resource "netbox_custom_link" "test" {
  name         = var.name
  object_types = ["vpn.tunneltermination"]
  link_text    = var.description
  link_url     = "https://example.com/"
  owner        = var.owner
}

resource "netbox_event_rule" "test" {
  name               = var.name
  enabled            = false
  object_types       = ["vpn.tunneltermination"]
  event_types        = ["object_created"]
  action_type        = "webhook"
  action_object_type = "extras.webhook"
  action_object_id   = netbox_webhook.test.id
  COMMON
}

resource "netbox_export_template" "test" {
  name          = var.name
  object_types  = ["vpn.tunnel"]
  template_code = "test"
  COMMON
}

resource "netbox_webhook" "test" {
  name        = var.name
  payload_url = "https://example.com/"
  COMMON
}
`,
	"ipam": ownedDevice + `
resource "netbox_aggregate" "test" {
  prefix = cidrsubnet("fd42::/16", 32, var.number)
  rir    = netbox_rir.test.id
  COMMON
}

resource "netbox_asn" "test" {
  asn = 4200000000 + var.number
  rir = netbox_rir.test.id
  COMMON
}

resource "netbox_asn_range" "test" {
  name  = var.name
  slug  = var.name
  rir   = netbox_rir.test.id
  start = 4200000000 + var.number
  end   = 4200000001 + var.number
  COMMON
}

resource "netbox_fhrp_group" "test" {
  name     = var.name
  group_id = 1
  protocol = "vrrp3"
  COMMON
}

resource "netbox_prefix" "test" {
  prefix = "192.0.2.0/24"
  vrf    = netbox_vrf.test.id
  COMMON
}

resource "netbox_ip_address" "test" {
  address = "198.51.100.1/24"
  vrf     = netbox_vrf.test.id
  COMMON
}

resource "netbox_ip_range" "test" {
  start_address = "198.51.100.10"
  end_address   = "198.51.100.20"
  vrf           = netbox_vrf.test.id
  COMMON
}

resource "netbox_available_ip_address" "test" {
  prefix_id = netbox_prefix.support.id
  COMMON
}

resource "netbox_prefix" "support" {
  prefix = "203.0.113.0/24"
  vrf    = netbox_vrf.test.id
}

resource "netbox_available_prefix" "test" {
  parent_prefix_id = netbox_prefix.test.id
  prefix_length    = 28
  COMMON
}

resource "netbox_available_vlan" "test" {
  name  = "available"
  group = netbox_vlan_group.test.id
  COMMON
}

resource "netbox_vlan" "test" {
  name = var.name
  vid  = 4000
  COMMON
}

resource "netbox_route_target" "test" {
  name = "65000:${var.number}"
  COMMON
}

resource "netbox_service" "test" {
  name     = var.name
  device   = netbox_device.support.id
  protocol = "tcp"
  ports    = [80]
  COMMON
}

resource "netbox_service_template" "test" {
  name     = var.name
  protocol = "tcp"
  ports    = [80]
  COMMON
}
`,
	"tenancy": "",
	"virtualization": `
resource "netbox_cluster" "test" {
  name = var.name
  type = netbox_cluster_type.test.id
  COMMON
}

resource "netbox_virtual_machine" "test" {
  name    = var.name
  cluster = netbox_cluster.test.id
  COMMON
}

resource "netbox_virtual_disk" "test" {
  virtual_machine = netbox_virtual_machine.test.id
  name            = "test"
  size            = 1000
  COMMON
}

resource "netbox_vm_interface" "test" {
  virtual_machine = netbox_virtual_machine.test.id
  name            = "test"
  COMMON
}
`,
	"virtualization 4.6": "",
	"vpn": `
resource "netbox_ike_proposal" "test" {
  name                  = var.name
  authentication_method = "preshared-keys"
  encryption_algorithm  = "aes-256-cbc"
  group                 = 14
  COMMON
}

resource "netbox_ike_policy" "test" {
  name      = var.name
  version   = 2
  proposals = [netbox_ike_proposal.test.id]
  COMMON
}

resource "netbox_ipsec_proposal" "test" {
  name                 = var.name
  encryption_algorithm = "aes-256-cbc"
  COMMON
}

resource "netbox_ipsec_policy" "test" {
  name      = var.name
  proposals = [netbox_ipsec_proposal.test.id]
  COMMON
}

resource "netbox_ipsec_profile" "test" {
  name         = var.name
  mode         = "esp"
  ike_policy   = netbox_ike_policy.test.id
  ipsec_policy = netbox_ipsec_policy.test.id
  COMMON
}

resource "netbox_l2vpn" "test" {
  name = var.name
  slug = var.name
  type = "vxlan"
  COMMON
}

resource "netbox_tunnel" "test" {
  name          = var.name
  encapsulation = "gre"
  COMMON
}
`,
	"wireless": ownedDevice + `
resource "netbox_interface" "support" {
  device = netbox_device.support.id
  name   = "wlan0"
  type   = "ieee802.11ax"
}

resource "netbox_interface" "other" {
  device = netbox_device.support.id
  name   = "wlan1"
  type   = "ieee802.11ax"
}

resource "netbox_wireless_lan" "test" {
  ssid = substr(var.name, 0, 32)
  COMMON
}

resource "netbox_wireless_link" "test" {
  interface_a = netbox_interface.support.id
  interface_b = netbox_interface.other.id
  COMMON
}
`,
}

const ownedVariables = `
variable "name" {
  type = string
}

variable "number" {
  type = number
}

variable "mac_address" {
  type = string
}

variable "description" {
  type = string
}

variable "owner" {
  type    = string
  default = null
}

variable "ids" {
  type    = map(string)
  default = {}
}
`

var resourceHeader = regexp.MustCompile(`(?m)^resource "(\w+)" "(\w+)"`)

func ownedConfig(group string) string {
	var config strings.Builder
	for _, resourceType := range ownedNamed[group] {
		fmt.Fprintf(&config, "\nresource %q \"test\" {\n  name = var.name\n  COMMON\n}\n", resourceType)
	}
	for _, resourceType := range ownedSlugged[group] {
		fmt.Fprintf(&config, "\nresource %q \"test\" {\n  name = var.name\n  slug = var.name\n  COMMON\n}\n", resourceType)
	}
	config.WriteString(ownedObjects[group])
	return strings.ReplaceAll(config.String(), "COMMON", "description = var.description\n  owner       = var.owner")
}

// ownedTest has the objects of one group in one configuration.
type ownedTest struct {
	t      *testing.T
	name   string
	config string
	// all are the addresses in the configuration, and tested those with an owner.
	all, tested []string
	owners      [2]int64
	ids         map[string]string
	variables   config.Variables
}

func newOwnedTest(t *testing.T, group string) *ownedTest {
	o := &ownedTest{t: t, name: testutil.RandomSlug("tf-test-own"), config: ownedConfig(group), ids: map[string]string{}}
	for _, match := range resourceHeader.FindAllStringSubmatch(o.config, -1) {
		address := match[1] + "." + match[2]
		o.all = append(o.all, address)
		if match[2] == "test" {
			o.tested = append(o.tested, address)
		}
	}
	for i := range o.owners {
		o.owners[i] = createInNetBox(t, "users/owners/", map[string]any{"name": o.ownerName(i), "group": nil})
	}
	t.Cleanup(o.deleteLeftOvers)
	o.variables = config.Variables{
		"name":        config.StringVariable(o.name),
		"number":      config.IntegerVariable(acctest.RandIntRange(1000, 65000)),
		"mac_address": config.StringVariable(testutil.RandomMACAddress()),
	}
	return o
}

// deleteLeftOvers is for a test that fails between forgetting the objects and
// importing them again. An object can only go after those that need it.
func (o *ownedTest) deleteLeftOvers() {
	for remaining := len(o.ids); o.t.Failed() && remaining > 0; {
		for address, id := range o.ids {
			if status, _, err := netboxAPI("DELETE", o.path(address)+id+"/", nil); err == nil || status == http.StatusNotFound {
				delete(o.ids, address)
			}
		}
		if len(o.ids) == remaining {
			o.t.Logf("cleanup: %v are left in NetBox", o.ids)
			return
		}
		remaining = len(o.ids)
	}
}

func (o *ownedTest) ownerName(i int) string { return fmt.Sprintf("%s-%d", o.name, i) }
func (o *ownedTest) ownerID(i int) string   { return fmt.Sprint(o.owners[i]) }

const noOwner = -1

// step applies the configuration with an owner, or without one if it is empty,
// and expects the action for every object. NetBox must then have the owner want,
// and the state the value inState.
func (o *ownedTest) step(owner, description string, action plancheck.ResourceActionType, want int, inState string) resource.TestStep {
	step := resource.TestStep{Config: ownedVariables + o.config, ConfigVariables: maps.Clone(o.variables)}
	step.ConfigVariables["description"] = config.StringVariable(description)
	if owner != "" {
		step.ConfigVariables["owner"] = config.StringVariable(owner)
	}
	checks := []resource.TestCheckFunc{o.checkNetBox(want)}
	for _, address := range o.tested {
		step.ConfigPlanChecks.PreApply = append(step.ConfigPlanChecks.PreApply, plancheck.ExpectResourceAction(address, action))
		if want == noOwner {
			checks = append(checks, resource.TestCheckNoResourceAttr(address, "owner"))
		} else {
			checks = append(checks, resource.TestCheckResourceAttr(address, "owner", inState))
		}
	}
	step.Check = resource.ComposeAggregateTestCheckFunc(checks...)
	return step
}

// path returns the API path of the objects like the one with an address.
func (o *ownedTest) path(address string) string {
	resourceType, _, _ := strings.Cut(address, ".")
	return ownedPaths[resourceType]
}

func (o *ownedTest) checkNetBox(want int) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		for _, address := range o.all {
			o.ids[address] = s.RootModule().Resources[address].Primary.ID
		}
		var wrong []string
		for _, address := range o.tested {
			_, object, err := netboxAPI("GET", o.path(address)+o.ids[address]+"/", nil)
			if err != nil {
				return err
			}
			got, ok := object["owner"].(map[string]any)
			switch {
			case want == noOwner && object["owner"] != nil,
				want != noOwner && (!ok || int64(got["id"].(float64)) != o.owners[want]):
				wrong = append(wrong, fmt.Sprintf("%s has owner %v", address, object["owner"]))
			}
		}
		if len(wrong) > 0 {
			return fmt.Errorf("NetBox has other owners than %d:\n%s", want, strings.Join(wrong, "\n"))
		}
		return nil
	}
}

// outside sets the owner of every object outside Terraform before the step.
func (o *ownedTest) outside(i int, step resource.TestStep) resource.TestStep {
	step.PreConfig = func() {
		for _, address := range o.tested {
			if _, _, err := netboxAPI("PATCH", o.path(address)+o.ids[address]+"/", map[string]any{"owner": o.owners[i]}); err != nil {
				o.t.Fatal(err)
			}
		}
	}
	return step
}

// withDataSources adds the data source of every object to a step.
func (o *ownedTest) withDataSources(owner int, step resource.TestStep) resource.TestStep {
	dataSources := providerSchemas(o.t).DataSourceSchemas
	checks := []resource.TestCheckFunc{step.Check}
	for _, address := range o.tested {
		resourceType, _, _ := strings.Cut(address, ".")
		if dataSources[resourceType] == nil {
			continue
		}
		step.Config += fmt.Sprintf("\ndata %[1]q \"test\" {\n  id = %[1]s.test.id\n}\n", resourceType)
		checks = append(checks,
			resource.TestCheckResourceAttr("data."+address, "owner", o.ownerName(owner)),
			resource.TestCheckResourceAttr("data."+address, "owner_id", o.ownerID(owner)))
	}
	for query, resourceType := range map[string]string{
		"netbox_devices": "netbox_device", "netbox_interfaces": "netbox_interface", "netbox_ip_addresses": "netbox_ip_address",
		"netbox_prefixes": "netbox_prefix", "netbox_virtual_machines": "netbox_virtual_machine",
	} {
		if !slices.Contains(o.tested, resourceType+".test") {
			continue
		}
		step.Config += fmt.Sprintf(`
data %q "test" {
  filter {
    name   = "owner"
    values = [%q]
  }
  depends_on = [%s]
}
`, query, o.ownerName(owner), strings.Join(o.tested, ", "))
		found := 0
		for _, address := range o.tested {
			if o.path(address) == ownedPaths[resourceType] {
				found++ // An available_* resource has the same objects.
			}
		}
		checks = append(checks, resource.TestCheckResourceAttr("data."+query+".test", "ids.#", fmt.Sprint(found)))
	}
	step.Check = resource.ComposeAggregateTestCheckFunc(checks...)
	return step
}

// forget removes every object from the state, but not from NetBox.
func (o *ownedTest) forget() resource.TestStep {
	step := resource.TestStep{Config: ownedVariables, ConfigVariables: maps.Clone(o.variables)}
	step.ConfigVariables["description"] = config.StringVariable("")
	for _, address := range o.all {
		step.Config += fmt.Sprintf("\nremoved {\n  from = %s\n  lifecycle {\n    destroy = false\n  }\n}\n", address)
	}
	return step
}

// importDiffers are resources whose import doesn't read everything from NetBox
// as it is configured, so that the next apply updates them.
var importDiffers = map[string]string{
	"netbox_available_ip_address.test": "NetBox doesn't store where an address was allocated from",
	"netbox_available_prefix.test":     "NetBox doesn't store where a prefix was allocated from",
}

// importStep imports every object, with a configuration without an owner. want is
// the owner that they have in NetBox.
func (o *ownedTest) importStep(description string, want int) resource.TestStep {
	step := o.step("", description, plancheck.ResourceActionNoop, want, o.ownerID(want))
	for _, address := range o.all {
		step.Config += fmt.Sprintf("\nimport {\n  to = %[1]s\n  id = var.ids[%[1]q]\n}\n", address)
	}
	for i, address := range o.tested {
		if importDiffers[address] != "" {
			step.ConfigPlanChecks.PreApply[i] = plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate)
		}
	}
	step.PreConfig = func() {
		ids := map[string]config.Variable{}
		for address, id := range o.ids {
			ids[address] = config.StringVariable(id)
		}
		step.ConfigVariables["ids"] = config.MapVariable(ids)
	}
	return step
}

func providerSchemas(t *testing.T) *tfprotov6.GetProviderSchemaResponse {
	t.Helper()
	server, err := testutil.TestAccProtoV6ProviderFactories["netbox"]()
	if err != nil {
		t.Fatal(err)
	}
	schemas, err := server.GetProviderSchema(context.Background(), &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	return schemas
}

// TestAccOwner tests the owner of every object that can have one. One
// configuration has all objects of an app, so that the test stays short.
func TestAccOwner(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()

	missing := map[string]bool{}
	for resourceType, schema := range providerSchemas(t).ResourceSchemas {
		for _, attribute := range schema.Block.Attributes {
			if attribute.Name == "owner" {
				missing[resourceType] = true
			}
		}
	}
	for group := range ownedObjects {
		for _, match := range resourceHeader.FindAllStringSubmatch(ownedConfig(group), -1) {
			if match[2] == "test" {
				delete(missing, match[1])
			}
		}
	}
	delete(missing, "netbox_custom_object") // It needs a plugin: see TestAccCustomObject_ownerAndContext.
	for resourceType := range missing {
		t.Errorf("%s has an owner, but isn't tested", resourceType)
	}

	const (
		create = plancheck.ResourceActionCreate
		noop   = plancheck.ResourceActionNoop
		update = plancheck.ResourceActionUpdate
	)
	for group := range ownedObjects {
		minor := 5 // NetBox 4.5 added owners.
		if _, release, ok := strings.Cut(group, " 4."); ok {
			minor = int(release[0] - '0')
		}
		t.Run(group, func(t *testing.T) {
			testutil.SkipNetBoxBefore(t, 4, minor, "the objects or their owners don't exist")
			t.Parallel()
			o := newOwnedTest(t, group)
			first, second := o.ownerID(0), o.ownerID(1)
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{
					o.step(first, "one", create, 0, first),
					o.outside(1, o.step(first, "one", update, 0, first)),
					o.withDataSources(1, o.step(o.ownerName(1), "one", update, 1, o.ownerName(1))),
					o.step("", "one", update, noOwner, ""),
					// An owner that somebody else sets isn't Terraform's, and stays.
					o.outside(0, o.step("", "one", noop, 0, first)),
					o.step("", "two", update, 0, first),
					o.forget(),
					o.importStep("two", 0),
					o.step(second, "two", update, 1, second),
				},
			})
		})
	}
}

func TestAccOwner_unsupportedRelease(t *testing.T) {
	testutil.TestAccPreCheck(t)
	configs := map[string]string{}
	for _, resourceType := range slices.Concat(ownedSlugged["dcim"], ownedSlugged["circuits"], ownedNamed["ipam"]) {
		slug := "\n  slug = \"test\""
		if slices.Contains(ownedNamed["ipam"], resourceType) {
			slug = ""
		}
		configs[resourceType] = fmt.Sprintf("resource %q \"test\" {\n  name = \"test\"%s\n  owner = \"1\"\n}\n", resourceType, slug)
	}
	configs["query filter"] = "data \"netbox_devices\" \"test\" {\n  filter {\n    name   = \"owner\"\n    values = [\"test\"]\n  }\n}\n"
	testutil.TestUnsupportedRelease(t, netboxversion.Owners, configs)
}
