package resources_acceptance_tests

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// availableVRF returns a configuration with a VRF of its own, so that tests can
// use the same addresses, and removes what a failed test leaves in it.
func availableVRF(t *testing.T) string {
	t.Helper()
	name := testutil.RandomName("tf-test-available")
	cleanUpAvailableVRF(t, name)
	return fmt.Sprintf(`
resource "netbox_vrf" "test" {
  name = %q
}
`, name)
}

func cleanUpAvailableVRF(t *testing.T, name string) {
	t.Helper()
	t.Cleanup(func() {
		client, err := testutil.GetSharedClient()
		if err != nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		vrfs, _, err := client.IpamAPI.IpamVrfsList(ctx).Name([]string{name}).Execute()
		if err != nil || len(vrfs.Results) != 1 {
			return
		}
		id := vrfs.Results[0].Id
		if ips, _, err := client.IpamAPI.IpamIpAddressesList(ctx).VrfId([]*int64{&id}).Limit(200).Execute(); err == nil {
			for _, ip := range ips.Results {
				_, _ = client.IpamAPI.IpamIpAddressesDestroy(ctx, ip.Id).Execute()
			}
		}
		if ranges, _, err := client.IpamAPI.IpamIpRangesList(ctx).VrfId([]*int64{&id}).Execute(); err == nil {
			for _, r := range ranges.Results {
				_, _ = client.IpamAPI.IpamIpRangesDestroy(ctx, r.Id).Execute()
			}
		}
		if prefixes, _, err := client.IpamAPI.IpamPrefixesList(ctx).VrfId([]*int64{&id}).Limit(200).Execute(); err == nil {
			for _, p := range prefixes.Results {
				_, _ = client.IpamAPI.IpamPrefixesDestroy(ctx, p.Id).Execute()
			}
		}
		_, _ = client.IpamAPI.IpamVrfsDestroy(ctx, id).Execute()
	})
}

func availableID(s *terraform.State, address string) (int64, error) {
	rs, ok := s.RootModule().Resources[address]
	if !ok {
		return 0, fmt.Errorf("%s is not in the state", address)
	}
	return strconv.ParseInt(rs.Primary.ID, 10, 64)
}

// saveAvailableID stores the ID of a resource for later steps.
func saveAvailableID(address string, id *int64) resource.TestCheckFunc {
	return func(s *terraform.State) (err error) {
		*id, err = availableID(s, address)
		return err
	}
}

// sameAvailableID checks that a resource is still the same object.
func sameAvailableID(address string, id *int64) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		got, err := availableID(s, address)
		if err == nil && got != *id {
			err = fmt.Errorf("%s was replaced: ID %d is now %d", address, *id, got)
		}
		return err
	}
}

// distinctValues checks that the instances of a resource have different values.
func distinctValues(resourceType, attribute string, want int) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		seen := map[string]string{}
		for name, rs := range s.RootModule().Resources {
			if rs.Type != resourceType {
				continue
			}
			value := rs.Primary.Attributes[attribute]
			if other, ok := seen[value]; ok || value == "" {
				return fmt.Errorf("%s and %s both have %s = %q", name, other, attribute, value)
			}
			seen[value] = name
		}
		if len(seen) != want {
			return fmt.Errorf("%d instances of %s, want %d", len(seen), resourceType, want)
		}
		return nil
	}
}

func availableAction(address string, action plancheck.ResourceActionType) resource.ConfigPlanChecks {
	return resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, action)}}
}

func availableClient(t *testing.T) *netbox.APIClient {
	t.Helper()
	client, err := testutil.GetSharedClient()
	if err != nil {
		t.Fatal(err)
	}
	return client
}

// importWithParent returns the import ID that includes the parent.
func importWithParent(address, attribute string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		rs, ok := s.RootModule().Resources[address]
		if !ok {
			return "", fmt.Errorf("%s is not in the state", address)
		}
		return attribute + ":" + rs.Primary.Attributes[attribute] + ":" + rs.Primary.ID, nil
	}
}

