package testutil

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// RandomMACAddress generates a random locally administered MAC address, in the
// upper-case form NetBox returns.
func RandomMACAddress() string {
	n := acctest.RandIntRange(0, 1<<31-1)
	return fmt.Sprintf("02:%02X:%02X:%02X:%02X:%02X", acctest.RandIntRange(0, 256), n>>24&0xff, n>>16&0xff, n>>8&0xff, n&0xff)
}

// RegisterMACAddressCleanup deletes every MAC address object with the given
// address after the test completes.
func (c *CleanupResource) RegisterMACAddressCleanup(address string) {
	c.t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		list, _, err := c.client.DcimAPI.DcimMacAddressesList(ctx).MacAddress([]string{address}).Execute()
		if err != nil {
			c.t.Logf("Cleanup: failed to list MAC addresses %s: %v", address, err)
			return
		}
		for _, mac := range list.GetResults() {
			if _, err := c.client.DcimAPI.DcimMacAddressesDestroy(ctx, mac.GetId()).Execute(); err != nil {
				c.t.Logf("Cleanup: failed to delete MAC address %d (%s): %v", mac.GetId(), address, err)
			}
		}
	})
}

// CheckMACAddressDestroy verifies that MAC addresses have been destroyed.
func CheckMACAddressDestroy(s *terraform.State) error {
	client, err := GetSharedClient()
	if err != nil {
		return fmt.Errorf("failed to get client: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	for _, rs := range s.RootModule().Resources {
		if rs.Type != "netbox_mac_address" {
			continue
		}
		id, err := strconv.ParseInt(rs.Primary.ID, 10, 64)
		if err != nil {
			return fmt.Errorf("invalid MAC address ID %q: %w", rs.Primary.ID, err)
		}
		_, resp, err := client.DcimAPI.DcimMacAddressesRetrieve(ctx, id).Execute()
		if err == nil && resp.StatusCode == http.StatusOK {
			return fmt.Errorf("MAC address with ID %d still exists", id)
		}
	}
	return nil
}
