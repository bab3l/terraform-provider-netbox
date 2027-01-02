// Package testutil provides utilities for acceptance testing of the Netbox provider.

package testutil

import (
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

var (
	// sharedClient is a singleton API client used across tests.
	sharedClient *netbox.APIClient

	sharedClientOnce sync.Once

	sharedClientErr error
)

// GetSharedClient returns a shared Netbox API client for use in acceptance tests.
// The client is created once and reused across all tests.
func GetSharedClient() (*netbox.APIClient, error) {
	sharedClientOnce.Do(func() {
		serverURL := os.Getenv("NETBOX_SERVER_URL")

		apiToken := os.Getenv("NETBOX_API_TOKEN")

		if serverURL == "" || apiToken == "" {
			sharedClientErr = fmt.Errorf("NETBOX_SERVER_URL and NETBOX_API_TOKEN environment variables must be set")

			return
		}

		cfg := netbox.NewConfiguration()

		cfg.Servers = netbox.ServerConfigurations{
			{URL: serverURL},
		}

		cfg.DefaultHeader = map[string]string{
			"Authorization": utils.AuthorizationHeader(apiToken),
		}

		sharedClient = netbox.NewAPIClient(cfg)
	})

	return sharedClient, sharedClientErr
}

// RandomName generates a unique resource name with a given prefix.
// This helps avoid conflicts between test runs.
func RandomName(prefix string) string {
	return fmt.Sprintf("%s-%s", prefix, acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum))
}

// RandomSlug generates a unique slug with a given prefix.
// Slugs are lowercase with hyphens.
func RandomSlug(prefix string) string {
	return fmt.Sprintf("%s-%s", strings.ToLower(prefix), strings.ToLower(acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)))
}

// GenerateSlug generates a unique slug with a given prefix.
// This is an alias for RandomSlug for readability.
func GenerateSlug(prefix string) string {
	return RandomSlug(prefix)
}

// RandomVID generates a random VLAN ID between 2 and 4094.
// Range is limited to avoid reserved VLAN IDs.
func RandomVID() int32 {
	return int32(acctest.RandIntRange(2, 4094)) // #nosec G115 -- test value in safe range
}

// RandomRD generates a random route distinguisher in ASN:number form
// (e.g. "65000:123456"). NetBox requires VRF route distinguishers to be unique,
// so parallel tests must never share a fixed one.
func RandomRD() string {
	return fmt.Sprintf("65000:%d", acctest.RandIntRange(1000, 999999999))
}

// RandomFHRPGroupID generates a random FHRP group ID between 1 and 32767,
// the highest number NetBox accepts. Tests that run in parallel must not get the
// same number, so use this instead of a smaller range.
func RandomFHRPGroupID() int32 {
	return int32(acctest.RandIntRange(1, 32768)) // #nosec G115 -- test value in safe range
}

// used holds the addresses and prefixes that unused returned.
var used sync.Map

// unused calls generate until it returns a value that no other test of this
// process has. There are only 65,000 IPv4 prefixes, so two of a few hundred
// random ones are often the same.
func unused(generate func() string) string {
	for {
		value := generate()
		if _, found := used.LoadOrStore(value, true); !found {
			return value
		}
	}
}

// RandomIPv4Prefix generates a random private IPv4 prefix.
// Uses 10.x.x.0/24 format to avoid conflicts.
func RandomIPv4Prefix() string {
	return unused(func() string {
		// Use 10.x.x.0/24 format
		second := acctest.RandIntRange(0, 255)

		third := acctest.RandIntRange(0, 255)

		return fmt.Sprintf("10.%d.%d.0/24", second, third)
	})
}