// The address is allocated once. Updates, a lower address becoming free and an
// import keep it; another parent replaces it.
func TestAccAvailableIPAddressResource_lifecycle(t *testing.T) {
	t.Parallel()
	testutil.TestAccPreCheck(t)
	const address = "netbox_available_ip_address.test"
	slug := testutil.RandomSlug("tf-test-available")
	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterTenantCleanup(slug)
	cleanup.RegisterTagCleanup(slug)
	base := availableVRF(t) + fmt.Sprintf(`
resource "netbox_tenant" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_tag" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_prefix" "a" {
  prefix = "10.0.0.0/29"
  vrf    = netbox_vrf.test.id
}

resource "netbox_prefix" "b" {
  prefix = "10.0.1.0/29"
  vrf    = netbox_vrf.test.id
}

resource "netbox_ip_range" "test" {
  start_address = "10.0.1.4"
  end_address   = "10.0.1.5"
  vrf           = netbox_vrf.test.id
}
`, slug)
	first := `
resource "netbox_ip_address" "first" {
  address = "10.0.0.1/29"
  vrf     = netbox_vrf.test.id
}
`
	allocated := func(body string) string {
		return fmt.Sprintf("\nresource \"netbox_available_ip_address\" \"test\" {\n%s\n}\n", body)
	}
	const full = `
  prefix_id   = netbox_prefix.a.id
  status      = "reserved"
  role        = "vip"
  tenant      = netbox_tenant.test.slug
  dns_name    = "available.example.com"
  description = "Allocated"
  comments    = "By a test"
  tags        = [netbox_tag.test.slug]`
	var id int64

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		CheckDestroy:             checkAllocatedIPsDestroyed,
		Steps: []resource.TestStep{
			{
				Config: base + first + strings.Replace(allocated(full), "\n}\n", "\n  depends_on = [netbox_ip_address.first]\n}\n", 1),
				Check: resource.ComposeTestCheckFunc(
					saveAvailableID(address, &id),
					resource.TestCheckResourceAttr(address, "address", "10.0.0.2/29"),
					resource.TestCheckResourceAttrPair(address, "vrf", "netbox_vrf.test", "id"),
					resource.TestCheckResourceAttr(address, "status", "reserved"),
					resource.TestCheckResourceAttr(address, "role", "vip"),
					resource.TestCheckResourceAttr(address, "tenant", slug),
					resource.TestCheckResourceAttr(address, "dns_name", "available.example.com"),
					resource.TestCheckResourceAttr(address, "description", "Allocated"),
					resource.TestCheckResourceAttr(address, "comments", "By a test"),
					resource.TestCheckResourceAttr(address, "tags.#", "1"),
				),
			},
			// The first address is free now, but the allocated one stays.
			{Config: base + allocated(full)},
			{Config: base + allocated(full), PlanOnly: true},
			{
				ResourceName:            address,
				ImportState:             true,
				ImportStateIdFunc:       importWithParent(address, "prefix_id"),
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"tenant", "tags"}, // Imported as an ID, and not at all.
			},
			{
				// Everything optional is removed again.
				Config:           base + allocated("  prefix_id = netbox_prefix.a.id"),
				ConfigPlanChecks: availableAction(address, plancheck.ResourceActionUpdate),
				Check: resource.ComposeTestCheckFunc(
					sameAvailableID(address, &id),
					resource.TestCheckResourceAttr(address, "address", "10.0.0.2/29"),
					resource.TestCheckResourceAttrPair(address, "vrf", "netbox_vrf.test", "id"),
					resource.TestCheckResourceAttr(address, "status", "active"),
					resource.TestCheckNoResourceAttr(address, "role"),
					resource.TestCheckNoResourceAttr(address, "tenant"),
					resource.TestCheckNoResourceAttr(address, "dns_name"),
					resource.TestCheckNoResourceAttr(address, "description"),
					resource.TestCheckNoResourceAttr(address, "comments"),
				),
			},
			{
				// A change outside Terraform is shown, not undone by another allocation.
				PreConfig: func() {
					_, _, err := availableClient(t).IpamAPI.IpamIpAddressesPartialUpdate(context.Background(), id).
						PatchedWritableIPAddressRequest(netbox.PatchedWritableIPAddressRequest{Address: netbox.PtrString("10.0.0.5/29")}).Execute()
					if err != nil {
						t.Fatal(err)
					}
				},
				Config: base + allocated("  prefix_id = netbox_prefix.a.id\n  description = \"Moved\""),
				Check: resource.ComposeTestCheckFunc(
					sameAvailableID(address, &id),
					resource.TestCheckResourceAttr(address, "address", "10.0.0.5/29"),
				),
			},
			{
				// netbox_ip_range has no prefix length, so NetBox uses /32.
				Config:           base + allocated("  ip_range_id = netbox_ip_range.test.id"),
				ConfigPlanChecks: availableAction(address, plancheck.ResourceActionReplace),
				Check:            resource.TestCheckResourceAttr(address, "address", "10.0.1.4/32"),
			},
			{
				ResourceName:      address,
				ImportState:       true,
				ImportStateIdFunc: importWithParent(address, "ip_range_id"),
				ImportStateVerify: true,
			},
			{
				Config:           base + allocated("  prefix_id = netbox_prefix.b.id"),
				ConfigPlanChecks: availableAction(address, plancheck.ResourceActionReplace),
				Check: resource.ComposeTestCheckFunc(
					saveAvailableID(address, &id),
					resource.TestMatchResourceAttr(address, "address", regexp.MustCompile(`^10\.0\.1\.[1-6]/29$`)),
				),
			},
			{
				// Deleted outside Terraform: allocated again.
				PreConfig: func() {
					if _, err := availableClient(t).IpamAPI.IpamIpAddressesDestroy(context.Background(), id).Execute(); err != nil {
						t.Fatal(err)
					}
				},
				Config:           base + allocated("  prefix_id = netbox_prefix.b.id"),
				ConfigPlanChecks: availableAction(address, plancheck.ResourceActionCreate),
				Check:            resource.TestCheckResourceAttrSet(address, "address"),
			},
		},
	})
}

