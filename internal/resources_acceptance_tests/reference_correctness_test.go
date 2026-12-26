package resources_acceptance_tests

// Regression tests for reference handling and optional-field clearing:
//
//   - references must identify the object by ID, so objects whose names are not
//     unique (racks in different sites, VLANs with the same VID and name) resolve
//     to the one the configuration points at;
//   - changes made outside Terraform to a reference set by slug or name, or its
//     removal, must show up as drift;
//   - removing an optional attribute from the configuration must clear it in
//     NetBox.

import (
	"context"
	"fmt"
	"strconv"
	"testing"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

type refTestNames struct {
	mfr, mfrSlug, devType, devTypeSlug, role, roleSlug string
	siteA, siteASlug, siteB, siteBSlug                 string
	tenantA, tenantASlug, tenantB, tenantBSlug         string
	platform, platformSlug, location, locationSlug     string
	rackName, device                                   string
}

func newRefTestNames() refTestNames {
	return refTestNames{
		mfr: testutil.RandomName("tf-ref-mfr"), mfrSlug: testutil.RandomSlug("tf-ref-mfr"),
		devType: testutil.RandomName("tf-ref-dt"), devTypeSlug: testutil.RandomSlug("tf-ref-dt"),
		role: testutil.RandomName("tf-ref-role"), roleSlug: testutil.RandomSlug("tf-ref-role"),
		siteA: testutil.RandomName("tf-ref-site-a"), siteASlug: testutil.RandomSlug("tf-ref-site-a"),
		siteB: testutil.RandomName("tf-ref-site-b"), siteBSlug: testutil.RandomSlug("tf-ref-site-b"),
		tenantA: testutil.RandomName("tf-ref-tenant-a"), tenantASlug: testutil.RandomSlug("tf-ref-tenant-a"),
		tenantB: testutil.RandomName("tf-ref-tenant-b"), tenantBSlug: testutil.RandomSlug("tf-ref-tenant-b"),
		platform: testutil.RandomName("tf-ref-platform"), platformSlug: testutil.RandomSlug("tf-ref-platform"),
		location: testutil.RandomName("tf-ref-loc"), locationSlug: testutil.RandomSlug("tf-ref-loc"),
		rackName: testutil.RandomName("tf-ref-rack"),
		device:   testutil.RandomName("tf-ref-device"),
	}
}

// refTestBase declares two sites, each with a rack of the same name, two
// tenants, a platform and a location in site B.
func refTestBase(n refTestNames) string {
	return fmt.Sprintf(`
resource "netbox_manufacturer" "test" {
  name = %[1]q
  slug = %[2]q
}

resource "netbox_device_type" "test" {
  model        = %[3]q
  slug         = %[4]q
  manufacturer = netbox_manufacturer.test.id
}

resource "netbox_device_role" "test" {
  name  = %[5]q
  slug  = %[6]q
  color = "aa1409"
}

resource "netbox_site" "a" {
  name = %[7]q
  slug = %[8]q
}

resource "netbox_site" "b" {
  name = %[9]q
  slug = %[10]q
}

resource "netbox_rack" "a" {
  name = %[19]q
  site = netbox_site.a.id
}

resource "netbox_rack" "b" {
  name     = %[19]q
  site     = netbox_site.b.id
  location = netbox_location.test.id
}

resource "netbox_tenant" "a" {
  name = %[11]q
  slug = %[12]q
}

resource "netbox_tenant" "b" {
  name = %[13]q
  slug = %[14]q
}

resource "netbox_platform" "test" {
  name         = %[15]q
  slug         = %[16]q
  manufacturer = netbox_manufacturer.test.id
}

resource "netbox_location" "test" {
  name = %[17]q
  slug = %[18]q
  site = netbox_site.b.id
}
`, n.mfr, n.mfrSlug, n.devType, n.devTypeSlug, n.role, n.roleSlug,
		n.siteA, n.siteASlug, n.siteB, n.siteBSlug,
		n.tenantA, n.tenantASlug, n.tenantB, n.tenantBSlug,
		n.platform, n.platformSlug, n.location, n.locationSlug, n.rackName)
}

func refDeviceMinimal(n refTestNames) string {
	return refTestBase(n) + fmt.Sprintf(`
resource "netbox_device" "test" {
  name        = %q
  device_type = netbox_device_type.test.id
  role        = netbox_device_role.test.id
  site        = netbox_site.b.id
}
`, n.device)
}

// refDeviceFull sets every optional reference and scalar that the clearing
// test removes again. The tenant is referenced by slug.
func refDeviceFull(n refTestNames) string {
	return refTestBase(n) + fmt.Sprintf(`
resource "netbox_device" "test" {
  name        = %q
  device_type = netbox_device_type.test.id
  role        = netbox_device_role.test.id
  site        = netbox_site.b.id
  tenant      = netbox_tenant.a.slug
  platform    = netbox_platform.test.id
  location    = netbox_location.test.id
  rack        = netbox_rack.b.id
  position    = 10
  face        = "front"
  airflow     = "front-to-rear"
  serial      = "SN-REF-TEST"
  asset_tag   = %q
}
`, n.device, n.device+"-asset")
}

// refDeviceTenantBySlug references tenant A by slug and nothing else optional.
func refDeviceTenantBySlug(n refTestNames) string {
	return refTestBase(n) + fmt.Sprintf(`
resource "netbox_device" "test" {
  name        = %q
  device_type = netbox_device_type.test.id
  role        = netbox_device_role.test.id
  site        = netbox_site.b.id
  tenant      = netbox_tenant.a.slug
}
`, n.device)
}

func refGetDevice(t *testing.T, name string) *netbox.Device {
	t.Helper()
	client, err := testutil.GetSharedClient()
	if err != nil {
		t.Fatalf("shared client: %v", err)
	}
	list, _, err := client.DcimAPI.DcimDevicesList(context.Background()).Name([]string{name}).Execute()
	if err != nil || list == nil || len(list.Results) != 1 {
		t.Fatalf("expected exactly one device named %q: %v", name, err)
	}
	return &list.Results[0]
}

func refPatchDevice(t *testing.T, name string, mutate func(*netbox.PatchedWritableDeviceRequest)) {
	t.Helper()
	client, err := testutil.GetSharedClient()
	if err != nil {
		t.Fatalf("shared client: %v", err)
	}
	dev := refGetDevice(t, name)
	req := netbox.PatchedWritableDeviceRequest{}
	mutate(&req)
	_, httpResp, err := client.DcimAPI.DcimDevicesPartialUpdate(context.Background(), dev.GetId()).PatchedWritableDeviceRequest(req).Execute()
	if err != nil {
		status := 0
		if httpResp != nil {
			status = httpResp.StatusCode
		}
		t.Fatalf("patch device %q (HTTP %d): %v", name, status, err)
	}
}

func refTenantID(t *testing.T, slug string) int64 {
	t.Helper()
	client, err := testutil.GetSharedClient()
	if err != nil {
		t.Fatalf("shared client: %v", err)
	}
	list, _, err := client.TenancyAPI.TenancyTenantsList(context.Background()).Slug([]string{slug}).Execute()
	if err != nil || list == nil || len(list.Results) != 1 {
		t.Fatalf("expected exactly one tenant with slug %q: %v", slug, err)
	}
	return list.Results[0].GetId()
}

func refStateID(s *terraform.State, addr string) (int64, error) {
	rs, ok := s.RootModule().Resources[addr]
	if !ok {
		return 0, fmt.Errorf("%s not in state", addr)
	}
	return strconv.ParseInt(rs.Primary.ID, 10, 64)
}

// A rack's name is only unique within its site/location. Referencing the
// rack in site B by ID must place the device in that rack.
func TestAccDeviceResource_rackNameSharedAcrossSites(t *testing.T) {
	t.Parallel()
	n := newRefTestNames()

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: refTestBase(n) + fmt.Sprintf(`
resource "netbox_device" "test" {
  name        = %q
  device_type = netbox_device_type.test.id
  role        = netbox_device_role.test.id
  site        = netbox_site.b.id
  location    = netbox_location.test.id
  rack        = netbox_rack.b.id
}
`, n.device),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair("netbox_device.test", "rack", "netbox_rack.b", "id"),
					func(s *terraform.State) error {
						want, err := refStateID(s, "netbox_rack.b")
						if err != nil {
							return err
						}
						dev := refGetDevice(t, n.device)
						if got := dev.Rack.Get().GetId(); got != want {
							return fmt.Errorf("device placed in rack %d, want rack %d (site B)", got, want)
						}
						return nil
					},
				),
			},
		},
	})
}

