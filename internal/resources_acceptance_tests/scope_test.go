package resources_acceptance_tests

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"testing"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// scopedResource is a resource whose site NetBox 4.2 replaced with a scope.
type scopedResource struct {
	address string
	// config returns the resource's configuration with the given scope attributes.
	config func(scope string) string
	// rescope gives the object another scope outside Terraform.
	rescope func(ctx context.Context, client *netbox.APIClient, id int64, scopeType string, scopeID int64) error
}

type scopeFixture struct {
	name, slug string
	resources  map[string]scopedResource
}

func newScopeFixture(t *testing.T) scopeFixture {
	name, slug := testutil.RandomName("tf-test-scope"), testutil.RandomSlug("tf-test-scope")
	prefix := testutil.RandomIPv4Prefix()

	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterPrefixCleanup(prefix)
	cleanup.RegisterClusterCleanup(name)
	cleanup.RegisterClusterTypeCleanup(slug)
	cleanup.RegisterLocationCleanup(slug)
	cleanup.RegisterSiteCleanup(slug)
	cleanup.RegisterSiteGroupCleanup(slug)
	cleanup.RegisterRegionCleanup(slug)

	return scopeFixture{name: name, slug: slug, resources: map[string]scopedResource{
		"prefix": {
			address: "netbox_prefix.test",
			config: func(scope string) string {
				return fmt.Sprintf("resource \"netbox_prefix\" \"test\" {\n  prefix = %q\n%s\n}\n", prefix, scope)
			},
			rescope: func(ctx context.Context, client *netbox.APIClient, id int64, scopeType string, scopeID int64) error {
				req := netbox.PatchedWritablePrefixRequest{}
				req.SetScopeType(scopeType)
				req.SetScopeId(scopeID)
				_, _, err := client.IpamAPI.IpamPrefixesPartialUpdate(ctx, id).PatchedWritablePrefixRequest(req).Execute()
				return err
			},
		},
		"cluster": {
			address: "netbox_cluster.test",
			config: func(scope string) string {
				return fmt.Sprintf(`
resource "netbox_cluster_type" "test" {
  name = %[1]q
  slug = %[2]q
}

resource "netbox_cluster" "test" {
  name = %[1]q
  type = netbox_cluster_type.test.id
%[3]s
}
`, name, slug, scope)
			},
			rescope: func(ctx context.Context, client *netbox.APIClient, id int64, scopeType string, scopeID int64) error {
				req := netbox.PatchedWritableClusterRequest{}
				req.SetScopeType(scopeType)
				req.SetScopeId(scopeID)
				_, _, err := client.VirtualizationAPI.VirtualizationClustersPartialUpdate(ctx, id).PatchedWritableClusterRequest(req).Execute()
				return err
			},
		},
	}}
}

// targets declares one object of each scope type.
func (f scopeFixture) targets() string {
	return fmt.Sprintf(`
resource "netbox_region" "test" {
  name = %[1]q
  slug = %[2]q
}

resource "netbox_site_group" "test" {
  name = %[1]q
  slug = %[2]q
}

resource "netbox_site" "test" {
  name   = %[1]q
  slug   = %[2]q
  status = "active"
}

resource "netbox_location" "test" {
  name = %[1]q
  slug = %[2]q
  site = netbox_site.test.id
}
`, f.name, f.slug)
}

func scopeOf(scopeType, target string) string {
	return fmt.Sprintf("  scope_type = %q\n  scope_id   = netbox_%s.test.id", scopeType, target)
}

// The deprecated site attribute and scope_type with scope_id describe the same
// scope, and switching from one to the other changes nothing in NetBox.
func TestAccScope_lifecycle(t *testing.T) {
	t.Parallel()
	const (
		siteBySlug = `  site = netbox_site.test.slug`
		siteByID   = `  site = netbox_site.test.id`
	)
	for _, kind := range []string{"prefix", "cluster"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			fixture := newScopeFixture(t)
			r := fixture.resources[kind]
			config := func(scope string) string { return fixture.targets() + r.config(scope) }

			scoped := func(scopeType, target string) resource.TestCheckFunc {
				return resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(r.address, "scope_type", scopeType),
					resource.TestCheckResourceAttrPair(r.address, "scope_id", "netbox_"+target+".test", "id"),
				)
			}
			siteScope := scoped("dcim.site", "site")
			noSite := resource.TestCheckNoResourceAttr(r.address, "site")
			step := func(scope string, action plancheck.ResourceActionType, checks ...resource.TestCheckFunc) resource.TestStep {
				return resource.TestStep{
					Config:           config(scope),
					ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(r.address, action)}},
					Check:            resource.ComposeAggregateTestCheckFunc(checks...),
				}
			}
			importStep := resource.TestStep{ResourceName: r.address, ImportState: true, ImportStateVerify: true}

			var objectID, regionID int64
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { testutil.TestAccPreCheck(t) },
				ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
				CheckDestroy:             testutil.ComposeCheckDestroy(testutil.CheckPrefixDestroy, testutil.CheckClusterDestroy),
				Steps: []resource.TestStep{
					step(siteBySlug, plancheck.ResourceActionCreate, siteScope, resource.TestCheckResourceAttr(r.address, "site", fixture.slug)),
					step(scopeOf("dcim.site", "site"), plancheck.ResourceActionNoop, siteScope),
					step(siteByID, plancheck.ResourceActionUpdate, siteScope, resource.TestCheckResourceAttrPair(r.address, "site", "netbox_site.test", "id")),
					importStep,
					step(scopeOf("dcim.region", "region"), plancheck.ResourceActionUpdate, scoped("dcim.region", "region"), noSite),
					importStep,
					step(scopeOf("dcim.sitegroup", "site_group"), plancheck.ResourceActionUpdate, scoped("dcim.sitegroup", "site_group"), noSite),
					step(scopeOf("dcim.location", "location"), plancheck.ResourceActionUpdate, scoped("dcim.location", "location"), noSite),
					step("", plancheck.ResourceActionUpdate, noSite,
						resource.TestCheckNoResourceAttr(r.address, "scope_type"),
						resource.TestCheckNoResourceAttr(r.address, "scope_id")),
					step(scopeOf("dcim.site", "site"), plancheck.ResourceActionUpdate, siteScope,
						resource.TestCheckResourceAttrPair(r.address, "site", "netbox_site.test", "id")),
					step("", plancheck.ResourceActionUpdate, noSite),
					step(siteBySlug, plancheck.ResourceActionUpdate, siteScope, func(s *terraform.State) (err error) {
						if objectID, err = refStateID(s, r.address); err != nil {
							return err
						}
						regionID, err = refStateID(s, "netbox_region.test")
						return err
					}),
					// A scope that site can't express still shows up as drift.
					func() resource.TestStep {
						drift := step(siteBySlug, plancheck.ResourceActionUpdate, siteScope)
						drift.PreConfig = func() {
							client, err := testutil.GetSharedClient()
							if err != nil {
								t.Fatal(err)
							}
							if err := r.rescope(context.Background(), client, objectID, "dcim.region", regionID); err != nil {
								t.Fatal(err)
							}
						}
						return drift
					}(),
				},
			})
		})
	}
}