func checkAllocatedIPsDestroyed(s *terraform.State) error {
	client, err := testutil.GetSharedClient()
	if err != nil {
		return err
	}
	for name, rs := range s.RootModule().Resources {
		if rs.Type != "netbox_available_ip_address" {
			continue
		}
		id, _ := strconv.ParseInt(rs.Primary.ID, 10, 64)
		if _, httpResp, _ := client.IpamAPI.IpamIpAddressesRetrieve(context.Background(), id).Execute(); httpResp == nil || httpResp.StatusCode != 404 {
			return fmt.Errorf("%s still exists", name)
		}
	}
	return nil
}

// An import by ID alone doesn't know the parent. The next apply writes it to the
// state, and must not replace the object.
func TestAccAvailableObjects_importWithoutParent(t *testing.T) {
	t.Parallel()
	testutil.TestAccPreCheck(t)
	client := availableClient(t)
	ctx := context.Background()
	name := testutil.RandomName("tf-test-available")
	cleanUpAvailableVRF(t, name)
	vrf, _, err := client.IpamAPI.IpamVrfsCreate(ctx).VRFRequest(*netbox.NewVRFRequest(name)).Execute()
	if err != nil {
		t.Fatal(err)
	}
	var prefixIDs []int64
	for _, prefix := range []string{"10.0.0.0/24", "10.0.0.128/26"} {
		request := netbox.NewWritablePrefixRequest(prefix)
		request.SetVrf(vrf.Id)
		created, _, err := client.IpamAPI.IpamPrefixesCreate(ctx).WritablePrefixRequest(*request).Execute()
		if err != nil {
			t.Fatal(err)
		}
		prefixIDs = append(prefixIDs, created.Id)
	}
	request := netbox.NewWritableIPAddressRequest("10.0.0.77/24")
	request.SetVrf(vrf.Id)
	ip, _, err := client.IpamAPI.IpamIpAddressesCreate(ctx).WritableIPAddressRequest(*request).Execute()
	if err != nil {
		t.Fatal(err)
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
import {
  to = netbox_available_ip_address.test
  id = "%[1]d"
}

resource "netbox_available_ip_address" "test" {
  prefix_id = %[2]d
}

import {
  to = netbox_available_prefix.test
  id = "%[3]d"
}

resource "netbox_available_prefix" "test" {
  parent_prefix_id = %[2]d
  prefix_length    = 26
}
`, ip.Id, prefixIDs[0], prefixIDs[1]),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("netbox_available_ip_address.test", plancheck.ResourceActionUpdate),
					plancheck.ExpectResourceAction("netbox_available_prefix.test", plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeTestCheckFunc(
					sameAvailableID("netbox_available_ip_address.test", &ip.Id),
					resource.TestCheckResourceAttr("netbox_available_ip_address.test", "address", "10.0.0.77/24"),
					sameAvailableID("netbox_available_prefix.test", &prefixIDs[1]),
					resource.TestCheckResourceAttr("netbox_available_prefix.test", "prefix", "10.0.0.128/26"),
				),
			},
		},
	})
}

// Many resources that allocate from the same parent at the same time get
// different values.
func TestAccAvailableObjects_parallel(t *testing.T) {
	t.Parallel()
	testutil.TestAccPreCheck(t)
	const count = 25
	slug := testutil.RandomSlug("tf-test-available")
	testutil.NewCleanupResource(t).RegisterVLANGroupCleanup(slug)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		CheckDestroy:             checkAllocatedIPsDestroyed,
		Steps: []resource.TestStep{
			{
				Config: availableVRF(t) + fmt.Sprintf(`
resource "netbox_prefix" "test" {
  prefix = "10.0.0.0/24"
  vrf    = netbox_vrf.test.id
}

resource "netbox_vlan_group" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_available_ip_address" "test" {
  count     = %[2]d
  prefix_id = netbox_prefix.test.id
}

resource "netbox_available_prefix" "test" {
  count            = %[2]d
  parent_prefix_id = netbox_prefix.test.id
  prefix_length    = 29
}

resource "netbox_available_vlan" "test" {
  count = %[2]d
  group = netbox_vlan_group.test.slug
  name  = "available-${count.index}"
}
`, slug, count),
				Check: resource.ComposeTestCheckFunc(
					distinctValues("netbox_available_ip_address", "address", count),
					distinctValues("netbox_available_prefix", "prefix", count),
					distinctValues("netbox_available_vlan", "vid", count),
				),
			},
		},
	})
}

// A parent without free values gives an error that says so.
func TestAccAvailableObjects_fullParent(t *testing.T) {
	t.Parallel()
	testutil.TestAccPreCheck(t)
	slug := testutil.RandomSlug("tf-test-available")
	testutil.NewCleanupResource(t).RegisterVLANGroupCleanup(slug)
	groupRequest := netbox.NewVLANGroupRequest(slug, slug)
	groupRequest.SetVidRanges([][]int32{{7, 7}})
	group, _, err := availableClient(t).IpamAPI.IpamVlanGroupsCreate(context.Background()).VLANGroupRequest(*groupRequest).Execute()
	if err != nil {
		t.Fatal(err)
	}
	base := availableVRF(t) + fmt.Sprintf(`
resource "netbox_prefix" "test" {
  prefix = "10.0.0.0/30"
  vrf    = netbox_vrf.test.id
}

resource "netbox_ip_range" "test" {
  start_address = "10.0.0.1"
  end_address   = "10.0.0.2"
  vrf           = netbox_vrf.test.id
}

resource "netbox_available_prefix" "used" {
  parent_prefix_id = netbox_prefix.test.id
  prefix_length    = 31
}

resource "netbox_available_ip_address" "used" {
  count       = 2
  ip_range_id = netbox_ip_range.test.id
}

resource "netbox_available_vlan" "used" {
  group = %d
  name  = "used"
}
`, group.Id)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: base, Check: resource.TestCheckResourceAttr("netbox_available_vlan.used", "vid", "7")},
			{
				Config: base + `
resource "netbox_available_prefix" "test" {
  parent_prefix_id = netbox_prefix.test.id
  prefix_length    = 30
}
`,
				ExpectError: regexp.MustCompile(`Prefix \d+ has no free /30 prefix left`),
			},
			{
				Config: base + `
resource "netbox_available_ip_address" "test" {
  ip_range_id = netbox_ip_range.test.id
}
`,
				ExpectError: regexp.MustCompile(`IP range \d+ has no free IP address left`),
			},
			{
				Config: base + fmt.Sprintf(`
resource "netbox_available_vlan" "test" {
  group = %q
  name  = "test"
}
`, slug),
				ExpectError: regexp.MustCompile(`VLAN group \S+ has no free VLAN ID\s+left`),
			},
		},
	})
}

func TestAccAvailablePrefixResource_lifecycle(t *testing.T) {
	t.Parallel()
	testutil.TestAccPreCheck(t)
	const address = "netbox_available_prefix.test"
	slug := testutil.RandomSlug("tf-test-available")
	testutil.NewCleanupResource(t).RegisterSiteCleanup(slug)
	base := availableVRF(t) + fmt.Sprintf(`
resource "netbox_site" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_prefix" "v4" {
  prefix = "10.0.0.0/24"
  vrf    = netbox_vrf.test.id
}

