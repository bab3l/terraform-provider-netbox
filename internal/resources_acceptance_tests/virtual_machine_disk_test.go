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
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const vmDiskAddress = "netbox_virtual_machine.test"

func vmDiskConfig(name, vmAttrs string, disks ...int) string {
	config := fmt.Sprintf(`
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
  %[2]s
}
`, name, vmAttrs)
	for i, size := range disks {
		config += fmt.Sprintf(`
resource "netbox_virtual_disk" "disk%[1]d" {
  virtual_machine = netbox_virtual_machine.test.id
  name            = "disk%[1]d"
  size            = %[2]d
}
`, i, size)
	}
	return config
}

func diskString(disk *int32) string {
	if disk == nil {
		return "null"
	}
	return fmt.Sprint(*disk)
}

// checkVMDisk checks the disk NetBox holds; want is nil for none.
func checkVMDisk(want *int32) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		client, err := testutil.GetSharedClient()
		if err != nil {
			return err
		}
		id, err := stateID(s, vmDiskAddress)
		if err != nil {
			return err
		}
		vm, resp, err := client.VirtualizationAPI.VirtualizationVirtualMachinesRetrieve(context.Background(), id).Execute()
		defer utils.CloseResponseBody(resp)
		if err != nil {
			return err
		}
		if got := vm.Disk.Get(); (got == nil) != (want == nil) || got != nil && *got != *want {
			return fmt.Errorf("NetBox has disk %s, want %s", diskString(got), diskString(want))
		}
		return nil
	}
}

func runVMDisk(t *testing.T, steps ...resource.TestStep) {
	t.Helper()
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps:                    steps,
	})
}

// NetBox sets the disk of a virtual machine to the total of its virtual disks.
// Without disk in the configuration that is no change, and updates keep it.
func TestAccVirtualMachineDisk_notConfigured(t *testing.T) {
	t.Parallel()
	name := testutil.RandomSlug("tf-test-vmdisk")
	null := resource.TestCheckNoResourceAttr(vmDiskAddress, "disk")
	noop := planAction(vmDiskAddress, plancheck.ResourceActionNoop)
	runVMDisk(t,
		// Each step also checks that the next plan is empty.
		resource.TestStep{Config: vmDiskConfig(name, "", 100), Check: resource.ComposeTestCheckFunc(checkVMDisk(netbox.PtrInt32(100)), null)},
		resource.TestStep{Config: vmDiskConfig(name, "", 100, 50), ConfigPlanChecks: noop, Check: checkVMDisk(netbox.PtrInt32(150))},
		resource.TestStep{Config: vmDiskConfig(name, `comments = "x"`, 100, 50), Check: resource.ComposeTestCheckFunc(checkVMDisk(netbox.PtrInt32(150)), null)},
		resource.TestStep{ResourceName: vmDiskAddress, ImportState: true, ImportStateVerify: true},
		resource.TestStep{Config: vmDiskConfig(name, `comments = "x"`), ConfigPlanChecks: noop, Check: resource.ComposeTestCheckFunc(checkVMDisk(nil), null)},
	)
}

func TestAccVirtualMachineDisk_configured(t *testing.T) {
	t.Parallel()
	name := testutil.RandomSlug("tf-test-vmdisk")
	is := func(n string) resource.TestCheckFunc { return resource.TestCheckResourceAttr(vmDiskAddress, "disk", n) }
	null := resource.TestCheckNoResourceAttr(vmDiskAddress, "disk")
	update := planAction(vmDiskAddress, plancheck.ResourceActionUpdate)
	runVMDisk(t,
		resource.TestStep{Config: vmDiskConfig(name, "disk = 100"), Check: resource.ComposeTestCheckFunc(checkVMDisk(netbox.PtrInt32(100)), is("100"))},
		// Removing it clears it.
		resource.TestStep{Config: vmDiskConfig(name, ""), ConfigPlanChecks: update, Check: resource.ComposeTestCheckFunc(checkVMDisk(nil), null)},
		// It may be configured as long as it is the total.
		resource.TestStep{Config: vmDiskConfig(name, "disk = 100", 100), Check: resource.ComposeTestCheckFunc(checkVMDisk(netbox.PtrInt32(100)), is("100"))},
		// Otherwise the difference shows, and NetBox rejects it.
		resource.TestStep{Config: vmDiskConfig(name, "disk = 100", 100, 50), ExpectNonEmptyPlan: true, Check: checkVMDisk(netbox.PtrInt32(150))},
		resource.TestStep{Config: vmDiskConfig(name, "disk = 100", 100, 50), ExpectError: regexp.MustCompile(`must\s+match\s+the\s+aggregate\s+size`)},
		// Removing it now, which is also what the state of provider 0.2.0 looks
		// like, plans the change once and leaves NetBox's total alone.
		resource.TestStep{Config: vmDiskConfig(name, "", 100, 50), ConfigPlanChecks: update, Check: resource.ComposeTestCheckFunc(checkVMDisk(netbox.PtrInt32(150)), null)},
		// Removed in the same apply that adds the first virtual disk.
		resource.TestStep{Config: vmDiskConfig(name, "disk = 70")},
		resource.TestStep{Config: vmDiskConfig(name, "", 30), Check: resource.ComposeTestCheckFunc(checkVMDisk(netbox.PtrInt32(30)), null)},
	)
}

// Terraform changes several virtual disks at the same time, and NetBox's total
// must still be right.
func TestAccVirtualMachineDisk_parallelChanges(t *testing.T) {
	t.Parallel()
	name := testutil.RandomSlug("tf-test-vmdisk")
	runVMDisk(t,
		resource.TestStep{Config: vmDiskConfig(name, "", 1, 2, 4, 8, 16, 32), Check: checkVMDisk(netbox.PtrInt32(63))},
		resource.TestStep{Config: vmDiskConfig(name, "", 10, 20, 40, 80, 160, 320), Check: checkVMDisk(netbox.PtrInt32(630))},
		resource.TestStep{Config: vmDiskConfig(name, ""), Check: checkVMDisk(nil)},
	)
}
