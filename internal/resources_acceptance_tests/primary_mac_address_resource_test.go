package resources_acceptance_tests

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// primaryMACConfig returns two MAC addresses, "a" and "b", assigned to the
// interfaces ifaceA and ifaceB.
func primaryMACConfig(kind macInterfaceKind, macA, ifaceA, macB, ifaceB string) string {
	config := ""
	for _, m := range [][3]string{{"a", macA, ifaceA}, {"b", macB, ifaceB}} {
		config += fmt.Sprintf(`
resource "netbox_mac_address" %[1]q {
  mac_address          = %[2]q
  assigned_object_type = %[3]q
  assigned_object_id   = %[4]s.%[5]s.id
}
`, m[0], m[1], kind.objectType, kind.resourceType, m[2])
	}
	return config
}

func primaryMACAssignment(kind macInterfaceKind, iface, mac string) string {
	return fmt.Sprintf(`
resource %[1]q "test" {
  interface           = %[2]s.%[3]s.id
  primary_mac_address = netbox_mac_address.%[4]s.id
}
`, kind.primaryResource(), kind.resourceType, iface, mac)
}

// checkPrimaryMAC checks in NetBox which MAC address is primary, since the
// interface's own state is only current after the next refresh. An empty mac
// means none.
func checkPrimaryMAC(kind macInterfaceKind, iface, mac string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		client, err := testutil.GetSharedClient()
		if err != nil {
			return err
		}
		id, err := resourceNumericID(s, kind.resourceType+"."+iface)
		if err != nil {
			return err
		}
		var primary *netbox.BriefMACAddress
		if kind.objectType == "dcim.interface" {
			got, _, getErr := client.DcimAPI.DcimInterfacesRetrieve(context.Background(), id).Execute()
			if getErr != nil {
				return getErr
			}
			primary = got.PrimaryMacAddress.Get()
		} else {
			got, _, getErr := client.VirtualizationAPI.VirtualizationInterfacesRetrieve(context.Background(), id).Execute()
			if getErr != nil {
				return getErr
			}
			primary = got.PrimaryMacAddress.Get()
		}
		got := ""
		if primary != nil {
			got = primary.GetMacAddress()
		}
		if got != mac {
			return fmt.Errorf("primary MAC address of interface %q is %q, want %q", iface, got, mac)
		}
		return nil
	}
}

