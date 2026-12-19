package resources_acceptance_tests

// Removing an optional attribute from the configuration must clear it in
// NetBox. Each test applies a configuration that sets the attributes, then one
// that omits them, and checks both the state and NetBox.

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// clearCheck reads the object behind addr from NetBox and returns the names of
// the attributes that are still set.
type clearCheck func(ctx context.Context, id int32) ([]string, error)

func checkClearedInNetBox(addr string, check clearCheck) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[addr]
		if !ok {
			return fmt.Errorf("%s not in state", addr)
		}
		id, err := strconv.ParseInt(rs.Primary.ID, 10, 32)
		if err != nil {
			return err
		}
		stillSet, err := check(context.Background(), int32(id))
		if err != nil {
			return err
		}
		if len(stillSet) > 0 {
			return fmt.Errorf("%s: still set in NetBox after removal from config: %s", addr, strings.Join(stillSet, ", "))
		}
		return nil
	}
}

func noAttrs(addr string, attrs ...string) []resource.TestCheckFunc {
	checks := make([]resource.TestCheckFunc, 0, len(attrs))
	for _, a := range attrs {
		checks = append(checks, resource.TestCheckNoResourceAttr(addr, a))
	}
	return checks
}

func TestAccWirelessLANResource_clearOptionalFields(t *testing.T) {
	t.Parallel()
	ssid := testutil.RandomName("tf-clr-ssid")
	group, groupSlug := testutil.RandomName("tf-clr-wlg"), testutil.RandomSlug("tf-clr-wlg")
	tenant, tenantSlug := testutil.RandomName("tf-clr-tenant"), testutil.RandomSlug("tf-clr-tenant")
	vlan, vid := testutil.RandomName("tf-clr-vlan"), testutil.RandomVID()

	base := fmt.Sprintf(`
resource "netbox_wireless_lan_group" "test" {
  name = %q
  slug = %q
}

resource "netbox_tenant" "test" {
  name = %q
  slug = %q
}

resource "netbox_vlan" "test" {
  name = %q
  vid  = %d
}
`, group, groupSlug, tenant, tenantSlug, vlan, vid)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: base + fmt.Sprintf(`
resource "netbox_wireless_lan" "test" {
  ssid        = %q
  description = "to be removed"
  group       = netbox_wireless_lan_group.test.id
  vlan        = netbox_vlan.test.id
  tenant      = netbox_tenant.test.id
  auth_type   = "wpa-personal"
  auth_psk    = "correct-horse-battery"
}
`, ssid),
				Check: resource.TestCheckResourceAttr("netbox_wireless_lan.test", "description", "to be removed"),
			},
			{
				Config: base + fmt.Sprintf(`
resource "netbox_wireless_lan" "test" {
  ssid      = %q
  auth_type = "wpa-personal"
}
`, ssid),
				Check: resource.ComposeTestCheckFunc(append(
					noAttrs("netbox_wireless_lan.test", "description", "group", "vlan", "tenant", "auth_psk"),
					checkClearedInNetBox("netbox_wireless_lan.test", func(ctx context.Context, id int32) ([]string, error) {
						client, err := testutil.GetSharedClient()
						if err != nil {
							return nil, err
						}
						w, _, err := client.WirelessAPI.WirelessWirelessLansRetrieve(ctx, id).Execute()
						if err != nil {
							return nil, err
						}
						var set []string
						if w.GetDescription() != "" {
							set = append(set, "description")
						}
						if w.Group.Get() != nil {
							set = append(set, "group")
						}
						if w.Vlan.Get() != nil {
							set = append(set, "vlan")
						}
						if w.Tenant.Get() != nil {
							set = append(set, "tenant")
						}
						if w.GetAuthPsk() != "" {
							set = append(set, "auth_psk")
						}
						return set, nil
					}),
				)...),
			},
		},
	})
}

