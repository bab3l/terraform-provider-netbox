package resources_acceptance_tests

import (
	"fmt"
	"math/rand/v2"
	"regexp"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

const ipRangeAddress = "netbox_ip_range.test"

// ipRangeTest has a VRF of its own, so that its ranges overlap with no others.
type ipRangeTest struct{ name, path, subnet string }

func newIPRangeTest(t *testing.T) *ipRangeTest {
	r := &ipRangeTest{name: testutil.RandomSlug("tf-test-range"), subnet: fmt.Sprintf("10.%d.%d", rand.IntN(256), rand.IntN(256))} //nolint:gosec // Not a secret.
	testutil.NewCleanupResource(t).RegisterObjectCleanup("ipam/vrfs/", "name", r.name)
	return r
}

func (r *ipRangeTest) config(start, end, more string) string {
	return fmt.Sprintf("resource \"netbox_vrf\" \"test\" {\n  name = %q\n}\n\nresource \"netbox_ip_range\" \"test\" {\n  vrf = netbox_vrf.test.id\n  start_address = %q\n  end_address = %q\n%s}\n", r.name, start, end, more)
}

func (r *ipRangeTest) has(start, end, netboxStart, netboxEnd string) resource.TestCheckFunc {
	return resource.ComposeTestCheckFunc(
		saveAPIPath(ipRangeAddress, "ipam/ip-ranges/", &r.path),
		resource.TestCheckResourceAttr(ipRangeAddress, "start_address", start),
		resource.TestCheckResourceAttr(ipRangeAddress, "end_address", end),
		apiFields(&r.path, map[string]any{"start_address": netboxStart, "end_address": netboxEnd}),
	)
}

// importIPRange imports the range, and fails if that would change it.
func importIPRange(config string, kind resource.ImportStateKind) resource.TestStep {
	return resource.TestStep{ResourceName: ipRangeAddress, Config: config, ImportState: true, ImportStateKind: kind}
}

func TestAccIPRangeResource_prefixLength(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()
	r := newIPRangeTest(t)
	start, end := r.subnet+".10", r.subnet+".20"
	update := expectAction(ipRangeAddress, plancheck.ResourceActionUpdate)
	withPrefix := r.config(start+"/24", end+"/24", "")
	const allocated = `
resource "netbox_available_ip_address" "test" {
  ip_range_id = netbox_ip_range.test.id
}

data "netbox_ip_range" "test" {
  start_address = netbox_ip_range.test.start_address
  end_address   = netbox_ip_range.test.end_address
  depends_on    = [netbox_ip_range.test]
}
`
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: r.config(start, end, ""), Check: r.has(start, end, start+"/32", end+"/32")},
			importIPRange(r.config(start, end, ""), resource.ImportBlockWithID),
			importIPRange(r.config(start, end, ""), resource.ImportBlockWithResourceIdentity),
			// In place, not by replacing the range.
			{Config: withPrefix, ConfigPlanChecks: update, Check: r.has(start+"/24", end+"/24", start+"/24", end+"/24")},
			importIPRange(withPrefix, resource.ImportBlockWithID),
			importIPRange(withPrefix, resource.ImportBlockWithResourceIdentity),
			{Config: withPrefix + allocated, Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("netbox_available_ip_address.test", "address", start+"/24"),
				resource.TestCheckResourceAttrPair("data.netbox_ip_range.test", "id", ipRangeAddress, "id"),
			)},
			{
				PreConfig:        patchAPI(t, &r.path, map[string]any{"start_address": start + "/25", "end_address": end + "/25"}),
				Config:           withPrefix,
				ConfigPlanChecks: update, Check: r.has(start+"/24", end+"/24", start+"/24", end+"/24"),
			},
			{Config: r.config(start, end, ""), ConfigPlanChecks: update, Check: r.has(start, end, start+"/32", end+"/32")},
		},
	})
}