func TestAccPrimaryMACAddressResource_lifecycle(t *testing.T) {
	runForMACInterfaceKinds(t, func(t *testing.T, kind macInterfaceKind, name, slug string) {
		macA, macB := testutil.RandomMACAddress(), testutil.RandomMACAddress()
		primary := kind.primaryResource() + ".test"
		ifaceA := kind.resourceType + ".a"

		resource.Test(t, resource.TestCase{
			PreCheck:                 func() { testutil.TestAccPreCheck(t) },
			ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
			CheckDestroy:             testutil.CheckMACAddressDestroy,
			Steps: []resource.TestStep{
				{
					// The interface, its MAC addresses and the assignment in one apply.
					Config: kind.config(name, slug, "") + primaryMACConfig(kind, macA, "a", macB, "a") + primaryMACAssignment(kind, "a", "a"),
					Check: resource.ComposeTestCheckFunc(
						resource.TestCheckResourceAttrPair(primary, "id", ifaceA, "id"),
						resource.TestCheckResourceAttrPair(primary, "interface", ifaceA, "id"),
						resource.TestCheckResourceAttrPair(primary, "primary_mac_address", "netbox_mac_address.a", "id"),
						checkPrimaryMAC(kind, "a", macA),
					),
				},
				{
					RefreshState: true,
					Check: resource.ComposeTestCheckFunc(
						resource.TestCheckResourceAttr(ifaceA, "mac_address", macA),
						resource.TestCheckResourceAttrPair(ifaceA, "primary_mac_address", "netbox_mac_address.a", "id"),
						resource.TestCheckNoResourceAttr(kind.resourceType+".b", "mac_address"),
						resource.TestCheckNoResourceAttr(kind.resourceType+".b", "primary_mac_address"),
					),
				},
				{
					ResourceName:      primary,
					ImportState:       true,
					ImportStateVerify: true,
				},
				{
					// Updating the interface keeps its primary MAC address.
					Config: kind.config(name, slug, "mtu = 9000") + primaryMACConfig(kind, macA, "a", macB, "a") + primaryMACAssignment(kind, "a", "a"),
					ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(ifaceA, plancheck.ResourceActionUpdate),
						plancheck.ExpectResourceAction("netbox_mac_address.a", plancheck.ResourceActionNoop),
						plancheck.ExpectResourceAction(primary, plancheck.ResourceActionNoop),
					}},
					Check: resource.ComposeTestCheckFunc(
						resource.TestCheckResourceAttr(ifaceA, "mac_address", macA),
						checkPrimaryMAC(kind, "a", macA),
					),
				},
				{
					// Another MAC address of the same interface becomes primary.
					Config: kind.config(name, slug, "") + primaryMACConfig(kind, macA, "a", macB, "a") + primaryMACAssignment(kind, "a", "b"),
					ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(primary, plancheck.ResourceActionUpdate),
					}},
					Check: checkPrimaryMAC(kind, "a", macB),
				},
				{
					// The primary MAC address moves to another interface.
					Config: kind.config(name, slug, "") + primaryMACConfig(kind, macA, "a", macB, "b") + primaryMACAssignment(kind, "b", "b"),
					Check: resource.ComposeTestCheckFunc(
						checkPrimaryMAC(kind, "a", ""),
						checkPrimaryMAC(kind, "b", macB),
					),
				},
				{
					// Without the assignment, the MAC address stays assigned but isn't primary.
					Config: kind.config(name, slug, "") + primaryMACConfig(kind, macA, "a", macB, "b"),
					Check: resource.ComposeTestCheckFunc(
						checkPrimaryMAC(kind, "b", ""),
						resource.TestCheckResourceAttrPair("netbox_mac_address.b", "assigned_object_id", kind.resourceType+".b", "id"),
					),
				},
			},
		})
	})
}

// If the primary MAC address is cleared outside of Terraform, the plan sets it again.
func TestAccPrimaryMACAddressResource_externalChange(t *testing.T) {
	runForMACInterfaceKinds(t, func(t *testing.T, kind macInterfaceKind, name, slug string) {
		macA, macB := testutil.RandomMACAddress(), testutil.RandomMACAddress()
		config := kind.config(name, slug, "") + primaryMACConfig(kind, macA, "a", macB, "b") + primaryMACAssignment(kind, "a", "a")
		var interfaceID int64

		resource.Test(t, resource.TestCase{
			PreCheck:                 func() { testutil.TestAccPreCheck(t) },
			ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
			CheckDestroy:             testutil.CheckMACAddressDestroy,
			Steps: []resource.TestStep{
				{
					Config: config,
					Check: func(s *terraform.State) (err error) {
						interfaceID, err = resourceNumericID(s, kind.resourceType+".a")
						return err
					},
				},
				{
					PreConfig: func() {
						client, err := testutil.GetSharedClient()
						if err == nil {
							err = kind.setPrimary(context.Background(), client, interfaceID, nil)
						}
						if err != nil {
							t.Fatal(err)
						}
					},
					Config: config,
					ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(kind.primaryResource()+".test", plancheck.ResourceActionCreate),
					}},
					Check: checkPrimaryMAC(kind, "a", macA),
				},
			},
		})
	})
}

