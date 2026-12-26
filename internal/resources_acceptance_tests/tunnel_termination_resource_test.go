package resources_acceptance_tests

import (
	"context"
	"fmt"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccTunnelTerminationResource_basic(t *testing.T) {
	t.Parallel()

	tunnelName := testutil.RandomName("tf-test-tunnel-for-term")

	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterTunnelCleanup(tunnelName)
	cleanup.RegisterTunnelTerminationCleanup(tunnelName)
	cleanup.RegisterTunnelTerminationTargetCleanup(tunnelName)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		CheckDestroy:             testutil.CheckTunnelTerminationDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccTunnelTerminationResourceConfig_basic(tunnelName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("netbox_tunnel_termination.test", "id"),
					resource.TestCheckResourceAttrSet("netbox_tunnel_termination.test", "tunnel"),
					resource.TestCheckResourceAttr("netbox_tunnel_termination.test", "termination_type", "dcim.device"),
					resource.TestCheckResourceAttr("netbox_tunnel_termination.test", "role", "peer"),
				),
			},
			{
				Config:   testAccTunnelTerminationResourceConfig_basic(tunnelName),
				PlanOnly: true,
			},
		},
	})
}

func TestAccTunnelTerminationResource_full(t *testing.T) {
	t.Parallel()

	tunnelName := testutil.RandomName("tf-test-tunnel-full")
	tagName1 := testutil.RandomName("tag1")
	tagSlug1 := testutil.RandomSlug("tag1")
	tagName2 := testutil.RandomName("tag2")
	tagSlug2 := testutil.RandomSlug("tag2")
	ipAddress := testutil.RandomIPv4Address()

	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterTunnelCleanup(tunnelName)
	cleanup.RegisterTunnelTerminationCleanup(tunnelName)
	cleanup.RegisterTunnelTerminationTargetCleanup(tunnelName)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		CheckDestroy:             testutil.CheckTunnelTerminationDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccTunnelTerminationResourceConfig_full(tunnelName, tagName1, tagSlug1, tagName2, tagSlug2, ipAddress),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("netbox_tunnel_termination.test", "id"),
					resource.TestCheckResourceAttrSet("netbox_tunnel_termination.test", "tunnel"),
					resource.TestCheckResourceAttr("netbox_tunnel_termination.test", "termination_type", "dcim.device"),
					resource.TestCheckResourceAttr("netbox_tunnel_termination.test", "role", "hub"),
					resource.TestCheckResourceAttrSet("netbox_tunnel_termination.test", "outside_ip"),
					resource.TestCheckResourceAttr("netbox_tunnel_termination.test", "tags.#", "2"),
				),
			},
			{
				Config:   testAccTunnelTerminationResourceConfig_full(tunnelName, tagName1, tagSlug1, tagName2, tagSlug2, ipAddress),
				PlanOnly: true,
			},
			{
				Config: testAccTunnelTerminationResourceConfig_fullUpdate(tunnelName, tagName1, tagSlug1, tagName2, tagSlug2, ipAddress),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("netbox_tunnel_termination.test", "role", "peer"),
				),
			},
			{
				Config:   testAccTunnelTerminationResourceConfig_fullUpdate(tunnelName, tagName1, tagSlug1, tagName2, tagSlug2, ipAddress),
				PlanOnly: true,
			},
		},
	})
}

