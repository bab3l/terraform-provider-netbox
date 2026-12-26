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

var errRequiresNetBox43 = regexp.MustCompile(`Requires NetBox 4\.3 or later`)

// serviceParentFixture is a device, a VM and an FHRP group for services to
// belong to: netbox_device.tt_target, netbox_virtual_machine.test and
// netbox_fhrp_group.test.
type serviceParentFixture struct {
	prefix  string
	groupID int32
}

func newServiceParentFixture(t *testing.T) serviceParentFixture {
	t.Helper()
	f := serviceParentFixture{prefix: testutil.RandomSlug("tf-svc-parent"), groupID: testutil.RandomFHRPGroupID()}
	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterTunnelTerminationTargetCleanup(f.prefix)
	cleanup.RegisterFHRPGroupCleanup("vrrp2", f.groupID)
	cleanup.RegisterClusterTypeCleanup(f.prefix)
	cleanup.RegisterClusterCleanup(f.prefix)
	cleanup.RegisterVirtualMachineCleanup(f.prefix)
	cleanup.RegisterServiceCleanup(f.prefix)
	return f
}

func (f serviceParentFixture) config(parent string) string {
	return testutil.TunnelTerminationTargetConfig(f.prefix) + fmt.Sprintf(`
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

resource "netbox_service" "test" {
  name     = %[1]q
  protocol = "tcp"
  ports    = [443]
%[3]s
}
`, f.prefix, f.groupID, parent)
}

const (
	serviceParentDevice = `
  parent_object_type = "dcim.device"
  parent_object_id   = netbox_device.tt_target.id
`
	serviceParentVM = `
  parent_object_type = "virtualization.virtualmachine"
  parent_object_id   = netbox_virtual_machine.test.id
`
	serviceParentFHRP = `
  parent_object_type = "ipam.fhrpgroup"
  parent_object_id   = netbox_fhrp_group.test.id
`
)

var expectNoChange = resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}

var expectServiceUpdate = resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
	plancheck.ExpectResourceAction("netbox_service.test", plancheck.ResourceActionUpdate),
}}

func TestAccServiceResource_parentObject(t *testing.T) {
	t.Parallel()
	f := newServiceParentFixture(t)

	steps := []resource.TestStep{
		{
			Config: f.config(serviceParentDevice),
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("netbox_service.test", "parent_object_type", "dcim.device"),
				resource.TestCheckResourceAttrPair("netbox_service.test", "parent_object_id", "netbox_device.tt_target", "id"),
				resource.TestCheckResourceAttrPair("netbox_service.test", "device", "netbox_device.tt_target", "id"),
				resource.TestCheckNoResourceAttr("netbox_service.test", "virtual_machine"),
			),
		},
		{ResourceName: "netbox_service.test", ImportState: true, ImportStateVerify: true},
		{
			Config:           f.config(serviceParentVM),
			ConfigPlanChecks: expectServiceUpdate,
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("netbox_service.test", "parent_object_type", "virtualization.virtualmachine"),
				resource.TestCheckResourceAttrPair("netbox_service.test", "parent_object_id", "netbox_virtual_machine.test", "id"),
				resource.TestCheckResourceAttrPair("netbox_service.test", "virtual_machine", "netbox_virtual_machine.test", "id"),
				resource.TestCheckNoResourceAttr("netbox_service.test", "device"),
			),
		},
		{ResourceName: "netbox_service.test", ImportState: true, ImportStateVerify: true},
	}
	// NetBox 4.3 made a service's parent generic, which added FHRP groups.
	if testutil.NetBoxAtLeast(t, 4, 3) {
		steps = append(steps,
			resource.TestStep{
				Config:           f.config(serviceParentFHRP),
				ConfigPlanChecks: expectServiceUpdate,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("netbox_service.test", "parent_object_type", "ipam.fhrpgroup"),
					resource.TestCheckResourceAttrPair("netbox_service.test", "parent_object_id", "netbox_fhrp_group.test", "id"),
					resource.TestCheckNoResourceAttr("netbox_service.test", "device"),
					resource.TestCheckNoResourceAttr("netbox_service.test", "virtual_machine"),
				),
			},
			resource.TestStep{ResourceName: "netbox_service.test", ImportState: true, ImportStateVerify: true},
			resource.TestStep{Config: f.config("  device = netbox_device.tt_target.id"), ConfigPlanChecks: expectServiceUpdate},
		)
	} else {
		steps = append(steps, resource.TestStep{Config: f.config(serviceParentFHRP), ExpectError: errRequiresNetBox43})
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		CheckDestroy:             testutil.CheckServiceDestroy,
		Steps:                    steps,
	})
}