// NetBox needs the MAC address assigned to the interface first. Some releases
// don't check this for VM interfaces, so the provider does.
func TestAccPrimaryMACAddressResource_notAssigned(t *testing.T) {
	runForMACInterfaceKinds(t, func(t *testing.T, kind macInterfaceKind, name, slug string) {
		macA, macB := testutil.RandomMACAddress(), testutil.RandomMACAddress()
		resource.Test(t, resource.TestCase{
			PreCheck:                 func() { testutil.TestAccPreCheck(t) },
			ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
			CheckDestroy:             testutil.CheckMACAddressDestroy,
			Steps: []resource.TestStep{{
				Config:      kind.config(name, slug, "") + primaryMACConfig(kind, macA, "a", macB, "b") + primaryMACAssignment(kind, "a", "b"),
				ExpectError: regexp.MustCompile(`MAC address not assigned to the interface`),
			}},
		})
	})
}

// A 0.1 configuration sets mac_address on the interface. The error says what to
// write instead.
func TestAccPrimaryMACAddressResource_migrationError(t *testing.T) {
	runForMACInterfaceKinds(t, func(t *testing.T, kind macInterfaceKind, name, slug string) {
		resource.Test(t, resource.TestCase{
			PreCheck:                 func() { testutil.TestAccPreCheck(t) },
			ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
			Steps: []resource.TestStep{{
				Config: kind.config(name, slug, `mac_address = "00:11:22:33:44:55"`),
				ExpectError: regexp.MustCompile(`(?s)mac_address can no longer be set on ` + kind.resourceType +
					`.*resource "netbox_mac_address" "example".*mac_address\s+= "00:11:22:33:44:55".*resource "` + kind.primaryResource() + `" "example"`),
			}},
		})
	})
}

// The migration guide's steps: NetBox's 4.2 upgrade created the MAC address
// object and made it primary, and the user imports both. Nothing changes.
func TestAccPrimaryMACAddressResource_migrationImport(t *testing.T) {
	runForMACInterfaceKinds(t, func(t *testing.T, kind macInterfaceKind, name, slug string) {
		mac := testutil.RandomMACAddress()
		testutil.NewCleanupResource(t).RegisterMACAddressCleanup(mac)
		interfaces := kind.config(name, slug, "")
		var interfaceID int64

		resource.Test(t, resource.TestCase{
			PreCheck:                 func() { testutil.TestAccPreCheck(t) },
			ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
			CheckDestroy:             testutil.CheckMACAddressDestroy,
			Steps: []resource.TestStep{
				{
					Config: interfaces,
					Check: func(s *terraform.State) (err error) {
						interfaceID, err = resourceNumericID(s, kind.resourceType+".a")
						return err
					},
				},
				{
					PreConfig: func() {
						client, err := testutil.GetSharedClient()
						if err != nil {
							t.Fatal(err)
						}
						ctx := context.Background()
						request := netbox.NewMACAddressRequest(mac)
						request.SetAssignedObjectType(kind.objectType)
						request.SetAssignedObjectId(interfaceID)
						created, _, err := client.DcimAPI.DcimMacAddressesCreate(ctx).MACAddressRequest(*request).Execute()
						if err != nil {
							t.Fatal(err)
						}
						if err := kind.setPrimary(ctx, client, interfaceID, &created.Id); err != nil {
							t.Fatal(err)
						}
					},
					Config: interfaces + fmt.Sprintf(`
import {
  to = netbox_mac_address.eth0
  id = %[1]s.a.primary_mac_address
}

resource "netbox_mac_address" "eth0" {
  mac_address          = lower(%[2]q)
  assigned_object_type = %[3]q
  assigned_object_id   = %[1]s.a.id
}

import {
  to = %[1]s_primary_mac_address.eth0
  id = %[1]s.a.id
}

resource "%[1]s_primary_mac_address" "eth0" {
  interface           = %[1]s.a.id
  primary_mac_address = netbox_mac_address.eth0.id
}
`, kind.resourceType, mac, kind.objectType),
					ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(kind.resourceType+".a", plancheck.ResourceActionNoop),
						plancheck.ExpectResourceAction("netbox_mac_address.eth0", plancheck.ResourceActionNoop),
						plancheck.ExpectResourceAction(kind.primaryResource()+".eth0", plancheck.ResourceActionNoop),
					}},
					Check: checkPrimaryMAC(kind, "a", mac),
				},
			},
		})
	})
}
