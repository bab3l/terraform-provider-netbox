package datasources_acceptance_tests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccOwnerDataSource(t *testing.T) {
	testutil.SkipWithout(t, netboxversion.Owners)
	t.Parallel()
	name := testutil.RandomName("tf-test-owner-ds")
	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterObjectCleanup("users/owner-groups/", "name", name)
	cleanup.RegisterObjectCleanup("users/owners/", "name", name)

	config := fmt.Sprintf(`
data "netbox_user" "admin" {
  username = "admin"
}

resource "netbox_owner_group" "test" {
  name        = %[1]q
  description = "Teams"
}

resource "netbox_owner" "test" {
  name        = %[1]q
  group       = netbox_owner_group.test.id
  description = "Team"
  user_ids    = [data.netbox_user.admin.id]
}

data "netbox_owner_group" "by_id" {
  id = netbox_owner_group.test.id
}

data "netbox_owner_group" "by_name" {
  name = netbox_owner_group.test.name
}

data "netbox_owner" "by_id" {
  id = netbox_owner.test.id
}

data "netbox_owner" "by_name" {
  name = netbox_owner.test.name
}
`, name)
	var checks []resource.TestCheckFunc
	for _, by := range []string{"by_id", "by_name"} {
		group, owner := "data.netbox_owner_group."+by, "data.netbox_owner."+by
		checks = append(checks,
			resource.TestCheckResourceAttrPair(group, "id", "netbox_owner_group.test", "id"),
			resource.TestCheckResourceAttr(group, "name", name),
			resource.TestCheckResourceAttr(group, "display_name", name),
			resource.TestCheckResourceAttr(group, "description", "Teams"),
			resource.TestCheckResourceAttrPair(owner, "id", "netbox_owner.test", "id"),
			resource.TestCheckResourceAttr(owner, "name", name),
			resource.TestCheckResourceAttr(owner, "display_name", name),
			resource.TestCheckResourceAttr(owner, "description", "Team"),
			resource.TestCheckResourceAttr(owner, "group", name),
			resource.TestCheckResourceAttrPair(owner, "group_id", "netbox_owner_group.test", "id"),
			resource.TestCheckResourceAttr(owner, "user_ids.#", "1"),
			resource.TestCheckTypeSetElemAttrPair(owner, "user_ids.*", "data.netbox_user.admin", "id"),
			resource.TestCheckResourceAttr(owner, "user_group_ids.#", "0"),
		)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config, Check: resource.ComposeTestCheckFunc(checks...)},
			{
				Config:      config + "data \"netbox_owner\" \"missing\" {\n  name = \"" + name + "-missing\"\n}\n",
				ExpectError: regexp.MustCompile("Owner not found"),
			},
			{
				Config:      config + "data \"netbox_owner_group\" \"missing\" {\n  name = \"" + name + "-missing\"\n}\n",
				ExpectError: regexp.MustCompile("Owner group not found"),
			},
		},
	})
}

func TestAccOwnerDataSource_unsupportedRelease(t *testing.T) {
	testutil.TestUnsupportedRelease(t, netboxversion.Owners, map[string]string{
		"owner":       "data \"netbox_owner\" \"test\" {\n  name = \"x\"\n}\n",
		"owner group": "data \"netbox_owner_group\" \"test\" {\n  id = \"1\"\n}\n",
	})
}
