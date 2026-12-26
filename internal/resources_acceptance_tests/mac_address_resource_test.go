package resources_acceptance_tests

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"testing"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// macInterfaceKind describes one of the two kinds of interface a MAC address
// can be assigned to. The tests that involve an interface run for both.
type macInterfaceKind struct {
	resourceType string
	objectType   string
	// config returns a configuration with the interfaces "a" and "b". The body
	// is added to interface "a".
	config func(name, slug, bodyA string) string
	// setPrimary sets or clears the primary MAC address outside of Terraform.
	setPrimary func(ctx context.Context, client *netbox.APIClient, interfaceID int64, macID *int64) error
}

func (k macInterfaceKind) primaryResource() string { return k.resourceType + "_primary_mac_address" }

var macInterfaceKinds = map[string]macInterfaceKind{
	"interface": {
		resourceType: "netbox_interface",
		objectType:   "dcim.interface",
		config: func(name, slug, bodyA string) string {
			return fmt.Sprintf(`
resource "netbox_site" "test" {
  name = %[1]q
  slug = %[2]q
}

resource "netbox_manufacturer" "test" {
  name = %[1]q
  slug = %[2]q
}

resource "netbox_device_type" "test" {
  model        = %[1]q
  slug         = %[2]q
  manufacturer = netbox_manufacturer.test.id
}

resource "netbox_device_role" "test" {
  name  = %[1]q
  slug  = %[2]q
  color = "ff0000"
}

resource "netbox_device" "test" {
  name        = %[1]q
  device_type = netbox_device_type.test.id
  role        = netbox_device_role.test.id
  site        = netbox_site.test.id
}

resource "netbox_interface" "a" {
  device = netbox_device.test.id
  name   = "eth0"
  type   = "1000base-t"
  %[3]s
}

resource "netbox_interface" "b" {
  device = netbox_device.test.id
  name   = "eth1"
  type   = "1000base-t"
}
`, name, slug, bodyA)
		},
		setPrimary: func(ctx context.Context, client *netbox.APIClient, interfaceID int64, macID *int64) error {
			patch := netbox.PatchedWritableInterfaceRequest{PrimaryMacAddress: *netbox.NewNullableInt64(macID)}
			_, _, err := client.DcimAPI.DcimInterfacesPartialUpdate(ctx, interfaceID).PatchedWritableInterfaceRequest(patch).Execute()
			return err
		},
	},
	"vm_interface": {
		resourceType: "netbox_vm_interface",
		objectType:   "virtualization.vminterface",
		config: func(name, slug, bodyA string) string {
			return fmt.Sprintf(`
resource "netbox_cluster_type" "test" {
  name = %[1]q
  slug = %[2]q
}

resource "netbox_cluster" "test" {
  name = %[1]q
  type = netbox_cluster_type.test.id
}

resource "netbox_virtual_machine" "test" {
  name    = %[1]q
  cluster = netbox_cluster.test.id
}

resource "netbox_vm_interface" "a" {
  virtual_machine = netbox_virtual_machine.test.id
  name            = "eth0"
  %[3]s
}

resource "netbox_vm_interface" "b" {
  virtual_machine = netbox_virtual_machine.test.id
  name            = "eth1"
}
`, name, slug, bodyA)
		},
		setPrimary: func(ctx context.Context, client *netbox.APIClient, interfaceID int64, macID *int64) error {
			patch := netbox.PatchedWritableVMInterfaceRequest{PrimaryMacAddress: *netbox.NewNullableInt64(macID)}
			_, _, err := client.VirtualizationAPI.VirtualizationInterfacesPartialUpdate(ctx, interfaceID).PatchedWritableVMInterfaceRequest(patch).Execute()
			return err
		},
	},
}

// runForMACInterfaceKinds runs a test for interfaces and VM interfaces, with
// cleanup of everything macInterfaceKind.config creates.
func runForMACInterfaceKinds(t *testing.T, test func(t *testing.T, kind macInterfaceKind, name, slug string)) {
	t.Helper()
	t.Parallel()
	for kindName, kind := range macInterfaceKinds {
		t.Run(kindName, func(t *testing.T) {
			t.Parallel()
			name := testutil.RandomName("tf-test-mac")
			slug := testutil.RandomSlug("tf-test-mac")
			cleanup := testutil.NewCleanupResource(t)
			if kindName == "interface" {
				cleanup.RegisterSiteCleanup(slug)
				cleanup.RegisterManufacturerCleanup(slug)
				cleanup.RegisterDeviceTypeCleanup(slug)
				cleanup.RegisterDeviceRoleCleanup(slug)
				cleanup.RegisterDeviceCleanup(name)
			} else {
				cleanup.RegisterClusterTypeCleanup(slug)
				cleanup.RegisterClusterCleanup(name)
				cleanup.RegisterVirtualMachineCleanup(name)
			}
			test(t, kind, name, slug)
		})
	}
}