resource "netbox_prefix" "v6" {
  prefix = "2001:db8::/48"
  vrf    = netbox_vrf.test.id
}
`, slug)
	first := `
resource "netbox_prefix" "first" {
  prefix = "10.0.0.0/28"
  vrf    = netbox_vrf.test.id
}
`
	allocated := func(parent string, length int, body string) string {
		return fmt.Sprintf(`
resource "netbox_available_prefix" "test" {
  parent_prefix_id = netbox_prefix.%s.id
  prefix_length    = %d
  %s
}
`, parent, length, body)
	}
	const full = `status        = "reserved"
  scope_type    = "dcim.site"
  scope_id      = netbox_site.test.id
  is_pool       = true
  mark_utilized = true
  description   = "Allocated"
  comments      = "By a test"`
	var id int64

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: base + first + allocated("v4", 28, full+"\n  depends_on    = [netbox_prefix.first]"),
				Check: resource.ComposeTestCheckFunc(
					saveAvailableID(address, &id),
					resource.TestCheckResourceAttr(address, "prefix", "10.0.0.16/28"),
					resource.TestCheckResourceAttrPair(address, "vrf", "netbox_vrf.test", "id"),
					resource.TestCheckResourceAttr(address, "status", "reserved"),
					resource.TestCheckResourceAttrPair(address, "site", "netbox_site.test", "id"),
					resource.TestCheckResourceAttr(address, "is_pool", "true"),
					resource.TestCheckResourceAttr(address, "mark_utilized", "true"),
					resource.TestCheckResourceAttr(address, "description", "Allocated"),
					resource.TestCheckResourceAttr(address, "comments", "By a test"),
				),
			},
			{Config: base + allocated("v4", 28, full)},
			{Config: base + allocated("v4", 28, full), PlanOnly: true},
			{
				ResourceName:      address,
				ImportState:       true,
				ImportStateIdFunc: importWithParent(address, "parent_prefix_id"),
				ImportStateVerify: true,
			},
			{
				ResourceName:  address,
				ImportState:   true,
				ImportStateId: "prefix_id:1:2",
				ExpectError:   regexp.MustCompile("Invalid import ID"),
			},
			{
				Config:           base + allocated("v4", 28, ""),
				ConfigPlanChecks: availableAction(address, plancheck.ResourceActionUpdate),
				Check: resource.ComposeTestCheckFunc(
					sameAvailableID(address, &id),
					resource.TestCheckResourceAttr(address, "prefix", "10.0.0.16/28"),
					resource.TestCheckResourceAttrPair(address, "vrf", "netbox_vrf.test", "id"),
					resource.TestCheckResourceAttr(address, "status", "active"),
					resource.TestCheckNoResourceAttr(address, "scope_id"),
					resource.TestCheckResourceAttr(address, "is_pool", "false"),
					resource.TestCheckNoResourceAttr(address, "description"),
				),
			},
			{
				// Resized outside Terraform: that must not allocate another one.
				PreConfig: func() {
					_, _, err := availableClient(t).IpamAPI.IpamPrefixesPartialUpdate(context.Background(), id).
						PatchedWritablePrefixRequest(netbox.PatchedWritablePrefixRequest{Prefix: netbox.PtrString("10.0.0.16/29")}).Execute()
					if err != nil {
						t.Fatal(err)
					}
				},
				Config: base + allocated("v4", 28, `description = "Resized"`),
				Check: resource.ComposeTestCheckFunc(
					sameAvailableID(address, &id),
					resource.TestCheckResourceAttr(address, "prefix", "10.0.0.16/29"),
				),
			},
			{
				Config:           base + allocated("v4", 27, ""),
				ConfigPlanChecks: availableAction(address, plancheck.ResourceActionReplace),
				Check:            resource.TestCheckResourceAttr(address, "prefix_length", "27"),
			},
			{
				Config:           base + allocated("v6", 64, ""),
				ConfigPlanChecks: availableAction(address, plancheck.ResourceActionReplace),
				Check: resource.ComposeTestCheckFunc(
					saveAvailableID(address, &id),
					resource.TestCheckResourceAttr(address, "prefix", "2001:db8::/64"),
				),
			},
			{
				PreConfig: func() {
					if _, err := availableClient(t).IpamAPI.IpamPrefixesDestroy(context.Background(), id).Execute(); err != nil {
						t.Fatal(err)
					}
				},
				Config:           base + allocated("v6", 64, ""),
				ConfigPlanChecks: availableAction(address, plancheck.ResourceActionCreate),
				Check:            resource.TestCheckResourceAttr(address, "prefix", "2001:db8::/64"),
			},
		},
	})
}

func TestAccAvailableVLANResource_lifecycle(t *testing.T) {
	t.Parallel()
	testutil.TestAccPreCheck(t)
	const address = "netbox_available_vlan.test"
	slug := testutil.RandomSlug("tf-test-available")
	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterTenantCleanup(slug)
	cleanup.RegisterVLANGroupCleanup(slug + "-a")
	cleanup.RegisterVLANGroupCleanup(slug + "-b")
	base := fmt.Sprintf(`
