package resources_acceptance_tests

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const (
	ownersPath      = "users/owners/"
	ownerGroupsPath = "users/owner-groups/"
)

func ownerCleanup(t *testing.T, name string) {
	cleanup := testutil.NewCleanupResource(t)
	for _, suffix := range []string{"", "-2"} {
		cleanup.RegisterObjectCleanup(ownerGroupsPath, "name", name+suffix)
	}
	for _, suffix := range []string{"", "-2"} {
		cleanup.RegisterObjectCleanup(ownersPath, "name", name+suffix)
	}
}

func ownerGroupConfig(name, attributes string) string {
	return fmt.Sprintf("resource \"netbox_owner_group\" \"test\" {\n  name = %q\n%s}\n", name, attributes)
}

func ownerConfig(name, attributes string) string {
	return fmt.Sprintf("resource \"netbox_owner\" \"test\" {\n  name = %q\n%s}\n", name, attributes)
}

// apiMembers compares fields of an object in NetBox. For a list it compares the
// number of elements.
func apiMembers(path *string, want map[string]any) resource.TestCheckFunc {
	return func(*terraform.State) error {
		_, object, err := netboxAPI(http.MethodGet, *path, nil)
		if err != nil {
			return err
		}
		for field, value := range want {
			got := object[field]
			if list, ok := got.([]any); ok {
				got = len(list)
			}
			if got != value {
				return fmt.Errorf("NetBox has %s = %v, want %v", field, got, value)
			}
		}
		return nil
	}
}

func TestAccOwnerGroupResource_full(t *testing.T) {
	testutil.SkipWithout(t, netboxversion.Owners)
	t.Parallel()
	const address = "netbox_owner_group.test"
	name := testutil.RandomName("tf-test-owner-group")
	ownerCleanup(t, name)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		CheckDestroy:             testutil.CheckObjectsDestroyed("netbox_owner_group", ownerGroupsPath),
		Steps: []resource.TestStep{
			{
				Config: ownerGroupConfig(name, ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(address, "id"),
					resource.TestCheckResourceAttr(address, "name", name),
					resource.TestCheckNoResourceAttr(address, "description"),
				),
			},
			{
				Config:           ownerGroupConfig(name+"-2", "  description = \"Network teams\"\n"),
				ConfigPlanChecks: expectAction(address, plancheck.ResourceActionUpdate),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(address, "name", name+"-2"),
					resource.TestCheckResourceAttr(address, "description", "Network teams"),
				),
			},
			{ResourceName: address, ImportState: true, ImportStateVerify: true},
			{
				Config: ownerGroupConfig(name+"-2", ""),
				Check:  resource.TestCheckNoResourceAttr(address, "description"),
			},
		},
	})
}