func TestAccServiceResource_parentAliasSwitch(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct{ alias, attribute, target, newForm string }{
		"device": {"  device = netbox_device.tt_target.name", "device", "netbox_device.tt_target", serviceParentDevice},
		"vm":     {"  virtual_machine = netbox_virtual_machine.test.name", "virtual_machine", "netbox_virtual_machine.test", serviceParentVM},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newServiceParentFixture(t)
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { testutil.TestAccPreCheck(t) },
				ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
				CheckDestroy:             testutil.CheckServiceDestroy,
				Steps: []resource.TestStep{
					{
						Config: f.config(tc.alias),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttrPair("netbox_service.test", tc.attribute, tc.target, "name"),
							resource.TestCheckResourceAttrPair("netbox_service.test", "parent_object_id", tc.target, "id"),
						),
					},
					{Config: f.config(tc.newForm), ConfigPlanChecks: expectNoChange},
					{Config: f.config(tc.newForm + "  description = \"changed\""), ConfigPlanChecks: expectServiceUpdate},
				},
			})
		})
	}
}

// A service moved outside Terraform must show up in the plan and move back.
func TestAccServiceResource_parentDrift(t *testing.T) {
	t.Parallel()
	f := newServiceParentFixture(t)

	moveToVM := func() {
		client, err := testutil.GetSharedClient()
		if err != nil {
			t.Fatal(err)
		}
		ctx := context.Background()
		vms, resp, err := client.VirtualizationAPI.VirtualizationVirtualMachinesList(ctx).Name([]string{f.prefix}).Execute()
		utils.CloseResponseBody(resp)
		if err != nil || len(vms.Results) != 1 {
			t.Fatalf("finding the VM: %v", err)
		}
		services, resp, err := client.IpamAPI.IpamServicesList(ctx).Name([]string{f.prefix}).Execute()
		utils.CloseResponseBody(resp)
		if err != nil || len(services.Results) != 1 {
			t.Fatalf("finding the service: %v", err)
		}
		patch := netbox.NewPatchedWritableServiceRequest()
		if testutil.NetBoxAtLeast(t, 4, 3) {
			patch.SetParentObjectType("virtualization.virtualmachine")
			patch.SetParentObjectId(vms.Results[0].GetId())
		} else {
			utils.SetLegacyField(&patch.AdditionalProperties, "device", nil)
			utils.SetLegacyField(&patch.AdditionalProperties, "virtual_machine", vms.Results[0].GetId())
		}
		_, resp, err = client.IpamAPI.IpamServicesPartialUpdate(ctx, services.Results[0].GetId()).PatchedWritableServiceRequest(*patch).Execute()
		utils.CloseResponseBody(resp)
		if err != nil {
			t.Fatalf("moving the service: %v", err)
		}
	}

	config := f.config("  device = netbox_device.tt_target.id")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		CheckDestroy:             testutil.CheckServiceDestroy,
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig:        moveToVM,
				Config:           config,
				ConfigPlanChecks: expectServiceUpdate,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair("netbox_service.test", "parent_object_id", "netbox_device.tt_target", "id"),
					resource.TestCheckNoResourceAttr("netbox_service.test", "virtual_machine"),
				),
			},
		},
	})
}

func TestAccServiceResource_parentValidation(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ parent, want string }{
		"no parent":  {"", `Missing Attribute Configuration`},
		"both forms": {"  device = \"1\"\n  parent_object_type = \"dcim.device\"\n  parent_object_id = 1", `Invalid Attribute Combination`},
		"no ID":      {"  parent_object_type = \"dcim.device\"", `Invalid Attribute Combination`},
		"wrong type": {"  parent_object_type = \"dcim.site\"\n  parent_object_id = 1", `Invalid Attribute Value Match`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { testutil.TestAccPreCheck(t) },
				ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{{
					Config:      fmt.Sprintf("resource \"netbox_service\" \"test\" {\n  name = \"x\"\n  protocol = \"tcp\"\n  ports = [1]\n%s\n}\n", tc.parent),
					PlanOnly:    true,
					ExpectError: regexp.MustCompile(tc.want),
				}},
			})
		})
	}
}