func TestAccPowerFeedResource_clearOptionalFields(t *testing.T) {
	t.Parallel()
	site, siteSlug := testutil.RandomName("tf-clr-site"), testutil.RandomSlug("tf-clr-site")
	panel, feed := testutil.RandomName("tf-clr-panel"), testutil.RandomName("tf-clr-feed")
	rack := testutil.RandomName("tf-clr-rack")
	tenant, tenantSlug := testutil.RandomName("tf-clr-tenant"), testutil.RandomSlug("tf-clr-tenant")

	base := fmt.Sprintf(`
resource "netbox_site" "test" {
  name = %q
  slug = %q
}

resource "netbox_power_panel" "test" {
  name = %q
  site = netbox_site.test.id
}

resource "netbox_rack" "test" {
  name = %q
  site = netbox_site.test.id
}

resource "netbox_tenant" "test" {
  name = %q
  slug = %q
}
`, site, siteSlug, panel, rack, tenant, tenantSlug)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: base + fmt.Sprintf(`
resource "netbox_power_feed" "test" {
  name        = %q
  power_panel = netbox_power_panel.test.id
  rack        = netbox_rack.test.id
  tenant      = netbox_tenant.test.id
}
`, feed),
				Check: resource.TestCheckResourceAttrPair("netbox_power_feed.test", "rack", "netbox_rack.test", "id"),
			},
			{
				Config: base + fmt.Sprintf(`
resource "netbox_power_feed" "test" {
  name        = %q
  power_panel = netbox_power_panel.test.id
}
`, feed),
				Check: resource.ComposeTestCheckFunc(append(
					noAttrs("netbox_power_feed.test", "rack", "tenant"),
					checkClearedInNetBox("netbox_power_feed.test", func(ctx context.Context, id int32) ([]string, error) {
						client, err := testutil.GetSharedClient()
						if err != nil {
							return nil, err
						}
						f, _, err := client.DcimAPI.DcimPowerFeedsRetrieve(ctx, id).Execute()
						if err != nil {
							return nil, err
						}
						var set []string
						if f.Rack.Get() != nil {
							set = append(set, "rack")
						}
						if f.Tenant.Get() != nil {
							set = append(set, "tenant")
						}
						return set, nil
					}),
				)...),
			},
		},
	})
}

func TestAccInventoryItemResource_clearOptionalFields(t *testing.T) {
	t.Parallel()
	n := newRefTestNames()
	role, roleSlug := testutil.RandomName("tf-clr-iirole"), testutil.RandomSlug("tf-clr-iirole")
	parentName, itemName := testutil.RandomName("tf-clr-parent"), testutil.RandomName("tf-clr-item")

	base := refDeviceMinimal(n) + fmt.Sprintf(`
resource "netbox_inventory_item_role" "test" {
  name = %q
  slug = %q
}

resource "netbox_inventory_item" "parent" {
  device = netbox_device.test.id
  name   = %q
}
`, role, roleSlug, parentName)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: base + fmt.Sprintf(`
resource "netbox_inventory_item" "test" {
  device       = netbox_device.test.id
  name         = %q
  parent       = netbox_inventory_item.parent.id
  role         = netbox_inventory_item_role.test.id
  manufacturer = netbox_manufacturer.test.id
}
`, itemName),
				Check: resource.TestCheckResourceAttrPair("netbox_inventory_item.test", "parent", "netbox_inventory_item.parent", "id"),
			},
			{
				Config: base + fmt.Sprintf(`
resource "netbox_inventory_item" "test" {
  device = netbox_device.test.id
  name   = %q
}
`, itemName),
				Check: resource.ComposeTestCheckFunc(append(
					noAttrs("netbox_inventory_item.test", "parent", "role", "manufacturer"),
					checkClearedInNetBox("netbox_inventory_item.test", func(ctx context.Context, id int32) ([]string, error) {
						client, err := testutil.GetSharedClient()
						if err != nil {
							return nil, err
						}
						item, _, err := client.DcimAPI.DcimInventoryItemsRetrieve(ctx, id).Execute()
						if err != nil {
							return nil, err
						}
						var set []string
						if item.Parent.Get() != nil {
							set = append(set, "parent")
						}
						if item.Role.Get() != nil {
							set = append(set, "role")
						}
						if item.Manufacturer.Get() != nil {
							set = append(set, "manufacturer")
						}
						return set, nil
					}),
				)...),
			},
		},
	})
}