func TestAccTunnelTerminationResource_tagLifecycle(t *testing.T) {
	t.Parallel()

	tunnelName := testutil.RandomName("tf-test-tunnel-term-tags")
	tag1Slug := testutil.RandomSlug("tag1")
	tag2Slug := testutil.RandomSlug("tag2")
	tag3Slug := testutil.RandomSlug("tag3")

	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterTunnelCleanup(tunnelName)
	cleanup.RegisterTunnelTerminationCleanup(tunnelName)
	cleanup.RegisterTunnelTerminationTargetCleanup(tunnelName)
	cleanup.RegisterTagCleanup(tag1Slug)
	cleanup.RegisterTagCleanup(tag2Slug)
	cleanup.RegisterTagCleanup(tag3Slug)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		CheckDestroy:             testutil.CheckTunnelTerminationDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccTunnelTerminationResourceConfig_tags(tunnelName, tag1Slug, tag2Slug, tag3Slug, caseTag1Tag2),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("netbox_tunnel_termination.test", "tags.#", "2"),
					resource.TestCheckTypeSetElemAttr("netbox_tunnel_termination.test", "tags.*", tag1Slug),
					resource.TestCheckTypeSetElemAttr("netbox_tunnel_termination.test", "tags.*", tag2Slug),
				),
			},
			{
				Config: testAccTunnelTerminationResourceConfig_tags(tunnelName, tag1Slug, tag2Slug, tag3Slug, caseTag1Uscore2),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("netbox_tunnel_termination.test", "tags.#", "2"),
					resource.TestCheckTypeSetElemAttr("netbox_tunnel_termination.test", "tags.*", tag1Slug),
					resource.TestCheckTypeSetElemAttr("netbox_tunnel_termination.test", "tags.*", tag2Slug),
				),
			},
			{
				Config: testAccTunnelTerminationResourceConfig_tags(tunnelName, tag1Slug, tag2Slug, tag3Slug, caseTag3),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("netbox_tunnel_termination.test", "tags.#", "1"),
					resource.TestCheckTypeSetElemAttr("netbox_tunnel_termination.test", "tags.*", tag3Slug),
				),
			},
			{
				Config: testAccTunnelTerminationResourceConfig_tags(tunnelName, tag1Slug, tag2Slug, tag3Slug, tagsEmpty),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("netbox_tunnel_termination.test", "tags.#", "0"),
				),
			},
		},
	})
}

func TestAccTunnelTerminationResource_tagOrderInvariance(t *testing.T) {
	t.Parallel()

	tunnelName := testutil.RandomName("tf-test-tunnel-term-tag-order")
	tag1Slug := testutil.RandomSlug("tag1")
	tag2Slug := testutil.RandomSlug("tag2")

	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterTunnelCleanup(tunnelName)
	cleanup.RegisterTunnelTerminationCleanup(tunnelName)
	cleanup.RegisterTunnelTerminationTargetCleanup(tunnelName)
	cleanup.RegisterTagCleanup(tag1Slug)
	cleanup.RegisterTagCleanup(tag2Slug)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		CheckDestroy:             testutil.CheckTunnelTerminationDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccTunnelTerminationResourceConfig_tagsOrder(tunnelName, tag1Slug, tag2Slug, caseTag1Tag2),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("netbox_tunnel_termination.test", "tags.#", "2"),
					resource.TestCheckTypeSetElemAttr("netbox_tunnel_termination.test", "tags.*", tag1Slug),
					resource.TestCheckTypeSetElemAttr("netbox_tunnel_termination.test", "tags.*", tag2Slug),
				),
			},
			{
				Config: testAccTunnelTerminationResourceConfig_tagsOrder(tunnelName, tag1Slug, tag2Slug, caseTag2Uscore1),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("netbox_tunnel_termination.test", "tags.#", "2"),
					resource.TestCheckTypeSetElemAttr("netbox_tunnel_termination.test", "tags.*", tag1Slug),
					resource.TestCheckTypeSetElemAttr("netbox_tunnel_termination.test", "tags.*", tag2Slug),
				),
			},
		},
	})
}

func TestAccTunnelTerminationResource_update(t *testing.T) {
	t.Parallel()

	tunnelName := testutil.RandomName("tf-test-tunnel-for-term-upd")

	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterTunnelCleanup(tunnelName)
	cleanup.RegisterTunnelTerminationCleanup(tunnelName)
	cleanup.RegisterTunnelTerminationTargetCleanup(tunnelName)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		CheckDestroy:             testutil.CheckTunnelTerminationDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccTunnelTerminationResourceConfig_withRole(tunnelName, "peer"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("netbox_tunnel_termination.test", "role", "peer"),
				),
			},
			{
				Config:   testAccTunnelTerminationResourceConfig_withRole(tunnelName, "peer"),
				PlanOnly: true,
			},
			{
				Config: testAccTunnelTerminationResourceConfig_withRole(tunnelName, "hub"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("netbox_tunnel_termination.test", "role", "hub"),
				),
			},
			{
				Config:   testAccTunnelTerminationResourceConfig_withRole(tunnelName, "hub"),
				PlanOnly: true,
			},
			{
				Config: testAccTunnelTerminationResourceConfig_withRole(tunnelName, "spoke"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("netbox_tunnel_termination.test", "role", "spoke"),
				),
			},
		},
	})
}

