package resources_acceptance_tests

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

// contactGroupsFixture is two contact groups, netbox_contact_group.a and .b,
// and a contact.
func contactGroupsFixture(t *testing.T) (name string, config func(groups string) string) {
	t.Helper()
	name = testutil.RandomSlug("tf-contact-groups")
	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterContactGroupCleanup(name + "-a")
	cleanup.RegisterContactGroupCleanup(name + "-b")
	cleanup.RegisterContactCleanup(name + "@example.com")
	return name, func(groups string) string {
		return fmt.Sprintf(`
resource "netbox_contact_group" "a" {
  name = "%[1]s-a"
  slug = "%[1]s-a"
}

resource "netbox_contact_group" "b" {
  name = "%[1]s-b"
  slug = "%[1]s-b"
}

resource "netbox_contact" "test" {
  name  = %[1]q
  email = "%[1]s@example.com"
%[2]s
}
`, name, groups)
	}
}

var expectContactUpdate = resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
	plancheck.ExpectResourceAction("netbox_contact.test", plancheck.ResourceActionUpdate),
}}

func TestAccContactResource_groups(t *testing.T) {
	t.Parallel()
	_, config := contactGroupsFixture(t)

	noGroup := resource.ComposeTestCheckFunc(
		resource.TestCheckNoResourceAttr("netbox_contact.test", "group"),
		resource.TestCheckNoResourceAttr("netbox_contact.test", "groups.0"),
	)
	steps := []resource.TestStep{
		{
			Config: config("  groups = [netbox_contact_group.a.id]"),
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("netbox_contact.test", "groups.#", "1"),
				resource.TestCheckTypeSetElemAttrPair("netbox_contact.test", "groups.*", "netbox_contact_group.a", "id"),
				resource.TestCheckResourceAttrPair("netbox_contact.test", "group", "netbox_contact_group.a", "id"),
			),
		},
		{ResourceName: "netbox_contact.test", ImportState: true, ImportStateVerify: true},
		{Config: config("  groups = [netbox_contact_group.b.slug]"), ConfigPlanChecks: expectContactUpdate},
		{Config: config("  groups = []"), ConfigPlanChecks: expectContactUpdate, Check: noGroup},
	}
	// NetBox 4.3 allowed a contact in more than one group.
	two := config("  groups = [netbox_contact_group.a.id, netbox_contact_group.b.id]")
	if testutil.NetBoxAtLeast(t, 4, 3) {
		steps = append(steps,
			resource.TestStep{
				Config:           two,
				ConfigPlanChecks: expectContactUpdate,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("netbox_contact.test", "groups.#", "2"),
					resource.TestCheckNoResourceAttr("netbox_contact.test", "group"),
				),
			},
			resource.TestStep{ResourceName: "netbox_contact.test", ImportState: true, ImportStateVerify: true},
		)
	} else {
		steps = append(steps,
			resource.TestStep{Config: two, ExpectError: errRequiresNetBox43},
			resource.TestStep{Config: config("  groups = [netbox_contact_group.a.slug]")},
		)
	}
	steps = append(steps, resource.TestStep{Config: config(""), ConfigPlanChecks: expectContactUpdate, Check: noGroup})

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		CheckDestroy:             testutil.CheckContactDestroy,
		Steps:                    steps,
	})
}

func TestAccContactResource_groupAliasSwitch(t *testing.T) {
	t.Parallel()
	for _, reference := range []string{"id", "slug"} {
		t.Run(reference, func(t *testing.T) {
			t.Parallel()
			_, config := contactGroupsFixture(t)
			value := "netbox_contact_group.a." + reference
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { testutil.TestAccPreCheck(t) },
				ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
				CheckDestroy:             testutil.CheckContactDestroy,
				Steps: []resource.TestStep{
					{
						Config: config("  group = " + value),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttrPair("netbox_contact.test", "group", "netbox_contact_group.a", reference),
							resource.TestCheckResourceAttr("netbox_contact.test", "groups.#", "1"),
						),
					},
					{Config: config("  groups = [" + value + "]"), ConfigPlanChecks: expectNoChange},
					{Config: config("  group = netbox_contact_group.b." + reference), ConfigPlanChecks: expectContactUpdate},
					{
						Config:           config(""),
						ConfigPlanChecks: expectContactUpdate,
						Check:            resource.TestCheckNoResourceAttr("netbox_contact.test", "group"),
					},
				},
			})
		})
	}
}

// Groups changed outside Terraform must show up in the plan, also when the
// contact then has more groups than the alias can hold.
func TestAccContactResource_groupDrift(t *testing.T) {
	t.Parallel()
	name, config := contactGroupsFixture(t)

	changeGroups := func() {
		client, err := testutil.GetSharedClient()
		if err != nil {
			t.Fatal(err)
		}
		ctx := context.Background()
		groups, resp, err := client.TenancyAPI.TenancyContactGroupsList(ctx).Slug([]string{name + "-a", name + "-b"}).Ordering("name").Execute()
		utils.CloseResponseBody(resp)
		if err != nil || len(groups.Results) != 2 {
			t.Fatalf("finding the groups: %v", err)
		}
		contacts, resp, err := client.TenancyAPI.TenancyContactsList(ctx).Name([]string{name}).Execute()
		utils.CloseResponseBody(resp)
		if err != nil || len(contacts.Results) != 1 {
			t.Fatalf("finding the contact: %v", err)
		}
		patch := netbox.NewPatchedContactRequest()
		if testutil.NetBoxAtLeast(t, 4, 3) {
			patch.SetGroups([]int64{groups.Results[0].GetId(), groups.Results[1].GetId()})
		} else {
			utils.SetLegacyField(&patch.AdditionalProperties, "group", groups.Results[1].GetId())
		}
		_, resp, err = client.TenancyAPI.TenancyContactsPartialUpdate(ctx, contacts.Results[0].GetId()).PatchedContactRequest(*patch).Execute()
		utils.CloseResponseBody(resp)
		if err != nil {
			t.Fatalf("changing the groups: %v", err)
		}
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		CheckDestroy:             testutil.CheckContactDestroy,
		Steps: []resource.TestStep{
			{Config: config("  group = netbox_contact_group.a.slug")},
			{
				PreConfig:        changeGroups,
				Config:           config("  group = netbox_contact_group.a.slug"),
				ConfigPlanChecks: expectContactUpdate,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("netbox_contact.test", "groups.#", "1"),
					resource.TestCheckResourceAttrPair("netbox_contact.test", "group", "netbox_contact_group.a", "slug"),
				),
			},
		},
	})
}

func TestAccContactResource_groupValidation(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config:      "resource \"netbox_contact\" \"test\" {\n  name = \"x\"\n  group = \"a\"\n  groups = [\"a\"]\n}\n",
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`Invalid Attribute Combination`),
		}},
	})
}