func TestAccMACAddressResource_basic(t *testing.T) {
	t.Parallel()

	mac := testutil.RandomMACAddress()
	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterMACAddressCleanup(mac)

	config := fmt.Sprintf(`
resource "netbox_mac_address" "test" {
  mac_address = %q
}
`, mac)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		CheckDestroy:             testutil.CheckMACAddressDestroy,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("netbox_mac_address.test", "id"),
					resource.TestCheckResourceAttr("netbox_mac_address.test", "mac_address", mac),
					resource.TestCheckNoResourceAttr("netbox_mac_address.test", "assigned_object_type"),
					resource.TestCheckNoResourceAttr("netbox_mac_address.test", "assigned_object_id"),
				),
			},
			{
				ResourceName:      "netbox_mac_address.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				ResourceName:    "netbox_mac_address.test",
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithResourceIdentity,
			},
		},
	})
}

// Every optional attribute can be set, changed and cleared.
func TestAccMACAddressResource_full(t *testing.T) {
	runForMACInterfaceKinds(t, func(t *testing.T, kind macInterfaceKind, name, slug string) {
		mac, mac2 := testutil.RandomMACAddress(), testutil.RandomMACAddress()
		testutil.NewCleanupResource(t).RegisterTagCleanup(slug)
		config := func(address, body string) string {
			return kind.config(name, slug, "") + fmt.Sprintf(`
resource "netbox_tag" "test" {
  name = %[1]q
  slug = %[2]q
}

resource "netbox_mac_address" "test" {
  mac_address          = %[3]q
  assigned_object_type = %[4]q
  assigned_object_id   = %[5]s.a.id
  %[6]s
}
`, name, slug, address, kind.objectType, kind.resourceType, body)
		}
		full := config(mac, `description = "Port 1"
  comments    = "From the label"
  tags        = [netbox_tag.test.slug]`)

		resource.Test(t, resource.TestCase{
			PreCheck:                 func() { testutil.TestAccPreCheck(t) },
			ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
			CheckDestroy:             testutil.CheckMACAddressDestroy,
			Steps: []resource.TestStep{
				{
					Config: full,
					Check: resource.ComposeTestCheckFunc(
						resource.TestCheckResourceAttr("netbox_mac_address.test", "mac_address", mac),
						resource.TestCheckResourceAttr("netbox_mac_address.test", "assigned_object_type", kind.objectType),
						resource.TestCheckResourceAttrPair("netbox_mac_address.test", "assigned_object_id", kind.resourceType+".a", "id"),
						resource.TestCheckResourceAttr("netbox_mac_address.test", "description", "Port 1"),
						resource.TestCheckResourceAttr("netbox_mac_address.test", "comments", "From the label"),
						resource.TestCheckTypeSetElemAttr("netbox_mac_address.test", "tags.*", slug),
						// Assigned, but not primary.
						resource.TestCheckNoResourceAttr(kind.resourceType+".a", "primary_mac_address"),
					),
				},
				{
					ResourceName:            "netbox_mac_address.test",
					ImportState:             true,
					ImportStateVerify:       true,
					ImportStateVerifyIgnore: []string{"tags"},
				},
				{
					Config: config(mac2, `tags = []`),
					ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("netbox_mac_address.test", plancheck.ResourceActionUpdate),
					}},
					Check: resource.ComposeTestCheckFunc(
						resource.TestCheckResourceAttr("netbox_mac_address.test", "mac_address", mac2),
						resource.TestCheckNoResourceAttr("netbox_mac_address.test", "description"),
						resource.TestCheckNoResourceAttr("netbox_mac_address.test", "comments"),
						resource.TestCheckResourceAttr("netbox_mac_address.test", "tags.#", "0"),
						resource.TestCheckResourceAttrPair("netbox_mac_address.test", "assigned_object_id", kind.resourceType+".a", "id"),
					),
				},
			},
		})
	})
}