// VLANs with the same VID and name commonly exist at every site. Assigning
// the site B VLAN to a prefix by ID must assign that VLAN.
func TestAccPrefixResource_vlanSharedAcrossSites(t *testing.T) {
	testutil.SkipNetBoxFrom(t, 4, 2, "B1: prefix/cluster site became scope_type and scope_id")
	t.Parallel()
	siteA, siteASlug := testutil.RandomName("tf-ref-vsite-a"), testutil.RandomSlug("tf-ref-vsite-a")
	siteB, siteBSlug := testutil.RandomName("tf-ref-vsite-b"), testutil.RandomSlug("tf-ref-vsite-b")
	vlanName := testutil.RandomName("tf-ref-vlan")
	vid := testutil.RandomVID()
	prefix := testutil.RandomIPv4Prefix()

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "netbox_site" "a" {
  name = %[1]q
  slug = %[2]q
}

resource "netbox_site" "b" {
  name = %[3]q
  slug = %[4]q
}

resource "netbox_vlan" "a" {
  name = %[5]q
  vid  = %[6]d
  site = netbox_site.a.id
}

resource "netbox_vlan" "b" {
  name = %[5]q
  vid  = %[6]d
  site = netbox_site.b.id
}

resource "netbox_prefix" "test" {
  prefix = %[7]q
  site   = netbox_site.b.id
  vlan   = netbox_vlan.b.id
}
`, siteA, siteASlug, siteB, siteBSlug, vlanName, vid, prefix),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair("netbox_prefix.test", "vlan", "netbox_vlan.b", "id"),
					func(s *terraform.State) error {
						want, err := refStateID(s, "netbox_vlan.b")
						if err != nil {
							return err
						}
						pid, err := refStateID(s, "netbox_prefix.test")
						if err != nil {
							return err
						}
						client, err := testutil.GetSharedClient()
						if err != nil {
							return err
						}
						p, _, err := client.IpamAPI.IpamPrefixesRetrieve(context.Background(), pid).Execute()
						if err != nil {
							return err
						}
						if got := p.Vlan.Get().GetId(); got != want {
							return fmt.Errorf("prefix assigned VLAN %d, want VLAN %d (site B)", got, want)
						}
						return nil
					},
				),
			},
		},
	})
}

// Moving the device to another tenant outside Terraform must show as drift
// even though the configuration references the tenant by slug, and applying
// must move it back.
func TestAccDeviceResource_referenceDriftBySlug(t *testing.T) {
	t.Parallel()
	n := newRefTestNames()

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: refDeviceTenantBySlug(n),
				Check:  resource.TestCheckResourceAttr("netbox_device.test", "tenant", n.tenantASlug),
			},
			{
				PreConfig: func() {
					refPatchDevice(t, n.device, func(r *netbox.PatchedWritableDeviceRequest) {
						r.SetTenant(refTenantID(t, n.tenantBSlug))
					})
				},
				Config:             refDeviceTenantBySlug(n),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: refDeviceTenantBySlug(n),
				Check: func(s *terraform.State) error {
					if got := refGetDevice(t, n.device).Tenant.Get().GetSlug(); got != n.tenantASlug {
						return fmt.Errorf("tenant after apply is %q, want %q", got, n.tenantASlug)
					}
					return nil
				},
			},
		},
	})
}

// Removing the tenant outside Terraform must show as drift.
func TestAccDeviceResource_referenceRemovedOutOfBand(t *testing.T) {
	t.Parallel()
	n := newRefTestNames()

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: refDeviceTenantBySlug(n),
			},
			{
				PreConfig: func() {
					refPatchDevice(t, n.device, func(r *netbox.PatchedWritableDeviceRequest) {
						r.SetTenantNil()
					})
				},
				Config:             refDeviceTenantBySlug(n),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

// Removing optional attributes from the configuration must clear them in
// NetBox, and leave the state empty for them.
func TestAccDeviceResource_clearOptionalReferencesAndScalars(t *testing.T) {
	t.Parallel()
	n := newRefTestNames()

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: refDeviceFull(n),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("netbox_device.test", "tenant", n.tenantASlug),
					resource.TestCheckResourceAttr("netbox_device.test", "serial", "SN-REF-TEST"),
					resource.TestCheckResourceAttr("netbox_device.test", "face", "front"),
				),
			},
			{
				Config: refDeviceMinimal(n),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr("netbox_device.test", "tenant"),
					resource.TestCheckNoResourceAttr("netbox_device.test", "platform"),
					resource.TestCheckNoResourceAttr("netbox_device.test", "location"),
					resource.TestCheckNoResourceAttr("netbox_device.test", "rack"),
					resource.TestCheckNoResourceAttr("netbox_device.test", "position"),
					resource.TestCheckNoResourceAttr("netbox_device.test", "asset_tag"),
					func(s *terraform.State) error {
						dev := refGetDevice(t, n.device)
						var errs []string
						if dev.Tenant.Get() != nil {
							errs = append(errs, "tenant")
						}
						if dev.Platform.Get() != nil {
							errs = append(errs, "platform")
						}
						if dev.Location.Get() != nil {
							errs = append(errs, "location")
						}
						if dev.Rack.Get() != nil {
							errs = append(errs, "rack")
						}
						if dev.Position.Get() != nil {
							errs = append(errs, "position")
						}
						if dev.GetSerial() != "" {
							errs = append(errs, "serial")
						}
						if dev.AssetTag.Get() != nil {
							errs = append(errs, "asset_tag")
						}
						if dev.Face != nil && dev.Face.GetValue() != "" {
							errs = append(errs, "face")
						}
						if dev.Airflow != nil && dev.Airflow.GetValue() != "" {
							errs = append(errs, "airflow")
						}
						if len(errs) > 0 {
							return fmt.Errorf("still set in NetBox after removal from config: %v", errs)
						}
						return nil
					},
				),
			},
		},
	})
}