func TestAccDeviceTypeResource_clearOptionalFields(t *testing.T) {
	t.Parallel()
	mfr, mfrSlug := testutil.RandomName("tf-clr-mfr"), testutil.RandomSlug("tf-clr-mfr")
	platform, platformSlug := testutil.RandomName("tf-clr-plat"), testutil.RandomSlug("tf-clr-plat")
	model, slug := testutil.RandomName("tf-clr-dt"), testutil.RandomSlug("tf-clr-dt")

	base := fmt.Sprintf(`
resource "netbox_manufacturer" "test" {
  name = %q
  slug = %q
}

resource "netbox_platform" "test" {
  name         = %q
  slug         = %q
  manufacturer = netbox_manufacturer.test.id
}
`, mfr, mfrSlug, platform, platformSlug)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: base + fmt.Sprintf(`
resource "netbox_device_type" "test" {
  manufacturer     = netbox_manufacturer.test.id
  model            = %q
  slug             = %q
  default_platform = netbox_platform.test.id
  subdevice_role   = "parent"
  airflow          = "front-to-rear"
  weight           = 12.5
  weight_unit      = "kg"
}
`, model, slug),
				Check: resource.TestCheckResourceAttr("netbox_device_type.test", "subdevice_role", "parent"),
			},
			{
				Config: base + fmt.Sprintf(`
resource "netbox_device_type" "test" {
  manufacturer = netbox_manufacturer.test.id
  model        = %q
  slug         = %q
}
`, model, slug),
				Check: resource.ComposeTestCheckFunc(append(
					noAttrs("netbox_device_type.test", "default_platform", "subdevice_role", "airflow", "weight", "weight_unit"),
					checkClearedInNetBox("netbox_device_type.test", func(ctx context.Context, id int32) ([]string, error) {
						client, err := testutil.GetSharedClient()
						if err != nil {
							return nil, err
						}
						dt, _, err := client.DcimAPI.DcimDeviceTypesRetrieve(ctx, id).Execute()
						if err != nil {
							return nil, err
						}
						var set []string
						if dt.DefaultPlatform.Get() != nil {
							set = append(set, "default_platform")
						}
						if v := dt.SubdeviceRole.Get(); v != nil && v.GetValue() != "" {
							set = append(set, "subdevice_role")
						}
						if v := dt.Airflow.Get(); v != nil && v.GetValue() != "" {
							set = append(set, "airflow")
						}
						if dt.Weight.Get() != nil {
							set = append(set, "weight")
						}
						if v := dt.WeightUnit.Get(); v != nil && v.GetValue() != "" {
							set = append(set, "weight_unit")
						}
						return set, nil
					}),
				)...),
			},
		},
	})
}

func TestAccInterfaceTemplateResource_clearOptionalFields(t *testing.T) {
	t.Parallel()
	mfr, mfrSlug := testutil.RandomName("tf-clr-mfr"), testutil.RandomSlug("tf-clr-mfr")
	dtModel, dtSlug := testutil.RandomName("tf-clr-dt"), testutil.RandomSlug("tf-clr-dt")
	name := testutil.RandomName("tf-clr-ift")

	base := fmt.Sprintf(`
resource "netbox_manufacturer" "test" {
  name = %q
  slug = %q
}

resource "netbox_device_type" "test" {
  manufacturer = netbox_manufacturer.test.id
  model        = %q
  slug         = %q
}
`, mfr, mfrSlug, dtModel, dtSlug)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: base + fmt.Sprintf(`
resource "netbox_interface_template" "test" {
  device_type = netbox_device_type.test.id
  name        = %q
  type        = "1000base-t"
  poe_mode    = "pse"
  poe_type    = "type1-ieee802.3af"
}
`, name),
				Check: resource.TestCheckResourceAttr("netbox_interface_template.test", "poe_mode", "pse"),
			},
			{
				Config: base + fmt.Sprintf(`
resource "netbox_interface_template" "test" {
  device_type = netbox_device_type.test.id
  name        = %q
  type        = "1000base-t"
}
`, name),
				Check: resource.ComposeTestCheckFunc(append(
					noAttrs("netbox_interface_template.test", "poe_mode", "poe_type"),
					checkClearedInNetBox("netbox_interface_template.test", func(ctx context.Context, id int32) ([]string, error) {
						client, err := testutil.GetSharedClient()
						if err != nil {
							return nil, err
						}
						it, _, err := client.DcimAPI.DcimInterfaceTemplatesRetrieve(ctx, id).Execute()
						if err != nil {
							return nil, err
						}
						var set []string
						if v := it.PoeMode.Get(); v != nil && v.GetValue() != "" {
							set = append(set, "poe_mode")
						}
						if v := it.PoeType.Get(); v != nil && v.GetValue() != "" {
							set = append(set, "poe_type")
						}
						return set, nil
					}),
				)...),
			},
		},
	})
}