func TestAccTunnelTerminationResource_import(t *testing.T) {
	t.Parallel()

	tunnelName := testutil.RandomName("tf-test-tunnel-for-term-imp")

	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterTunnelCleanup(tunnelName)
	cleanup.RegisterTunnelTerminationCleanup(tunnelName)
	cleanup.RegisterTunnelTerminationTargetCleanup(tunnelName)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		CheckDestroy:             testutil.CheckTunnelTerminationDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccTunnelTerminationResourceConfig_basic(tunnelName),
			},
			{
				ResourceName:            "netbox_tunnel_termination.test",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"tunnel"},
			},
			{
				Config:   testAccTunnelTerminationResourceConfig_basic(tunnelName),
				PlanOnly: true,
			},
		},
	})
}

func TestAccTunnelTerminationResource_externalDeletion(t *testing.T) {
	t.Parallel()

	tunnelName := testutil.RandomName("tf-test-tunnel-for-term-extdel")

	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterTunnelCleanup(tunnelName)
	cleanup.RegisterTunnelTerminationCleanup(tunnelName)
	cleanup.RegisterTunnelTerminationTargetCleanup(tunnelName)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccTunnelTerminationResourceConfig_basic(tunnelName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("netbox_tunnel_termination.test", "id"),
				),
			},
			{
				PreConfig: func() {
					client, err := testutil.GetSharedClient()
					if err != nil {
						t.Fatalf("Failed to get shared client: %v", err)
					}
					// Find tunnel termination by filtering for tunnel name
					items, _, err := client.VpnAPI.VpnTunnelTerminationsList(context.Background()).Tunnel([]string{tunnelName}).Execute()
					if err != nil || items == nil || len(items.Results) == 0 {
						t.Fatalf("Failed to find tunnel termination for external deletion: %v", err)
					}
					itemID := items.Results[0].Id
					_, err = client.VpnAPI.VpnTunnelTerminationsDestroy(context.Background(), itemID).Execute()
					if err != nil {
						t.Fatalf("Failed to externally delete tunnel termination: %v", err)
					}
					t.Logf("Successfully externally deleted tunnel termination with ID: %d", itemID)
				},
				RefreshState:       true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func testAccTunnelTerminationResourceConfig_full(tunnelName, tagName1, tagSlug1, tagName2, tagSlug2, ipAddress string) string {
	return testutil.TunnelTerminationTargetConfig(tunnelName) + fmt.Sprintf(`
resource "netbox_tunnel" "test" {
  name          = %[1]q
  encapsulation = "ipsec-tunnel"
}

resource "netbox_tag" "tag1" {
  name = %[2]q
  slug = %[3]q
}

resource "netbox_tag" "tag2" {
  name = %[4]q
  slug = %[5]q
}

resource "netbox_ip_address" "outside" {
	address = %[6]q
  status  = "active"
}

resource "netbox_tunnel_termination" "test" {
  tunnel           = netbox_tunnel.test.id
  termination_type = "dcim.device"
  termination_id   = netbox_device.tt_target.id
  role             = "hub"
  outside_ip       = netbox_ip_address.outside.id

	tags = [netbox_tag.tag1.slug, netbox_tag.tag2.slug]
}
`, tunnelName, tagName1, tagSlug1, tagName2, tagSlug2, ipAddress)
}

func testAccTunnelTerminationResourceConfig_fullUpdate(tunnelName, tagName1, tagSlug1, tagName2, tagSlug2, ipAddress string) string {
	return testutil.TunnelTerminationTargetConfig(tunnelName) + fmt.Sprintf(`
resource "netbox_tunnel" "test" {
  name          = %[1]q
  encapsulation = "ipsec-tunnel"
}

resource "netbox_tag" "tag1" {
  name = %[2]q
  slug = %[3]q
}

resource "netbox_tag" "tag2" {
  name = %[4]q
  slug = %[5]q
}

resource "netbox_ip_address" "outside" {
	address = %[6]q
  status  = "active"
}

resource "netbox_tunnel_termination" "test" {
  tunnel           = netbox_tunnel.test.id
  termination_type = "dcim.device"
  termination_id   = netbox_device.tt_target.id
  role             = "peer"
  outside_ip       = netbox_ip_address.outside.id

	tags = [netbox_tag.tag1.slug, netbox_tag.tag2.slug]
}
`, tunnelName, tagName1, tagSlug1, tagName2, tagSlug2, ipAddress)
}

func TestAccConsistency_TunnelTermination_LiteralNames(t *testing.T) {
	t.Parallel()

	tunnelName := testutil.RandomName("tunnel")
	tagName1 := testutil.RandomName("tag1")
	tagSlug1 := testutil.RandomSlug("tag1")
	tagName2 := testutil.RandomName("tag2")
	tagSlug2 := testutil.RandomSlug("tag2")

	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterTunnelCleanup(tunnelName)
	cleanup.RegisterTunnelTerminationCleanup(tunnelName)
	cleanup.RegisterTunnelTerminationTargetCleanup(tunnelName)
	cleanup.RegisterTagCleanup(tagSlug1)
	cleanup.RegisterTagCleanup(tagSlug2)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccTunnelTerminationConsistencyLiteralNamesConfig(tunnelName, tagName1, tagSlug1, tagName2, tagSlug2),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("netbox_tunnel_termination.test", "id"),
					resource.TestCheckResourceAttr("netbox_tunnel_termination.test", "tags.#", "2"),
				),
			},
			{
				PlanOnly: true,
				Config:   testAccTunnelTerminationConsistencyLiteralNamesConfig(tunnelName, tagName1, tagSlug1, tagName2, tagSlug2),
			},
		},
	})
}