resource "netbox_tenant" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_vlan_group" "a" {
  name = "%[1]s-a"
  slug = "%[1]s-a"
}

resource "netbox_vlan_group" "b" {
  name = "%[1]s-b"
  slug = "%[1]s-b"
}
`, slug)
	first := `
resource "netbox_vlan" "first" {
  vid   = 1
  name  = "first"
  group = netbox_vlan_group.a.id
}
`
	allocated := func(group, body string) string {
		return fmt.Sprintf(`
resource "netbox_available_vlan" "test" {
  group = %s
  name  = "allocated"
  %s
}
`, group, body)
	}
	const full = `status      = "reserved"
  tenant      = netbox_tenant.test.id
  description = "Allocated"
  comments    = "By a test"`
	var id int64

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		CheckDestroy: func(s *terraform.State) error {
			if _, httpResp, _ := availableClient(t).IpamAPI.IpamVlansRetrieve(context.Background(), id).Execute(); httpResp == nil || httpResp.StatusCode != 404 {
				return fmt.Errorf("VLAN %d still exists", id)
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: base + first + allocated("netbox_vlan_group.a.id", full+"\n  depends_on  = [netbox_vlan.first]"),
				Check: resource.ComposeTestCheckFunc(
					saveAvailableID(address, &id),
					resource.TestCheckResourceAttr(address, "vid", "2"),
					resource.TestCheckResourceAttr(address, "status", "reserved"),
					resource.TestCheckResourceAttrPair(address, "tenant", "netbox_tenant.test", "id"),
					resource.TestCheckResourceAttr(address, "description", "Allocated"),
					resource.TestCheckResourceAttr(address, "comments", "By a test"),
				),
			},
			{Config: base + allocated("netbox_vlan_group.a.id", full)},
			{Config: base + allocated("netbox_vlan_group.a.id", full), PlanOnly: true},
			{
				ResourceName:      address,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				ResourceName:    address,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithResourceIdentity,
			},
			{
				// The same group, written another way.
				Config:           base + allocated("netbox_vlan_group.a.slug", ""),
				ConfigPlanChecks: availableAction(address, plancheck.ResourceActionUpdate),
				Check: resource.ComposeTestCheckFunc(
					sameAvailableID(address, &id),
					resource.TestCheckResourceAttr(address, "vid", "2"),
					resource.TestCheckResourceAttr(address, "status", "active"),
					resource.TestCheckNoResourceAttr(address, "tenant"),
					resource.TestCheckNoResourceAttr(address, "description"),
					resource.TestCheckNoResourceAttr(address, "comments"),
				),
			},
			{
				// Moved to another group outside Terraform: moved back.
				PreConfig: func() {
					client := availableClient(t)
					groups, _, err := client.IpamAPI.IpamVlanGroupsList(context.Background()).Slug([]string{slug + "-b"}).Execute()
					if err != nil || len(groups.Results) != 1 {
						t.Fatalf("group b: %v", err)
					}
					patch := netbox.PatchedWritableVLANRequest{Group: *netbox.NewNullableInt64(&groups.Results[0].Id)}
					if _, _, err := client.IpamAPI.IpamVlansPartialUpdate(context.Background(), id).PatchedWritableVLANRequest(patch).Execute(); err != nil {
						t.Fatal(err)
					}
				},
				Config:           base + allocated("netbox_vlan_group.a.slug", ""),
				ConfigPlanChecks: availableAction(address, plancheck.ResourceActionUpdate),
				Check: resource.ComposeTestCheckFunc(
					sameAvailableID(address, &id),
					resource.TestCheckResourceAttr(address, "vid", "2"),
					resource.TestCheckResourceAttrPair(address, "group", "netbox_vlan_group.a", "slug"),
				),
			},
			{
				Config:           base + allocated("netbox_vlan_group.b.slug", ""),
				ConfigPlanChecks: availableAction(address, plancheck.ResourceActionReplace),
				Check: resource.ComposeTestCheckFunc(
					saveAvailableID(address, &id),
					resource.TestCheckResourceAttr(address, "vid", "1"),
				),
			},
			{
				PreConfig: func() {
					if _, err := availableClient(t).IpamAPI.IpamVlansDestroy(context.Background(), id).Execute(); err != nil {
						t.Fatal(err)
					}
				},
				Config:           base + allocated("netbox_vlan_group.b.slug", ""),
				ConfigPlanChecks: availableAction(address, plancheck.ResourceActionCreate),
				Check: resource.ComposeTestCheckFunc(
					saveAvailableID(address, &id),
					resource.TestCheckResourceAttr(address, "vid", "1"),
				),
			},
		},
	})
}
