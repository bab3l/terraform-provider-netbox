package resources_acceptance_tests

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const vlanGroupAddress = "netbox_vlan_group.test"

func vlanGroupRangesConfig(name, attributes string) string {
	return fmt.Sprintf("resource \"netbox_vlan_group\" \"test\" {\n  name = %[1]q\n  slug = %[1]q\n%[2]s}\n", name, attributes)
}

func vlanGroupRangesCleanup(t *testing.T) string {
	name := testutil.RandomSlug("tf-test-vid-ranges")
	testutil.NewCleanupResource(t).RegisterObjectCleanup("ipam/vlan-groups/", "name", name)
	return name
}

// vlanGroupRangesInNetBox compares the ranges in NetBox, which may be sorted.
func vlanGroupRangesInNetBox(path *string, want ...string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		if err := saveAPIPath(vlanGroupAddress, "ipam/vlan-groups/", path)(s); err != nil {
			return err
		}
		_, group, err := netboxAPI("GET", *path, nil)
		if err != nil {
			return err
		}
		var got []string
		for _, pair := range group["vid_ranges"].([]any) {
			got = append(got, fmt.Sprintf("%v-%v", pair.([]any)[0], pair.([]any)[1]))
		}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			return fmt.Errorf("NetBox has the ranges %v, want %v", got, want)
		}
		return nil
	}
}

func vlanGroupRangesInState(want ...string) resource.TestCheckFunc {
	checks := []resource.TestCheckFunc{resource.TestCheckResourceAttr(vlanGroupAddress, "vid_ranges.#", fmt.Sprint(len(want)))}
	for _, value := range want {
		checks = append(checks, resource.TestCheckTypeSetElemAttr(vlanGroupAddress, "vid_ranges.*", value))
	}
	return resource.ComposeTestCheckFunc(checks...)
}

func TestAccVLANGroupResource_vidRanges(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()

	ranges := func(values ...string) string {
		return fmt.Sprintf("  vid_ranges = [\"%s\"]\n", strings.Join(values, `", "`))
	}
	const (
		create  = plancheck.ResourceActionCreate
		noop    = plancheck.ResourceActionNoop
		update  = plancheck.ResourceActionUpdate
		changed = "  description = \"changed\"\n"
	)
	for name, steps := range map[string]func(name string, path *string) []resource.TestStep{
		// The framework checks after each step that another plan is empty.
		"configured": func(name string, path *string) []resource.TestStep {
			step := func(attributes string, action plancheck.ResourceActionType, checks ...resource.TestCheckFunc) resource.TestStep {
				return resource.TestStep{Config: vlanGroupRangesConfig(name, attributes), ConfigPlanChecks: expectAction(vlanGroupAddress, action), Check: resource.ComposeTestCheckFunc(checks...)}
			}
			written := []string{"200-299", "100-199", "7"}
			outside := step(ranges("10-20"), update, vlanGroupRangesInState("10-20"), vlanGroupRangesInNetBox(path, "10-20"))
			outside.PreConfig = patchAPI(t, path, map[string]any{"vid_ranges": [][]int{{10, 21}}})
			split := step(ranges("10-20"), noop, vlanGroupRangesInState("10-20"), vlanGroupRangesInNetBox(path, "10-15", "16-20"))
			split.PreConfig = patchAPI(t, path, map[string]any{"vid_ranges": [][]int{{16, 20}, {10, 15}}})
			later := step(changed, noop, vlanGroupRangesInState("5-6"))
			later.PreConfig = patchAPI(t, path, map[string]any{"vid_ranges": [][]int{{5, 6}}})
			return []resource.TestStep{
				// Unordered and adjacent, with a single ID.
				step(ranges(written...), create, vlanGroupRangesInState(written...), vlanGroupRangesInNetBox(path, "200-299", "100-199", "7-7")),
				step(ranges(written...)+changed, update, vlanGroupRangesInState(written...), vlanGroupRangesInNetBox(path, "200-299", "100-199", "7-7")),
				step(ranges("7-7", "100-299")+changed, noop),
				step(ranges("10-20"), update, vlanGroupRangesInState("10-20"), vlanGroupRangesInNetBox(path, "10-20")),
				outside,
				split,
				step(changed, update, vlanGroupRangesInState("1-4094"), vlanGroupRangesInNetBox(path, "1-4094")),
				// What somebody sets after that isn't Terraform's.
				later,
			}
		},
		"never configured": func(name string, path *string) []resource.TestStep {
			return []resource.TestStep{
				{Config: vlanGroupRangesConfig(name, ""), Check: resource.ComposeTestCheckFunc(vlanGroupRangesInState("1-4094"), vlanGroupRangesInNetBox(path, "1-4094"))},
				{
					PreConfig:        patchAPI(t, path, map[string]any{"vid_ranges": [][]int{{30, 40}, {50, 50}}}),
					Config:           vlanGroupRangesConfig(name, ""),
					ConfigPlanChecks: expectAction(vlanGroupAddress, noop),
				},
				{Config: vlanGroupRangesConfig(name, changed), Check: resource.ComposeTestCheckFunc(vlanGroupRangesInState("30-40", "50"), vlanGroupRangesInNetBox(path, "30-40", "50-50"))},
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var path string
			resource.Test(t, resource.TestCase{ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories, Steps: steps(vlanGroupRangesCleanup(t), &path)})
		})
	}
}