func testAccTunnelTerminationResourceConfig_basic(tunnelName string) string {
	return testutil.TunnelTerminationTargetConfig(tunnelName) + `
resource "netbox_tunnel" "test" {
  name          = "` + tunnelName + `"
  encapsulation = "ipsec-tunnel"
}

resource "netbox_tunnel_termination" "test" {
  tunnel           = netbox_tunnel.test.id
  termination_type = "dcim.device"
  termination_id   = netbox_device.tt_target.id
  role             = "peer"
}
`
}

func testAccTunnelTerminationConsistencyLiteralNamesConfig(tunnelName, tagName1, tagSlug1, tagName2, tagSlug2 string) string {
	return testutil.TunnelTerminationTargetConfig(tunnelName) + fmt.Sprintf(`
resource "netbox_tag" "tag1" {
	name = %[2]q
	slug = %[3]q
}

resource "netbox_tag" "tag2" {
	name = %[4]q
	slug = %[5]q
}

resource "netbox_tunnel" "test" {
	name          = %[1]q
	encapsulation = "ipsec-tunnel"
}

resource "netbox_tunnel_termination" "test" {
	tunnel           = netbox_tunnel.test.id
	termination_type = "dcim.device"
	termination_id   = netbox_device.tt_target.id
	role             = "peer"

	tags = [netbox_tag.tag1.slug, netbox_tag.tag2.slug]
}
`, tunnelName, tagName1, tagSlug1, tagName2, tagSlug2)
}

func testAccTunnelTerminationResourceConfig_withRole(tunnelName, role string) string {
	return testutil.TunnelTerminationTargetConfig(tunnelName) + `
resource "netbox_tunnel" "test" {
  name          = "` + tunnelName + `"
  encapsulation = "ipsec-tunnel"
}

resource "netbox_tunnel_termination" "test" {
  tunnel           = netbox_tunnel.test.id
  termination_type = "dcim.device"
  termination_id   = netbox_device.tt_target.id
  role             = "` + role + `"
}
`
}

func TestAccTunnelTerminationResource_removeOptionalFields(t *testing.T) {
	t.Parallel()
	testutil.TestAccPreCheck(t)

	tunnelName := testutil.RandomName("tf-test-tunnel-opt")
	ipAddress := testutil.RandomIPv4Address()

	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterTunnelCleanup(tunnelName)
	cleanup.RegisterTunnelTerminationCleanup(tunnelName)
	cleanup.RegisterTunnelTerminationTargetCleanup(tunnelName)

	// NetBox 4.5 made termination_id mandatory, so the termination can only be
	// cleared on older releases; outside_ip can always be cleared.
	canClearTermination := !testutil.NetBoxAtLeast(t, 4, 5)
	removedTermination := ""
	removedChecks := []resource.TestCheckFunc{
		// role must remain as it's required by the API
		resource.TestCheckResourceAttr("netbox_tunnel_termination.test", "role", "hub"),
		resource.TestCheckNoResourceAttr("netbox_tunnel_termination.test", "outside_ip"),
	}
	if canClearTermination {
		removedChecks = append(removedChecks, resource.TestCheckNoResourceAttr("netbox_tunnel_termination.test", "termination_id"))
	} else {
		removedTermination = "termination_id   = netbox_device.tt_target.id"
		removedChecks = append(removedChecks, resource.TestCheckResourceAttrPair("netbox_tunnel_termination.test", "termination_id", "netbox_device.tt_target", "id"))
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		CheckDestroy:             testutil.CheckTunnelTerminationDestroy,
		Steps: []resource.TestStep{
			{
				Config: testutil.TunnelTerminationTargetConfig(tunnelName) + fmt.Sprintf(`
resource "netbox_tunnel" "test" {
  name          = %[1]q
  encapsulation = "ipsec-tunnel"
}

resource "netbox_ip_address" "test" {
  address = %[2]q
  status  = "active"
}

resource "netbox_tunnel_termination" "test" {
  tunnel           = netbox_tunnel.test.id
  termination_type = "dcim.device"
  termination_id   = netbox_device.tt_target.id
  role             = "hub"
  outside_ip       = netbox_ip_address.test.id
}
`, tunnelName, ipAddress),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("netbox_tunnel_termination.test", "role", "hub"),
					resource.TestCheckResourceAttrPair("netbox_tunnel_termination.test", "termination_id", "netbox_device.tt_target", "id"),
					resource.TestCheckResourceAttrSet("netbox_tunnel_termination.test", "outside_ip"),
				),
			},
			{
				Config: testutil.TunnelTerminationTargetConfig(tunnelName) + fmt.Sprintf(`
resource "netbox_tunnel" "test" {
  name          = %[1]q
  encapsulation = "ipsec-tunnel"
}

resource "netbox_ip_address" "test" {
  address = %[2]q
  status  = "active"
}

resource "netbox_tunnel_termination" "test" {
  tunnel           = netbox_tunnel.test.id
  termination_type = "dcim.device"
  role             = "hub"
  %[3]s
}
`, tunnelName, ipAddress, removedTermination),
				Check: resource.ComposeAggregateTestCheckFunc(removedChecks...),
			},
		},
	})
}