// Changes in NetBox show in the plan, also without a configured prefix length.
func TestAccIPRangeResource_outsideChange(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()
	for name, tt := range map[string]struct{ start, end, outsideStart, outsideEnd, host string }{
		"IPv4 prefix length": {".10", ".20", ".10/24", ".20/24", "/32"},
		"IPv4 address":       {".10", ".20", ".11/32", ".21/32", "/32"},
		"IPv6 prefix length": {"2001:0DB8:78::0010", "2001:0DB8:78::0020", "2001:db8:78::10/64", "2001:db8:78::20/64", "/128"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newIPRangeTest(t)
			netboxStart, netboxEnd := "2001:db8:78::10/128", "2001:db8:78::20/128"
			if tt.host == "/32" {
				for _, address := range []*string{&tt.start, &tt.end, &tt.outsideStart, &tt.outsideEnd} {
					*address = r.subnet + *address
				}
				netboxStart, netboxEnd = tt.start+tt.host, tt.end+tt.host
			}
			config, check := r.config(tt.start, tt.end, ""), r.has(tt.start, tt.end, netboxStart, netboxEnd)
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{
					{Config: config, Check: check},
					{Config: config, ConfigPlanChecks: expectAction(ipRangeAddress, plancheck.ResourceActionNoop)},
					{
						PreConfig:        patchAPI(t, &r.path, map[string]any{"start_address": tt.outsideStart, "end_address": tt.outsideEnd}),
						Config:           config,
						ConfigPlanChecks: expectAction(ipRangeAddress, plancheck.ResourceActionUpdate), Check: check,
					},
				},
			})
		})
	}
}

func TestAccIPRangeResource_prefixLengthIPv6(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()
	r := newIPRangeTest(t)
	// NetBox writes them shorter and in lower case.
	const start, end = "2001:0DB8:77::0010/64", "2001:0DB8:77::0020/64"
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: r.config(start, end, ""), Check: r.has(start, end, "2001:db8:77::10/64", "2001:db8:77::20/64")},
			{Config: r.config(start, end, "  description = \"changed\"\n"), Check: r.has(start, end, "2001:db8:77::10/64", "2001:db8:77::20/64")},
		},
	})
}

func TestAccIPRangeResource_prefixLengthInvalid(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()
	r := &ipRangeTest{name: "test"}
	for name, tt := range map[string]struct{ start, end, want string }{
		"different": {"10.0.0.1/24", "10.0.0.9/25", "Different prefix lengths"},
		"only one":  {"10.0.0.1/24", "10.0.0.9", "Different prefix lengths"},
		"too long":  {"10.0.0.1/33", "10.0.0.9/33", "prefix length out of range"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
				Steps:                    []resource.TestStep{{Config: r.config(tt.start, tt.end, ""), PlanOnly: true, ExpectError: regexp.MustCompile(tt.want)}},
			})
		})
	}
}

// Ranges that v0.2.0 manages have no prefix length in the state, and /32 in
// NetBox. It isn't parallel because it sets an environment variable.
func TestAccIPRangeResource_prefixLengthUpgrade(t *testing.T) {
	testutil.TestAccPreCheck(t)
	// The state has to belong to the same provider before and after the upgrade.
	t.Setenv("TF_ACC_PROVIDER_NAMESPACE", "bab3l")

	const provider = "terraform {\n  required_providers {\n    netbox = {\n      source = \"bab3l/netbox\"\n%s    }\n  }\n}\n"
	r := newIPRangeTest(t)
	start, end := r.subnet+".10", r.subnet+".20"
	step := func(config string, action plancheck.ResourceActionType, check resource.TestCheckFunc) resource.TestStep {
		return resource.TestStep{
			Config: fmt.Sprintf(provider, "") + config, ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
			ConfigPlanChecks: expectAction(ipRangeAddress, action), Check: check,
		}
	}
	bare := r.has(start, end, start+"/32", end+"/32")
	resource.Test(t, resource.TestCase{Steps: []resource.TestStep{
		{
			Config:            fmt.Sprintf(provider, "      version = \"0.2.0\"\n") + r.config(start, end, ""),
			ExternalProviders: map[string]resource.ExternalProvider{"netbox": {Source: "bab3l/netbox", VersionConstraint: "0.2.0"}},
			Check:             bare,
		},
		step(r.config(start, end, ""), plancheck.ResourceActionNoop, bare),
		step(r.config(start, end, "  description = \"changed\"\n"), plancheck.ResourceActionUpdate, bare),
		step(r.config(start+"/24", end+"/24", ""), plancheck.ResourceActionUpdate, r.has(start+"/24", end+"/24", start+"/24", end+"/24")),
	}})
}