// A scope created with the new attributes, whose target is created in the same apply.
func TestAccScope_create(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"prefix", "cluster"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			fixture := newScopeFixture(t)
			r := fixture.resources[kind]
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { testutil.TestAccPreCheck(t) },
				ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
				CheckDestroy:             testutil.ComposeCheckDestroy(testutil.CheckPrefixDestroy, testutil.CheckClusterDestroy),
				Steps: []resource.TestStep{{
					Config: fixture.targets() + r.config(scopeOf("dcim.site", "site")),
					Check: resource.ComposeAggregateTestCheckFunc(
						resource.TestCheckResourceAttr(r.address, "scope_type", "dcim.site"),
						resource.TestCheckResourceAttrPair(r.address, "scope_id", "netbox_site.test", "id"),
						resource.TestCheckResourceAttrPair(r.address, "site", "netbox_site.test", "id"),
					),
				}},
			})
		})
	}
}

func TestAccScope_validation(t *testing.T) {
	t.Parallel()
	fixture := newScopeFixture(t)
	var steps []resource.TestStep
	for _, kind := range []string{"prefix", "cluster"} {
		for _, invalid := range []struct{ scope, err string }{
			{"  site = \"dc1\"\n  scope_type = \"dcim.site\"\n  scope_id = 1", `Invalid Attribute Combination`},
			{"  scope_type = \"dcim.site\"", `Invalid Attribute Combination`},
			{"  scope_id = 1", `Invalid Attribute Combination`},
			{"  scope_type = \"dcim.rack\"\n  scope_id = 1", `Invalid Attribute Value Match`},
			{"  scope_type = \"dcim.site\"\n  scope_id = \"dc1\"", `a number is required`},
			{"  scope_type = \"dcim.site\"\n  scope_id = 0", `must be at least 1`},
		} {
			steps = append(steps, resource.TestStep{
				Config:      fixture.resources[kind].config(invalid.scope),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(invalid.err),
			})
		}
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps:                    steps,
	})
}

// Wireless LANs have a scope, but never had a site attribute.
func TestAccWirelessLANResource_scope(t *testing.T) {
	t.Parallel()
	const address = "netbox_wireless_lan.test"
	fixture := newScopeFixture(t)
	step := func(scope string, action plancheck.ResourceActionType, checks ...resource.TestCheckFunc) resource.TestStep {
		return resource.TestStep{
			Config:           fixture.targets() + fmt.Sprintf("resource \"netbox_wireless_lan\" \"test\" {\n  ssid = %q\n%s\n}\n", fixture.slug, scope),
			ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, action)}},
			Check:            resource.ComposeAggregateTestCheckFunc(checks...),
		}
	}
	steps := []resource.TestStep{}
	for i, target := range []struct{ scopeType, resource string }{
		{"dcim.region", "region"}, {"dcim.sitegroup", "site_group"}, {"dcim.site", "site"}, {"dcim.location", "location"},
	} {
		action := plancheck.ResourceActionUpdate
		if i == 0 {
			action = plancheck.ResourceActionCreate
		}
		steps = append(steps, step(scopeOf(target.scopeType, target.resource), action,
			resource.TestCheckResourceAttr(address, "scope_type", target.scopeType),
			resource.TestCheckResourceAttrPair(address, "scope_id", "netbox_"+target.resource+".test", "id"),
		))
	}
	steps = append(steps,
		resource.TestStep{ResourceName: address, ImportState: true, ImportStateVerify: true},
		step("", plancheck.ResourceActionUpdate,
			resource.TestCheckNoResourceAttr(address, "scope_type"),
			resource.TestCheckNoResourceAttr(address, "scope_id"),
			func(s *terraform.State) error {
				id, err := refStateID(s, address)
				if err != nil {
					return err
				}
				object := fmt.Sprintf("wireless/wireless-lans/%d/", id)
				_, got, err := netboxAPI(http.MethodGet, object, nil)
				if err == nil && got["scope_id"] != nil {
					err = fmt.Errorf("the scope is still %v %v", got["scope_type"], got["scope_id"])
				}
				return err
			}),
	)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		CheckDestroy:             testutil.CheckWirelessLANDestroy,
		Steps:                    steps,
	})
}
