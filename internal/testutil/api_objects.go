package testutil

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// These work for any type of object. A path is the one of the object's list
// under /api/, such as "users/owners/".

// SkipWithout skips an acceptance test on NetBox releases that don't have what
// it tests. TestUnsupportedRelease covers those.
func SkipWithout(t *testing.T, capability netboxversion.Capability) {
	t.Helper()
	if since := capability.Since(); !NetBoxAtLeast(t, since.Major, since.Minor) {
		t.Skipf("NetBox has no %s before %s", capability, since)
	}
}

// TestUnsupportedRelease checks, on NetBox releases without the capability, that
// planning each configuration says which release it needs.
func TestUnsupportedRelease(t *testing.T, capability netboxversion.Capability, configs map[string]string) {
	t.Helper()
	since := capability.Since()
	if NetBoxAtLeast(t, since.Major, since.Minor) {
		t.Skipf("NetBox has %s from %s on", capability, since)
	}
	for name, config := range configs {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { TestAccPreCheck(t) },
				ProtoV6ProviderFactories: TestAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{{
					Config:      config,
					PlanOnly:    true,
					ExpectError: regexp.MustCompile(regexp.QuoteMeta(fmt.Sprintf("Requires NetBox %s or later", since))),
				}},
			})
		})
	}
}

// RegisterObjectCleanup deletes the objects with a value in a field, such as the
// name, that are left when the test ends. The value must be unique to the test.
func (c *CleanupResource) RegisterObjectCleanup(path, field, value string) {
	c.t.Cleanup(func() {
		var list struct {
			Results []struct {
				ID int64 `json:"id"`
			} `json:"results"`
		}
		query := path + "?" + url.Values{field: {value}}.Encode()
		if status, err := callAPI(http.MethodGet, query, &list); err != nil || status != http.StatusOK {
			c.t.Logf("Cleanup: failed to list %s: status %d, %v", query, status, err)
			return
		}
		for _, object := range list.Results {
			if err := DeleteObject(path, fmt.Sprint(object.ID)); err != nil {
				c.t.Logf("Cleanup: %v", err)
			}
		}
	})
}

// CheckObjectsDestroyed verifies that no resource of a type is left in NetBox.
func CheckObjectsDestroyed(resourceType, path string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		for _, rs := range s.RootModule().Resources {
			if rs.Type != resourceType {
				continue
			}
			status, err := callAPI(http.MethodGet, path+rs.Primary.ID+"/", nil)
			if err != nil {
				return err
			}
			if status != http.StatusNotFound {
				return fmt.Errorf("%s %s still exists: status %d", resourceType, rs.Primary.ID, status)
			}
		}
		return nil
	}
}

// DeleteObject deletes an object outside Terraform.
func DeleteObject(path, id string) error {
	status, err := callAPI(http.MethodDelete, path+id+"/", nil)
	if err == nil && status != http.StatusNoContent {
		err = fmt.Errorf("status %d", status)
	}
	if err != nil {
		return fmt.Errorf("failed to delete %s%s: %w", path, id, err)
	}
	return nil
}

// callAPI sends a request without a body, and decodes a successful response
// into result unless that is nil.
func callAPI(method, path string, result any) (int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimSuffix(os.Getenv("NETBOX_SERVER_URL"), "/")+"/api/"+path, http.NoBody) //nolint:gosec // The URL of the test server.
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", utils.AuthorizationHeader(os.Getenv("NETBOX_API_TOKEN")))
	resp, err := http.DefaultClient.Do(req) //nolint:gosec // The URL of the test server.
	if err != nil {
		return 0, err
	}
	defer utils.CloseResponseBody(resp)
	if result != nil && resp.StatusCode == http.StatusOK {
		return resp.StatusCode, json.NewDecoder(resp.Body).Decode(result)
	}
	return resp.StatusCode, nil
}