// RandomIPv6Prefix generates a random IPv6 prefix using ULA (Unique Local Address).
// Uses fd00:xxxx:xxxx::/48 format.
// Returns normalized format (without leading zeros) to match Netbox API behavior.
func RandomIPv6Prefix() string {
	return unused(func() string {
		// Use fd00:xxxx:xxxx::/48 format (ULA)
		segment1 := acctest.RandIntRange(0, 65535)
		segment2 := acctest.RandIntRange(0, 65535)

		return fmt.Sprintf("fd00:%04x:%04x::/48", segment1, segment2)
	})
}

// RandomIPv4Address generates a random private IPv4 address with CIDR notation.
// Uses 10.x.x.x/32 format to avoid conflicts.
func RandomIPv4Address() string {
	return unused(func() string {
		second := acctest.RandIntRange(0, 255)

		third := acctest.RandIntRange(0, 255)

		fourth := acctest.RandIntRange(1, 254)

		return fmt.Sprintf("10.%d.%d.%d/32", second, third, fourth)
	})
}

// RandomIPv6Address generates a random IPv6 address with CIDR notation using ULA.
// Uses fd00:xxxx:xxxx::x/128 format.
func RandomIPv6Address() string {
	return unused(func() string {
		segment1 := acctest.RandIntRange(0, 65535)

		segment2 := acctest.RandIntRange(0, 65535)

		host := acctest.RandIntRange(1, 65535)
		return fmt.Sprintf("fd00:%04x:%04x::%04x/128", segment1, segment2, host)
	})
}

// RandomColor generates a random hex color for tags.
func RandomColor() string {
	return fmt.Sprintf("%06x", acctest.RandIntRange(0, 16777215))
}

// RandomEmail generates a random email address for testing.
func RandomEmail(prefix string) string {
	return fmt.Sprintf("%s-%s@example.com", prefix, acctest.RandStringFromCharSet(6, acctest.CharSetAlphaNum))
}

// RandomURL generates a random URL for testing.
func RandomURL(prefix string) string {
	return fmt.Sprintf("https://%s-%s.example.com", prefix, acctest.RandStringFromCharSet(6, acctest.CharSetAlphaNum))
}

// RandomDate generates a random ISO date string for testing.
func RandomDate() string {
	year := acctest.RandIntRange(2020, 2025)
	month := acctest.RandIntRange(1, 12)
	day := acctest.RandIntRange(1, 28) // Safe day range for all months
	return fmt.Sprintf("%d-%02d-%02d", year, month, day)
}

// RandomJSON generates a random JSON object for testing.
func RandomJSON() string {
	key := acctest.RandStringFromCharSet(6, acctest.CharSetAlpha)
	value := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	return fmt.Sprintf(`{"test_%s":"%s"}`, key, value)
}

// RandomCustomFieldName generates a random custom field name (alphanumeric + underscores only).
func RandomCustomFieldName(prefix string) string {
	return fmt.Sprintf("%s_%s", prefix, acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum))
}

// TestAccPreCheck validates the necessary test environment variables exist.
// It should be called at the beginning of each acceptance test.
func TestAccPreCheck(t interface {
	Fatal(args ...interface{})
	Skip(args ...interface{})
	Helper()
}) {
	t.Helper()

	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC must be set for acceptance tests")
	}

	if os.Getenv("NETBOX_SERVER_URL") == "" {
		t.Fatal("NETBOX_SERVER_URL must be set for acceptance tests")
	}

	if os.Getenv("NETBOX_API_TOKEN") == "" {
		t.Fatal("NETBOX_API_TOKEN must be set for acceptance tests")
	}
}

// ExtractResourceAttr returns a check function that extracts an attribute value
// from a resource and stores it in the provided pointer.
// This is useful for capturing IDs or other values during test steps for later use.
func ExtractResourceAttr(resourceName, attrName string, value *string) func(*terraform.State) error {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return fmt.Errorf("resource not found: %s", resourceName)
		}

		attrValue, ok := rs.Primary.Attributes[attrName]
		if !ok {
			return fmt.Errorf("attribute %q not found on resource %s", attrName, resourceName)
		}

		*value = attrValue
		return nil
	}
}
