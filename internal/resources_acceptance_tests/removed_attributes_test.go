package resources_acceptance_tests

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// removedAttributesDevice is formatted with a name and more device attributes.
const removedAttributesDevice = `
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
%[2]s}
`

// Removing these attributes from the configuration used to fail with "Provider
// produced inconsistent result after apply", or leave the value in NetBox
// without saying so. TestOptionalAttributes checks every resource against a fake
// NetBox; this checks that NetBox accepts how the fields are cleared.
func TestAccRemovedAttributesAreCleared(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()

	interfaces := strings.ReplaceAll(removedAttributesDevice, "%[2]s", "") + `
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
`

	tests := map[string]struct {
		address, path string
		// config is formatted with a name and the attributes.
		config string
		// attributes are removed in the second step.
		attributes string
		// cleared are the API fields that must be empty then.
		cleared []string
	}{
		"L2VPN": {
			address: "netbox_l2vpn.test", path: "vpn/l2vpns/",
			config:     "resource \"netbox_l2vpn\" \"test\" {\n  name = %[1]q\n  slug = %[1]q\n  type = \"vxlan\"\n%[2]s}\n",
			attributes: "  description = \"a\"\n  comments = \"b\"\n",
			cleared:    []string{"description", "comments"},
		},
		"route target": {
			address: "netbox_route_target.test", path: "ipam/route-targets/",
			config:     "resource \"netbox_route_target\" \"test\" {\n  name = substr(%[1]q, -20, -1)\n%[2]s}\n",
			attributes: "  description = \"a\"\n  comments = \"b\"\n",
			cleared:    []string{"description", "comments"},
		},
		"VLAN": {
			address: "netbox_vlan.test", path: "ipam/vlans/",
			config:     "resource \"netbox_vlan\" \"test\" {\n  name = %[1]q\n  vid = 100\n%[2]s}\n",
			attributes: "  description = \"a\"\n  comments = \"b\"\n",
			cleared:    []string{"description", "comments"},
		},
		"VLAN group": {
			address: "netbox_vlan_group.test", path: "ipam/vlan-groups/",
			config:     "resource \"netbox_site\" \"test\" {\n  name = %[1]q\n  slug = %[1]q\n}\n\nresource \"netbox_vlan_group\" \"test\" {\n  name = %[1]q\n  slug = %[1]q\n%[2]s}\n",
			attributes: "  description = \"a\"\n  scope_type = \"dcim.site\"\n  scope_id = netbox_site.test.id\n",
			cleared:    []string{"description", "scope_type", "scope_id"},
		},
		"virtual machine": {
			address: "netbox_virtual_machine.test", path: "virtualization/virtual-machines/",
			config:     "resource \"netbox_site\" \"test\" {\n  name = %[1]q\n  slug = %[1]q\n}\n\nresource \"netbox_virtual_machine\" \"test\" {\n  name = %[1]q\n  site = netbox_site.test.id\n%[2]s}\n",
			attributes: "  serial = \"a\"\n",
			cleared:    []string{"serial"},
		},
		"IKE policy": {
			address: "netbox_ike_policy.test", path: "vpn/ike-policies/",
			config:     "resource \"netbox_ike_policy\" \"test\" {\n  name = %[1]q\n  version = 2\n%[2]s}\n",
			attributes: "  preshared_key = \"a\"\n",
			cleared:    []string{"preshared_key"},
		},
		"FHRP group": {
			address: "netbox_fhrp_group.test", path: "ipam/fhrp-groups/",
			config:     fmt.Sprintf("resource \"netbox_fhrp_group\" \"test\" {\n  name = %%[1]q\n  protocol = \"vrrp2\"\n  group_id = %d\n%%[2]s}\n", testutil.RandomFHRPGroupID()),
			attributes: "  auth_type = \"plaintext\"\n  auth_key = \"a\"\n",
			cleared:    []string{"auth_type", "auth_key"},
		},
		"webhook": {
			address: "netbox_webhook.test", path: "extras/webhooks/",
			config:     "resource \"netbox_webhook\" \"test\" {\n  name = %[1]q\n  payload_url = \"https://example.com\"\n%[2]s}\n",
			attributes: "  secret = \"a\"\n",
			cleared:    []string{"secret"},
		},
		"wireless LAN": {
			address: "netbox_wireless_lan.test", path: "wireless/wireless-lans/",
			config:     "resource \"netbox_wireless_lan\" \"test\" {\n  ssid = substr(%[1]q, 0, 32)\n%[2]s}\n",
			attributes: "  auth_psk = \"a\"\n",
			cleared:    []string{"auth_psk"},
		},
		"rack type": {
			address: "netbox_rack_type.test", path: "dcim/rack-types/",
			config:     "resource \"netbox_manufacturer\" \"test\" {\n  name = %[1]q\n  slug = %[1]q\n}\n\nresource \"netbox_rack_type\" \"test\" {\n  manufacturer = netbox_manufacturer.test.id\n  model = %[1]q\n  slug = %[1]q\n  form_factor = \"4-post-cabinet\"\n%[2]s}\n",
			attributes: "  weight = 5\n  weight_unit = \"kg\"\n",
			cleared:    []string{"weight", "weight_unit"},
		},
		"interface parent and bridge": {
			address: "netbox_interface.test", path: "dcim/interfaces/",
			config:     interfaces + "\nresource \"netbox_interface\" \"test\" {\n  device = netbox_device.test.id\n  name = \"test\"\n  type = \"virtual\"\n%[2]s}\n",
			attributes: "  parent = netbox_interface.a.id\n  bridge = netbox_interface.bridge.id\n",
			cleared:    []string{"parent", "bridge"},
		},
		"interface LAG and WWN": {
			address: "netbox_interface.test", path: "dcim/interfaces/",
			config:     interfaces + "\nresource \"netbox_interface\" \"test\" {\n  device = netbox_device.test.id\n  name = \"test\"\n  type = \"1000base-t\"\n%[2]s}\n",
			attributes: "  lag = netbox_interface.lag.id\n  wwn = \"01:02:03:04:05:06:07:08\"\n",
			cleared:    []string{"lag", "wwn"},
		},
		"cable": {
			address: "netbox_cable.test", path: "dcim/cables/",
			config:     interfaces + "\nresource \"netbox_cable\" \"test\" {\n  a_terminations = [{ object_type = \"dcim.interface\", object_id = netbox_interface.a.id }]\n  b_terminations = [{ object_type = \"dcim.interface\", object_id = netbox_interface.b.id }]\n%[2]s}\n",
			attributes: "  length = 5\n  length_unit = \"m\"\n",
			cleared:    []string{"length", "length_unit"},
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			objectName := testutil.RandomSlug("tf-test-removed")
			var object string
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{
					{
						Config: fmt.Sprintf(tt.config, objectName, tt.attributes),
						Check: func(s *terraform.State) error {
							id, err := refStateID(s, tt.address)
							object = fmt.Sprintf("%s%d/", tt.path, id)
							return err
						},
					},
					{
						Config: fmt.Sprintf(tt.config, objectName, ""),
						Check: func(*terraform.State) error {
							_, got, err := netboxAPI(http.MethodGet, object, nil)
							if err != nil {
								return err
							}
							for _, field := range tt.cleared {
								if value := got[field]; value != nil && value != "" {
									return fmt.Errorf("%s is still %v", field, value)
								}
							}
							return nil
						},
					},
				},
			})
		})
	}
}