func TestAccTunnelTerminationResource_validationErrors(t *testing.T) {
	testutil.RunMultiValidationErrorTest(t, testutil.MultiValidationErrorTestConfig{
		ResourceName: "netbox_tunnel_termination",
		TestCases: map[string]testutil.ValidationErrorCase{
			"missing_tunnel": {
				Config: func() string {
					return `
provider "netbox" {}

resource "netbox_site" "test" {
  name = "test-site"
  slug = "test-site"
}

resource "netbox_device_role" "test" {
  name = "test-role"
  slug = "test-role"
}

resource "netbox_device_type" "test" {
  model        = "test-device-type"
  slug         = "test-device-type"
  manufacturer = "test-manufacturer"
}

resource "netbox_device" "test" {
  name        = "test-device"
  device_type = netbox_device_type.test.id
  role        = netbox_device_role.test.id
  site        = netbox_site.test.id
}

resource "netbox_tunnel_termination" "test" {
  # tunnel missing
  termination_type = "dcim.device"
  termination_id   = netbox_device.test.id
}
`
				},
				ExpectedError: testutil.ErrPatternRequired,
			},
			"missing_termination_type": {
				Config: func() string {
					return `
provider "netbox" {}

resource "netbox_tunnel" "test" {
  name          = "test-tunnel"
  encapsulation = "ipsec-transport"
}

resource "netbox_site" "test" {
  name = "test-site"
  slug = "test-site"
}

resource "netbox_device_role" "test" {
  name = "test-role"
  slug = "test-role"
}

resource "netbox_device_type" "test" {
  model        = "test-device-type"
  slug         = "test-device-type"
  manufacturer = "test-manufacturer"
}

resource "netbox_device" "test" {
  name        = "test-device"
  device_type = netbox_device_type.test.id
  role        = netbox_device_role.test.id
  site        = netbox_site.test.id
}

resource "netbox_tunnel_termination" "test" {
  tunnel = netbox_tunnel.test.id
  # termination_type missing
  termination_id = netbox_device.test.id
}
`
				},
				ExpectedError: testutil.ErrPatternRequired,
			},
		},
	})
}

func testAccTunnelTerminationResourceConfig_tags(tunnelName, tag1Slug, tag2Slug, tag3Slug, tagCase string) string {
	var tagsConfig string
	switch tagCase {
	case caseTag1Tag2:
		tagsConfig = tagsDoubleSlug
	case caseTag1Uscore2:
		tagsConfig = tagsDoubleSlug
	case caseTag3:
		tagsConfig = tagsSingleSlug
	case tagsEmpty:
		tagsConfig = tagsEmpty
	}

	return testutil.TunnelTerminationTargetConfig(tunnelName) + fmt.Sprintf(`
resource "netbox_tunnel" "test" {
	name          = %[1]q
	encapsulation = "ipsec-tunnel"
}

resource "netbox_tag" "tag1" {
	name = "Tag1-%[2]s"
	slug = %[2]q
}

resource "netbox_tag" "tag2" {
	name = "Tag2-%[3]s"
	slug = %[3]q
}

resource "netbox_tag" "tag3" {
	name = "Tag3-%[4]s"
	slug = %[4]q
}

resource "netbox_tunnel_termination" "test" {
	tunnel           = netbox_tunnel.test.id
	termination_type = "dcim.device"
	termination_id   = netbox_device.tt_target.id
	role             = "peer"
	%[5]s
}
`, tunnelName, tag1Slug, tag2Slug, tag3Slug, tagsConfig)
}