// Assigning an unassigned MAC address updates it. Moving or unassigning it
// replaces it, because NetBox refuses both for a primary MAC address.
func TestAccMACAddressResource_assignment(t *testing.T) {
	runForMACInterfaceKinds(t, func(t *testing.T, kind macInterfaceKind, name, slug string) {
		mac := testutil.RandomMACAddress()
		testutil.NewCleanupResource(t).RegisterMACAddressCleanup(mac)
		config := func(target string) string {
			assignment := ""
			if target != "" {
				assignment = fmt.Sprintf("assigned_object_type = %q\n  assigned_object_id = %s.%s.id", kind.objectType, kind.resourceType, target)
			}
			return kind.config(name, slug, "") + fmt.Sprintf(`
resource "netbox_mac_address" "test" {
  mac_address = %q
  %s
}
`, mac, assignment)
		}
		step := func(target string, action plancheck.ResourceActionType) resource.TestStep {
			check := resource.TestCheckNoResourceAttr("netbox_mac_address.test", "assigned_object_id")
			if target != "" {
				check = resource.TestCheckResourceAttrPair("netbox_mac_address.test", "assigned_object_id", kind.resourceType+"."+target, "id")
			}
			return resource.TestStep{
				Config: config(target),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("netbox_mac_address.test", action),
				}},
				Check: check,
			}
		}
		resource.Test(t, resource.TestCase{
			PreCheck:                 func() { testutil.TestAccPreCheck(t) },
			ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
			CheckDestroy:             testutil.CheckMACAddressDestroy,
			Steps: []resource.TestStep{
				step("", plancheck.ResourceActionCreate),
				step("a", plancheck.ResourceActionUpdate),
				step("b", plancheck.ResourceActionReplace),
				step("", plancheck.ResourceActionReplace),
			},
		})
	})
}

// NetBox stores MAC addresses in upper case.
func TestAccMACAddressResource_caseInsensitive(t *testing.T) {
	t.Parallel()

	suffix := testutil.RandomMACAddress()[8:]
	config := func(prefix string) string {
		return fmt.Sprintf(`
resource "netbox_mac_address" "test" {
  mac_address = "%s%s"
}
`, prefix, suffix)
	}
	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterMACAddressCleanup("02:AB:CD" + suffix)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		CheckDestroy:             testutil.CheckMACAddressDestroy,
		Steps: []resource.TestStep{
			{
				Config: config("02:ab:cd"),
				Check:  resource.TestCheckResourceAttr("netbox_mac_address.test", "mac_address", "02:ab:cd"+suffix),
			},
			{
				Config:   config("02:AB:CD"),
				PlanOnly: true,
			},
		},
	})
}

func TestAccMACAddressResource_externalDeletion(t *testing.T) {
	t.Parallel()

	mac := testutil.RandomMACAddress()
	testutil.RunExternalDeletionTest(t, testutil.ExternalDeletionTestConfig{
		ResourceName: "netbox_mac_address",
		Config: func() string {
			return fmt.Sprintf("resource \"netbox_mac_address\" \"test\" {\n  mac_address = %q\n}\n", mac)
		},
		DeleteFunc: func(ctx context.Context, id string) error {
			client, err := testutil.GetSharedClient()
			if err != nil {
				return err
			}
			macID, err := strconv.ParseInt(id, 10, 64)
			if err != nil {
				return err
			}
			_, err = client.DcimAPI.DcimMacAddressesDestroy(ctx, macID).Execute()
			return err
		},
		CheckDestroy: testutil.CheckMACAddressDestroy,
	})
}

func TestAccMACAddressResource_validationErrors(t *testing.T) {
	testutil.RunMultiValidationErrorTest(t, testutil.MultiValidationErrorTestConfig{
		ResourceName: "netbox_mac_address",
		TestCases: map[string]testutil.ValidationErrorCase{
			"missing_mac_address": {
				Config:        func() string { return `resource "netbox_mac_address" "test" {}` },
				ExpectedError: regexp.MustCompile(`The argument "mac_address" is required`),
			},
			"invalid_mac_address": {
				Config:        func() string { return `resource "netbox_mac_address" "test" { mac_address = "0011.2233.4455" }` },
				ExpectedError: regexp.MustCompile(`Invalid MAC Address`),
			},
			"unsupported_object_type": {
				Config: func() string {
					return `resource "netbox_mac_address" "test" {
  mac_address          = "00:11:22:33:44:55"
  assigned_object_type = "dcim.device"
  assigned_object_id   = 1
}`
				},
				ExpectedError: regexp.MustCompile(`value must be one of`),
			},
			"object_type_without_id": {
				Config: func() string {
					return `resource "netbox_mac_address" "test" {
  mac_address          = "00:11:22:33:44:55"
  assigned_object_type = "dcim.interface"
}`
				},
				ExpectedError: regexp.MustCompile(`Invalid Attribute Combination`),
			},
			"object_id_without_type": {
				Config: func() string {
					return `resource "netbox_mac_address" "test" {
  mac_address        = "00:11:22:33:44:55"
  assigned_object_id = 1
}`
				},
				ExpectedError: regexp.MustCompile(`Invalid Attribute Combination`),
			},
		},
	})
}

// resourceNumericID returns the ID of a resource in the state as a number.
func resourceNumericID(s *terraform.State, address string) (int64, error) {
	rs, ok := s.RootModule().Resources[address]
	if !ok {
		return 0, fmt.Errorf("%s not found in state", address)
	}
	return strconv.ParseInt(rs.Primary.ID, 10, 64)
}