// NetBox only accepts a member as the master of a virtual chassis, so the device
// has to join it first.
func TestAccVirtualChassisResource_masterRemoved(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()

	name := testutil.RandomSlug("tf-test-removed")
	config := func(master string) string {
		return fmt.Sprintf(removedAttributesDevice, name, "  vc_position = 1\n") +
			fmt.Sprintf("\nresource \"netbox_virtual_chassis\" \"test\" {\n  name = %q\n%s}\n", name, master)
	}
	var device, chassis int64
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config(""),
				Check: func(s *terraform.State) (err error) {
					if device, err = refStateID(s, "netbox_device.test"); err == nil {
						chassis, err = refStateID(s, "netbox_virtual_chassis.test")
					}
					return err
				},
			},
			{
				PreConfig: func() {
					if _, _, err := netboxAPI(http.MethodPatch, fmt.Sprintf("dcim/devices/%d/", device), map[string]any{"virtual_chassis": chassis}); err != nil {
						t.Fatal(err)
					}
				},
				Config: config("  master = netbox_device.test.id\n"),
			},
			{
				Config: config(""),
				Check: func(*terraform.State) error {
					_, got, err := netboxAPI(http.MethodGet, fmt.Sprintf("dcim/virtual-chassis/%d/", chassis), nil)
					if err == nil && got["master"] != nil {
						err = fmt.Errorf("master is still %v", got["master"])
					}
					return err
				},
			},
		},
	})
}

// Secrets that were set outside Terraform don't appear in a plan, so an update
// must not clear them.
func TestAccUnmanagedSecretsAreKept(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()

	for name, tt := range map[string]struct{ address, path, config, field string }{
		"IKE policy": {
			address: "netbox_ike_policy.test", path: "vpn/ike-policies/", field: "preshared_key",
			config: "resource \"netbox_ike_policy\" \"test\" {\n  name = %[1]q\n  version = 2\n  description = %[2]q\n}\n",
		},
		"FHRP group": {
			address: "netbox_fhrp_group.test", path: "ipam/fhrp-groups/", field: "auth_key",
			config: fmt.Sprintf("resource \"netbox_fhrp_group\" \"test\" {\n  name = %%[1]q\n  protocol = \"vrrp2\"\n  group_id = %d\n  description = %%[2]q\n}\n", testutil.RandomFHRPGroupID()),
		},
		"webhook": {
			address: "netbox_webhook.test", path: "extras/webhooks/", field: "secret",
			config: "resource \"netbox_webhook\" \"test\" {\n  name = %[1]q\n  payload_url = \"https://example.com\"\n  description = %[2]q\n}\n",
		},
		"wireless LAN": {
			address: "netbox_wireless_lan.test", path: "wireless/wireless-lans/", field: "auth_psk",
			config: "resource \"netbox_wireless_lan\" \"test\" {\n  ssid = substr(%[1]q, 0, 32)\n  description = %[2]q\n}\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			objectName := testutil.RandomSlug("tf-test-secret")
			var object string
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{
					{
						Config: fmt.Sprintf(tt.config, objectName, "before"),
						Check: func(s *terraform.State) error {
							id, err := refStateID(s, tt.address)
							object = fmt.Sprintf("%s%d/", tt.path, id)
							return err
						},
					},
					{
						PreConfig: func() {
							if _, _, err := netboxAPI(http.MethodPatch, object, map[string]any{tt.field: "outside"}); err != nil {
								t.Fatal(err)
							}
						},
						Config: fmt.Sprintf(tt.config, objectName, "after"),
						Check: func(*terraform.State) error {
							_, got, err := netboxAPI(http.MethodGet, object, nil)
							if err == nil && got[tt.field] != "outside" {
								err = fmt.Errorf("%s is %v", tt.field, got[tt.field])
							}
							return err
						},
					},
				},
			})
		})
	}
}
