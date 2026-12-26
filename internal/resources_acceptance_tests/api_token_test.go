package resources_acceptance_tests

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/config"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// TestAccAPIToken_versions manages an object with a v1 and with a v2 API token,
// whichever version the rest of the suite uses. CI runs the suite with a v2
// token on NetBox 4.5 and later, so this is what covers v1 tokens there.
func TestAccAPIToken_versions(t *testing.T) {
	t.Parallel()

	testutil.TestAccPreCheck(t)
	if !testutil.NetBoxAtLeast(t, 4, 5) {
		t.Skip("NetBox before 4.5 has only v1 tokens, which the whole suite uses there")
	}
	_, user, err := netboxAPI(http.MethodGet, "authentication-check/", nil)
	if err != nil {
		t.Fatal(err)
	}

	for _, version := range []int{1, 2} {
		t.Run(fmt.Sprintf("v%d", version), func(t *testing.T) {
			t.Parallel()

			// NetBox 4.5.10 takes our secret but doesn't return it. 4.7.8
			// ignores ours, and returns the one it generated.
			token := acctest.RandStringFromCharSet(40, acctest.CharSetAlphaNum)
			_, created, err := netboxAPI(http.MethodPost, "users/tokens/", map[string]any{
				"user": user["id"], "version": version, "token": token, "description": t.Name(),
			})
			if err != nil {
				t.Fatal(err)
			}
			tokenPath := fmt.Sprintf("users/tokens/%.0f/", created["id"])
			t.Cleanup(func() {
				if _, _, err := netboxAPI(http.MethodDelete, tokenPath, nil); err != nil {
					t.Errorf("failed to delete the test's token: %v", err)
				}
			})
			if returned, _ := created["token"].(string); returned != "" {
				token = returned
			}
			if version == 2 {
				token = fmt.Sprintf("nbt_%s.%s", created["key"], token)
			}

			name, slug := testutil.RandomName("tag-token"), testutil.RandomSlug("tag-token")
			// A variable keeps the token out of the configuration, which
			// failures can print.
			variables := config.Variables{"api_token": config.StringVariable(token)}
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{
					{
						Config:          testAccAPITokenConfig(name, slug, "created"),
						ConfigVariables: variables,
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr("netbox_tag.test", "description", "created"),
							testAccCheckAPITokenUsed(t, tokenPath, version),
						),
					},
					{
						Config:          testAccAPITokenConfig(name, slug, "updated"),
						ConfigVariables: variables,
						Check:           resource.TestCheckResourceAttr("netbox_tag.test", "description", "updated"),
					},
				},
			})
		})
	}
}

// testAccCheckAPITokenUsed checks that NetBox has the token at path with this
// version, and has accepted it at least once.
func testAccCheckAPITokenUsed(t *testing.T, path string, version int) resource.TestCheckFunc {
	return func(*terraform.State) error {
		_, token, err := netboxAPI(http.MethodGet, path, nil)
		if err != nil {
			return err
		}
		if token["version"] != float64(version) || token["last_used"] == nil {
			return fmt.Errorf("token version %v, last used %v; want version %d, in use", token["version"], token["last_used"], version)
		}
		t.Logf("NetBox accepted the provider's v%d token at %v", version, token["last_used"])
		return nil
	}
}

func testAccAPITokenConfig(name, slug, description string) string {
	return fmt.Sprintf(`
variable "api_token" {
  type      = string
  sensitive = true
}

provider "netbox" {
  api_token = var.api_token
}

resource "netbox_tag" "test" {
  name        = %q
  slug        = %q
  description = %q
}
`, name, slug, description)
}
