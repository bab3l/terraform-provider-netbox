package datasources_acceptance_tests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccServiceDataSource_byNameAndParent(t *testing.T) {
	t.Parallel()

	prefix := testutil.RandomSlug("tf-ds-svc-parent")
	groupID := testutil.RandomFHRPGroupID()
	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterTunnelTerminationTargetCleanup(prefix)
	cleanup.RegisterFHRPGroupCleanup("vrrp2", groupID)
	cleanup.RegisterClusterTypeCleanup(prefix)
	cleanup.RegisterClusterCleanup(prefix)
	cleanup.RegisterVirtualMachineCleanup(prefix)

	// Services of the same name on every kind of parent.
	parents := map[string]struct{ objectType, id, alias string }{
		"device": {"dcim.device", "netbox_device.tt_target", "device"},
		"vm":     {"virtualization.virtualmachine", "netbox_virtual_machine.test", "virtual_machine"},
	}
	const fhrpType = "ipam.fhrpgroup"
	since43 := testutil.NetBoxAtLeast(t, 4, 3) // FHRP groups as service parents
	if since43 {
		parents["fhrp"] = struct{ objectType, id, alias string }{fhrpType, "netbox_fhrp_group.test", ""}
	}
	config := testutil.TunnelTerminationTargetConfig(prefix) + fmt.Sprintf(`
resource "netbox_cluster_type" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_cluster" "test" {
  name = %[1]q
  type = netbox_cluster_type.test.id
}

resource "netbox_virtual_machine" "test" {
  name    = %[1]q
  cluster = netbox_cluster.test.id
}

resource "netbox_fhrp_group" "test" {
  protocol = "vrrp2"
  group_id = %[2]d
}
`, prefix, groupID)
	var checks []resource.TestCheckFunc
	for name, parent := range parents {
		config += fmt.Sprintf(`
resource "netbox_service" %[1]q {
  name               = %[2]q
  protocol           = "tcp"
  ports              = [443]
  parent_object_type = %[3]q
  parent_object_id   = %[4]s.id
}

data "netbox_service" %[1]q {
  name               = netbox_service.%[1]s.name
  parent_object_type = netbox_service.%[1]s.parent_object_type
  parent_object_id   = netbox_service.%[1]s.parent_object_id
}
`, name, prefix, parent.objectType, parent.id)
		data := "data.netbox_service." + name
		checks = append(checks,
			resource.TestCheckResourceAttrPair(data, "id", "netbox_service."+name, "id"),
			resource.TestCheckResourceAttr(data, "parent_object_type", parent.objectType),
			resource.TestCheckResourceAttrPair(data, "parent_object_id", parent.id, "id"),
		)
		for _, alias := range []string{"device", "virtual_machine"} {
			if alias == parent.alias {
				checks = append(checks, resource.TestCheckResourceAttrPair(data, alias, parent.id, "id"))
			} else {
				checks = append(checks, resource.TestCheckNoResourceAttr(data, alias))
			}
		}
	}
	steps := []resource.TestStep{{Config: config, Check: resource.ComposeAggregateTestCheckFunc(checks...)}}
	if !since43 {
		steps = append(steps, resource.TestStep{
			Config:      config + fmt.Sprintf("\ndata \"netbox_service\" \"fhrp\" {\n  name = \"x\"\n  parent_object_type = %q\n  parent_object_id = 1\n}\n", fhrpType),
			ExpectError: regexp.MustCompile(`Requires NetBox 4\.3 or later`),
		})
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		CheckDestroy:             testutil.CheckServiceDestroy,
		Steps:                    steps,
	})
}

func TestAccContactDataSource_groups(t *testing.T) {
	t.Parallel()

	name := testutil.RandomSlug("tf-ds-contact-groups")
	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterContactGroupCleanup(name + "-a")
	cleanup.RegisterContactGroupCleanup(name + "-b")
	cleanup.RegisterContactCleanup(name + "@example.com")
	config := func(groups string) string {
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
  name   = %[1]q
  email  = "%[1]s@example.com"
  title  = "Engineer"
  groups = [%[2]s]
}

data "netbox_contact" "test" {
  id = netbox_contact.test.id
}
`, name, groups)
	}

	const data = "data.netbox_contact.test"
	steps := []resource.TestStep{{
		Config: config("netbox_contact_group.a.id"),
		Check: resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttr(data, "groups.#", "1"),
			resource.TestCheckTypeSetElemAttrPair(data, "groups.*", "netbox_contact_group.a", "id"),
			resource.TestCheckResourceAttrPair(data, "group", "netbox_contact_group.a", "name"),
			resource.TestCheckResourceAttr(data, "title", "Engineer"),
		),
	}}
	// NetBox 4.3 allowed a contact in more than one group.
	if testutil.NetBoxAtLeast(t, 4, 3) {
		steps = append(steps, resource.TestStep{
			Config: config("netbox_contact_group.a.id, netbox_contact_group.b.id"),
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr(data, "groups.#", "2"),
				resource.TestCheckTypeSetElemAttrPair(data, "groups.*", "netbox_contact_group.b", "id"),
				resource.TestCheckNoResourceAttr(data, "group"),
			),
		})
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		CheckDestroy:             testutil.CheckContactDestroy,
		Steps:                    steps,
	})
}