func TestAccOwnerResource_full(t *testing.T) {
	testutil.SkipWithout(t, netboxversion.Owners)
	t.Parallel()
	const address = "netbox_owner.test"
	name := testutil.RandomName("tf-test-owner")
	user := createInNetBox(t, "users/users/", map[string]any{"username": name, "password": "Unused-" + name + "-1A"})
	user2 := createInNetBox(t, "users/users/", map[string]any{"username": name + "-2", "password": "Unused-" + name + "-1A"})
	userGroup := createInNetBox(t, "users/groups/", map[string]any{"name": name})
	ownerCleanup(t, name)

	groups := ownerGroupConfig(name, "") + fmt.Sprintf("resource \"netbox_owner_group\" \"other\" {\n  name = %q\n}\n", name+"-2")
	inNetBox := func(want map[string]any) resource.TestCheckFunc {
		var path string
		return resource.ComposeTestCheckFunc(saveAPIPath(address, ownersPath, &path), apiMembers(&path, want))
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		CheckDestroy:             testutil.CheckObjectsDestroyed("netbox_owner", ownersPath),
		Steps: []resource.TestStep{
			{
				Config: groups + ownerConfig(name, ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(address, "id"),
					resource.TestCheckResourceAttr(address, "name", name),
					resource.TestCheckNoResourceAttr(address, "group"),
					resource.TestCheckNoResourceAttr(address, "description"),
					resource.TestCheckNoResourceAttr(address, "user_ids"),
					resource.TestCheckNoResourceAttr(address, "user_group_ids"),
				),
			},
			{
				Config: groups + ownerConfig(name+"-2", fmt.Sprintf(`  group          = netbox_owner_group.test.id
  description    = "Runs the core network"
  user_ids       = [%d, %d]
  user_group_ids = [%d]
`, user, user2, userGroup)),
				ConfigPlanChecks: expectAction(address, plancheck.ResourceActionUpdate),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(address, "name", name+"-2"),
					resource.TestCheckResourceAttrPair(address, "group", "netbox_owner_group.test", "id"),
					resource.TestCheckResourceAttr(address, "description", "Runs the core network"),
					resource.TestCheckResourceAttr(address, "user_ids.#", "2"),
					resource.TestCheckTypeSetElemAttr(address, "user_ids.*", fmt.Sprint(user)),
					resource.TestCheckTypeSetElemAttr(address, "user_ids.*", fmt.Sprint(user2)),
					resource.TestCheckResourceAttr(address, "user_group_ids.#", "1"),
					resource.TestCheckTypeSetElemAttr(address, "user_group_ids.*", fmt.Sprint(userGroup)),
					inNetBox(map[string]any{"users": 2, "user_groups": 1}),
				),
			},
			{ResourceName: address, ImportState: true, ImportStateVerify: true},
			{
				// A group by name, fewer users, and an empty set.
				Config: groups + ownerConfig(name, fmt.Sprintf("  group = netbox_owner_group.other.name\n  user_ids = [%d]\n  user_group_ids = []\n", user2)),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(address, "group", name+"-2"),
					resource.TestCheckResourceAttr(address, "user_ids.#", "1"),
					resource.TestCheckTypeSetElemAttr(address, "user_ids.*", fmt.Sprint(user2)),
					resource.TestCheckResourceAttr(address, "user_group_ids.#", "0"),
					inNetBox(map[string]any{"users": 1, "user_groups": 0}),
				),
			},
			{
				Config: groups + ownerConfig(name, ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr(address, "group"),
					resource.TestCheckNoResourceAttr(address, "description"),
					resource.TestCheckNoResourceAttr(address, "user_ids"),
					resource.TestCheckNoResourceAttr(address, "user_group_ids"),
					inNetBox(map[string]any{"users": 0, "user_groups": 0, "group": nil}),
				),
			},
		},
	})
}

func TestAccOwnerGroupResource_externalDeletion(t *testing.T) {
	testutil.SkipWithout(t, netboxversion.Owners)
	t.Parallel()
	name := testutil.RandomName("tf-test-owner-group-del")
	ownerCleanup(t, name)
	testutil.RunExternalDeletionTest(t, testutil.ExternalDeletionTestConfig{
		ResourceName: "netbox_owner_group",
		Config:       func() string { return ownerGroupConfig(name, "") },
		DeleteFunc:   func(_ context.Context, id string) error { return testutil.DeleteObject(ownerGroupsPath, id) },
		CheckDestroy: testutil.CheckObjectsDestroyed("netbox_owner_group", ownerGroupsPath),
	})
}

func TestAccOwnerResource_externalDeletion(t *testing.T) {
	testutil.SkipWithout(t, netboxversion.Owners)
	t.Parallel()
	name := testutil.RandomName("tf-test-owner-del")
	ownerCleanup(t, name)
	testutil.RunExternalDeletionTest(t, testutil.ExternalDeletionTestConfig{
		ResourceName: "netbox_owner",
		Config:       func() string { return ownerConfig(name, "") },
		DeleteFunc:   func(_ context.Context, id string) error { return testutil.DeleteObject(ownersPath, id) },
		CheckDestroy: testutil.CheckObjectsDestroyed("netbox_owner", ownersPath),
	})
}

func TestAccOwnerResource_unsupportedRelease(t *testing.T) {
	testutil.TestUnsupportedRelease(t, netboxversion.Owners, map[string]string{
		"owner":       ownerConfig("tf-test-unsupported", ""),
		"owner group": ownerGroupConfig("tf-test-unsupported", ""),
	})
}
