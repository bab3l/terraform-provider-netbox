package datasources_acceptance_tests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// The prefix, prefixes and cluster data sources report every scope as
// scope_type and scope_id, and a site also through the deprecated attributes.
func TestAccScopeDataSources(t *testing.T) {
	t.Parallel()

	name, slug := testutil.RandomName("tf-test-ds-scope"), testutil.RandomSlug("tf-test-ds-scope")
	sitePrefix, regionPrefix := testutil.RandomIPv4Prefix(), testutil.RandomIPv4Prefix()

	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterPrefixCleanup(sitePrefix)
	cleanup.RegisterPrefixCleanup(regionPrefix)
	cleanup.RegisterClusterCleanup(name + "-site")
	cleanup.RegisterClusterCleanup(name + "-region")
	cleanup.RegisterClusterTypeCleanup(slug)
	cleanup.RegisterSiteCleanup(slug)
	cleanup.RegisterRegionCleanup(slug)

	config := fmt.Sprintf(`
resource "netbox_region" "test" {
  name = %[1]q
  slug = %[2]q
}

resource "netbox_site" "test" {
  name   = %[1]q
  slug   = %[2]q
  status = "active"
}

resource "netbox_cluster_type" "test" {
  name = %[1]q
  slug = %[2]q
}
`, name, slug)

	var checks []resource.TestCheckFunc
	for key, prefix := range map[string]string{"site": sitePrefix, "region": regionPrefix} {
		config += fmt.Sprintf(`
resource "netbox_prefix" %[1]q {
  prefix     = %[2]q
  scope_type = "dcim.%[1]s"
  scope_id   = netbox_%[1]s.test.id
}

resource "netbox_cluster" %[1]q {
  name       = "%[3]s-%[1]s"
  type       = netbox_cluster_type.test.id
  scope_type = "dcim.%[1]s"
  scope_id   = netbox_%[1]s.test.id
}

data "netbox_prefix" %[1]q {
  id = netbox_prefix.%[1]s.id
}

data "netbox_cluster" %[1]q {
  id = netbox_cluster.%[1]s.id
}

data "netbox_prefixes" %[1]q {
  filter {
    name   = "scope_type"
    values = ["dcim.%[1]s"]
  }
  filter {
    name   = "scope_id"
    values = [netbox_%[1]s.test.id]
  }
  depends_on = [netbox_prefix.%[1]s]
}
`, key, prefix, name)

		target := "netbox_" + key + ".test"
		for _, object := range []string{"prefix", "cluster"} {
			address := fmt.Sprintf("data.netbox_%s.%s", object, key)
			checks = append(checks,
				resource.TestCheckResourceAttr(address, "scope_type", "dcim."+key),
				resource.TestCheckResourceAttrPair(address, "scope_id", target, "id"),
			)
			if key == "site" {
				checks = append(checks, resource.TestCheckResourceAttr(address, "site", name))
			} else {
				checks = append(checks, resource.TestCheckNoResourceAttr(address, "site"))
			}
		}
		list := "data.netbox_prefixes." + key
		checks = append(checks,
			resource.TestCheckResourceAttr(list, "prefixes.#", "1"),
			resource.TestCheckResourceAttr(list, "prefixes.0.prefix", prefix),
			resource.TestCheckResourceAttr(list, "prefixes.0.scope_type", "dcim."+key),
			resource.TestCheckResourceAttrPair(list, "prefixes.0.scope_id", target, "id"),
		)
	}
	checks = append(checks,
		resource.TestCheckResourceAttrPair("data.netbox_prefix.site", "site_id", "netbox_site.test", "id"),
		resource.TestCheckNoResourceAttr("data.netbox_prefix.region", "site_id"),
	)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		CheckDestroy:             testutil.ComposeCheckDestroy(testutil.CheckPrefixDestroy, testutil.CheckClusterDestroy),
		Steps: []resource.TestStep{
			{Config: config, Check: resource.ComposeAggregateTestCheckFunc(checks...)},
			{
				Config: `
data "netbox_prefixes" "test" {
  filter {
    name   = "scope_type"
    values = ["dcim.site", "dcim.region"]
  }
}
`,
				ExpectError: regexp.MustCompile("requires exactly one value"),
			},
		},
	})
}

func TestAccWirelessLANDataSource_scope(t *testing.T) {
	t.Parallel()
	slug := testutil.RandomSlug("tf-test-ds-wlan-scope")
	const address = "data.netbox_wireless_lan.test"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		CheckDestroy:             testutil.CheckWirelessLANDestroy,
		Steps: []resource.TestStep{{
			Config: fmt.Sprintf(`
resource "netbox_region" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_wireless_lan" "test" {
  ssid       = %[1]q
  scope_type = "dcim.region"
  scope_id   = netbox_region.test.id
}

data "netbox_wireless_lan" "test" {
  id = netbox_wireless_lan.test.id
}
`, slug),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(address, "scope_type", "dcim.region"),
				resource.TestCheckResourceAttrPair(address, "scope_id", "netbox_region.test", "id"),
			),
		}},
	})
}