// An imported group needs no change if it is only written another way, or not at
// all, and keeps its ranges.
func TestAccVLANGroupResource_vidRangesImport(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()

	for name, attributes := range map[string]string{"another way": "  vid_ranges = [\"10-20\"]\n", "not configured": ""} {
		for _, identity := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/identity %v", name, identity), func(t *testing.T) {
				t.Parallel()
				groupName := vlanGroupRangesCleanup(t)
				id := createInNetBox(t, "ipam/vlan-groups/", map[string]any{"name": groupName, "slug": groupName, "vid_ranges": [][]int{{10, 15}, {16, 20}}})
				config := vlanGroupRangesConfig(groupName, attributes)
				block := fmt.Sprintf("import {\n  to = %s\n  id = \"%d\"\n}\n", vlanGroupAddress, id)
				if identity {
					block = fmt.Sprintf("import {\n  to = %s\n  identity = {\n    id = \"%d\"\n  }\n}\n", vlanGroupAddress, id)
				}
				var path string
				keeps := vlanGroupRangesInNetBox(&path, "10-15", "16-20")
				resource.Test(t, resource.TestCase{
					ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
					Steps: []resource.TestStep{
						{Config: block + config, ConfigPlanChecks: expectAction(vlanGroupAddress, plancheck.ResourceActionNoop), Check: keeps},
						{Config: vlanGroupRangesConfig(groupName, "  description = \"changed\"\n"), Check: keeps},
					},
				})
			})
		}
	}
}

// State from v0.2.0 doesn't have the ranges. It isn't parallel because it sets an
// environment variable.
func TestAccVLANGroupResource_vidRangesUpgrade(t *testing.T) {
	testutil.TestAccPreCheck(t)
	// The state has to belong to the same provider before and after the upgrade.
	t.Setenv("TF_ACC_PROVIDER_NAMESPACE", "bab3l")

	const provider = "terraform {\n  required_providers {\n    netbox = {\n      source = \"bab3l/netbox\"\n%s    }\n  }\n}\n"
	name := vlanGroupRangesCleanup(t)
	var path string
	config := fmt.Sprintf(provider, "") + vlanGroupRangesConfig(name, "")
	resource.Test(t, resource.TestCase{Steps: []resource.TestStep{
		{
			Config:            fmt.Sprintf(provider, "      version = \"0.2.0\"\n") + vlanGroupRangesConfig(name, ""),
			ExternalProviders: map[string]resource.ExternalProvider{"netbox": {Source: "bab3l/netbox", VersionConstraint: "0.2.0"}},
			Check:             saveAPIPath(vlanGroupAddress, "ipam/vlan-groups/", &path),
		},
		{
			PreConfig: patchAPI(t, &path, map[string]any{"vid_ranges": [][]int{{30, 40}}}),
			Config:    config, ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
			ConfigPlanChecks: expectAction(vlanGroupAddress, plancheck.ResourceActionNoop),
		},
		{
			Config:                   fmt.Sprintf(provider, "") + vlanGroupRangesConfig(name, "  description = \"changed\"\n"),
			ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
			Check:                    vlanGroupRangesInNetBox(&path, "30-40"),
		},
	}})
}

func TestAccVLANGroupResource_vidRangesInvalid(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()
	for value, want := range map[string]string{
		`["100-199", "150-160"]`: "overlap", `["0-5"]`: "must be within", `["9-1"]`: "lowest VLAN ID", `["100, 200"]`: "must be a range", `[]`: "at least 1",
	} {
		t.Run(value, func(t *testing.T) {
			t.Parallel()
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{{
					Config: vlanGroupRangesConfig("test", "  vid_ranges = "+value+"\n"), PlanOnly: true, ExpectError: regexp.MustCompile(want),
				}},
			})
		})
	}
}

// The next free VLAN comes from the ranges, also after they change.
func TestAccVLANGroupResource_vidRangesAvailableVLAN(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()
	name := vlanGroupRangesCleanup(t)
	config := func(ranges string, count int) string {
		return vlanGroupRangesConfig(name, "  vid_ranges = "+ranges+"\n") + fmt.Sprintf(`
resource "netbox_available_vlan" "test" {
  count = %d
  group = netbox_vlan_group.test.id
  name  = "%s-${count.index}"
}

data "netbox_vlan_group" "test" {
  id         = netbox_vlan_group.test.id
  depends_on = [netbox_vlan_group.test]
}
`, count, name)
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config(`["300"]`, 1), Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("netbox_available_vlan.test.0", "vid", "300"),
				resource.TestCheckResourceAttr("data.netbox_vlan_group.test", "vid_ranges.#", "1"),
				resource.TestCheckResourceAttr("data.netbox_vlan_group.test", "vid_ranges.0", "300"),
			)},
			{Config: config(`["300", "400-409"]`, 2), Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("netbox_available_vlan.test.0", "vid", "300"),
				resource.TestCheckResourceAttr("netbox_available_vlan.test.1", "vid", "400"),
				resource.TestCheckResourceAttr("data.netbox_vlan_group.test", "vid_ranges.1", "400-409"),
			)},
		},
	})
}