func testAccTunnelTerminationResourceConfig_tagsOrder(tunnelName, tag1Slug, tag2Slug, tagCase string) string {
	var tagsConfig string
	switch tagCase {
	case caseTag1Tag2:
		tagsConfig = tagsDoubleSlug
	case caseTag2Uscore1:
		tagsConfig = tagsDoubleSlugReversed
	}

	return testutil.TunnelTerminationTargetConfig(tunnelName) + fmt.Sprintf(`
resource "netbox_tunnel" "test" {
	name          = %[1]q
	encapsulation = "ipsec-tunnel"
}

resource "netbox_tag" "tag1" {
	name = "Tag1-%[2]s"
	slug = %[2]q
}

resource "netbox_tag" "tag2" {
	name = "Tag2-%[3]s"
	slug = %[3]q
}

resource "netbox_tunnel_termination" "test" {
	tunnel           = netbox_tunnel.test.id
	termination_type = "dcim.device"
	termination_id   = netbox_device.tt_target.id
	role             = "peer"
	%[4]s
}
`, tunnelName, tag1Slug, tag2Slug, tagsConfig)
}

// Interfaces and VM interfaces are what NetBox's UI attaches tunnels to.
func TestAccTunnelTerminationResource_interfaceTypes(t *testing.T) {
	t.Parallel()

	tunnelName := testutil.RandomName("tf-test-tunnel-iface")

	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterTunnelTerminationTargetCleanup(tunnelName)
	cleanup.RegisterVirtualMachineCleanup(tunnelName + "-vm")
	cleanup.RegisterTunnelCleanup(tunnelName)
	cleanup.RegisterTunnelTerminationCleanup(tunnelName)

	step := func(terminationType, target string) resource.TestStep {
		return resource.TestStep{
			Config: testAccTunnelTerminationResourceConfig_target(tunnelName, terminationType, target),
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("netbox_tunnel_termination.test", "termination_type", terminationType),
				resource.TestCheckResourceAttrPair("netbox_tunnel_termination.test", "termination_id", target, "id"),
				resource.TestCheckResourceAttr("data.netbox_tunnel_termination.test", "termination_type", terminationType),
				resource.TestCheckResourceAttrPair("data.netbox_tunnel_termination.test", "termination_id", target, "id"),
			),
		}
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		CheckDestroy:             testutil.CheckTunnelTerminationDestroy,
		Steps: []resource.TestStep{
			step("dcim.interface", "netbox_interface.test"),
			{
				ResourceName:            "netbox_tunnel_termination.test",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"tunnel"},
			},
			step("virtualization.vminterface", "netbox_vm_interface.test"),
			// The types accepted before remain valid.
			step("virtualization.virtualmachine", "netbox_virtual_machine.test"),
			step("dcim.device", "netbox_device.tt_target"),
		},
	})
}

func testAccTunnelTerminationResourceConfig_target(tunnelName, terminationType, target string) string {
	return testutil.TunnelTerminationTargetConfig(tunnelName) + fmt.Sprintf(`
resource "netbox_interface" "test" {
  name   = "eth0"
  device = netbox_device.tt_target.id
  type   = "virtual"
}

resource "netbox_virtual_machine" "test" {
  name = "%[1]s-vm"
  site = netbox_site.tt_target.id
}

resource "netbox_vm_interface" "test" {
  name            = "eth0"
  virtual_machine = netbox_virtual_machine.test.id
}

resource "netbox_tunnel" "test" {
  name          = %[1]q
  encapsulation = "ipsec-tunnel"
}

resource "netbox_tunnel_termination" "test" {
  tunnel           = netbox_tunnel.test.id
  termination_type = %[2]q
  termination_id   = %[3]s.id
  role             = "peer"
}

data "netbox_tunnel_termination" "test" {
  id         = netbox_tunnel_termination.test.id
  depends_on = [netbox_tunnel_termination.test]
}
`, tunnelName, terminationType, target)
}
