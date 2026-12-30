package resources_acceptance_tests

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const (
	customObjectsAPI    = "plugins/custom-objects/"
	customObjectAddress = "netbox_custom_object.test"
)

// customObjectTest has a type with a field of every kind.
type customObjectTest struct {
	t    *testing.T
	slug string
	path string // of the object, after saveObject
}

func mustAPI(t *testing.T, method, path string, body any) map[string]any {
	t.Helper()
	status, result, err := netboxAPI(method, path, body)
	if err != nil || status > 299 {
		t.Fatalf("%s %s: status %d, %v, %v", method, path, status, result, err)
	}
	return result
}

func hasCustomObjects(t *testing.T) bool {
	t.Helper()
	testutil.TestAccPreCheck(t)
	plugins, _ := mustAPI(t, http.MethodGet, "status/", nil)["plugins"].(map[string]any)
	_, found := plugins["netbox_custom_objects"]
	return found
}

func newCustomObjectTest(t *testing.T) *customObjectTest {
	t.Helper()
	if !hasCustomObjects(t) {
		t.Skip("NetBox doesn't have the plugin Custom Objects")
	}
	c := &customObjectTest{t: t, slug: "tf_test_" + acctest.RandStringFromCharSet(8, acctest.CharSetAlpha)}
	choices := mustAPI(t, http.MethodPost, "extras/custom-field-choice-sets/", map[string]any{"name": c.slug, "extra_choices": [][]string{{"a", "A"}, {"b", "B"}, {"c", "C"}}})
	t.Cleanup(func() {
		_, _, _ = netboxAPI(http.MethodDelete, fmt.Sprintf("extras/custom-field-choice-sets/%v/", choices["id"]), nil)
	})
	created := mustAPI(t, http.MethodPost, customObjectsAPI+"custom-object-types/", map[string]any{"name": c.slug, "slug": c.slug})
	t.Cleanup(func() {
		_, _, _ = netboxAPI(http.MethodDelete, fmt.Sprintf(customObjectsAPI+"custom-object-types/%v/", created["id"]), nil)
	})
	site := map[string]any{"app_label": "dcim", "model": "site"}
	self := map[string]any{"app_label": "custom-objects", "model": c.slug}
	for name, field := range map[string]map[string]any{
		"name":   {"type": "text", "required": true, "primary": true},
		"notes":  {"type": "longtext"},
		"cores":  {"type": "integer"},
		"weight": {"type": "decimal"},
		"active": {"type": "boolean"},
		"day":    {"type": "date"},
		"at":     {"type": "datetime"},
		"docs":   {"type": "url"},
		"data":   {"type": "json"},
		"env":    {"type": "select", "choice_set": choices["id"]},
		"envs":   {"type": "multiselect", "choice_set": choices["id"]},
		"site":   {"type": "object", "app_label": "dcim", "model": "site"},
		"sites":  {"type": "multiobject", "app_label": "dcim", "model": "site"},
		"any":    {"type": "object", "is_polymorphic": true, "related_object_types_input": []any{site, self}},
		"anys":   {"type": "multiobject", "is_polymorphic": true, "related_object_types_input": []any{site, self}},
		"color":  {"type": "color"},
		"mac":    {"type": "mac_address"},
		"points": {"type": "array", "array_element_type": "integer", "array_tuple_size": 2},
		"place":  {"type": "coordinates"},
	} {
		field["custom_object_type"], field["name"] = created["id"], name
		mustAPI(t, http.MethodPost, customObjectsAPI+"custom-object-type-fields/", field)
	}
	return c
}

func (c *customObjectTest) sites() string {
	cleanup := testutil.NewCleanupResource(c.t)
	var config strings.Builder
	for _, name := range []string{"z", "a"} {
		slug := strings.ReplaceAll(c.slug, "_", "-") + "-" + name
		cleanup.RegisterObjectCleanup("dcim/sites/", "slug", slug)
		fmt.Fprintf(&config, "resource \"netbox_site\" %q {\n  name = %q\n  slug = %q\n}\n\n", name, slug, slug)
	}
	return config.String()
}

func (c *customObjectTest) object(fields string) string {
	return fmt.Sprintf("resource \"netbox_custom_object\" \"test\" {\n  type   = %q\n  fields = {\n%s\n  }\n}\n", c.slug, fields)
}

func (c *customObjectTest) save(s *terraform.State) error {
	return saveAPIPath(customObjectAddress, customObjectsAPI+c.slug+"/", &c.path)(s)
}

// has checks fields in NetBox, as JSON.
func (c *customObjectTest) has(want map[string]string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		_, got, err := netboxAPI(http.MethodGet, c.path, nil)
		if err != nil {
			return err
		}
		for name, value := range want {
			if data, _ := json.Marshal(got[name]); string(data) != value {
				return fmt.Errorf("NetBox has %s = %s, want %s", name, data, value)
			}
		}
		return nil
	}
}

func (c *customObjectTest) patch(body map[string]any) func() {
	return func() { mustAPI(c.t, http.MethodPatch, c.path, body) }
}

func runCustomObject(t *testing.T, steps ...resource.TestStep) {
	t.Helper()
	resource.Test(t, resource.TestCase{ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories, Steps: steps})
}

// Every value is written in a form that NetBox changes, if there is one.
const customObjectFields = `
    name            = "web"
    notes           = <<-EOT
      Two
      lines
    EOT
    cores           = 8
    weight          = 1.50
    active          = false
    day             = "2026-01-02"
    at              = "2026-01-02T03:04:05+08:00"
    docs            = "https://example.com"
    docs_title      = "Runbook"
    data            = { value = "x", label = "y", list = [1, 2.5, null, { a = true }] }
    env             = "a"
    envs            = ["c", "a"]
    site            = netbox_site.z.id
    sites           = [netbox_site.z.id, netbox_site.a.id]
    any             = { object_type = "dcim.site", object_id = netbox_site.z.id }
    anys            = [for s in [netbox_site.z, netbox_site.a] : { object_type = "dcim.site", object_id = s.id }]
    color           = "00ff00"
    mac             = "001a.2b3c.4d5e"
    points          = [[3, 1], [1, 2]]
    place_latitude  = 40.7128
    place_longitude = -74.006`

// The framework checks after each step that another plan is empty.
func TestAccCustomObject_everyField(t *testing.T) {
	t.Parallel()
	c := newCustomObjectTest(t)
	config := c.sites() + c.object(customObjectFields)
	runCustomObject(t,
		resource.TestStep{Config: config, Check: resource.ComposeTestCheckFunc(c.save, c.has(map[string]string{
			"cores": "8", "active": "false", "at": `"2026-01-01T19:04:05Z"`, "docs_title": `"Runbook"`, "points": "[[3,1],[1,2]]", "mac": `"00:1A:2B:3C:4D:5E"`,
		}))},
		resource.TestStep{ResourceName: customObjectAddress, Config: config, ImportState: true, ImportStateKind: resource.ImportBlockWithID, ImportStateIdFunc: func(*terraform.State) (string, error) {
			return c.slug + "/" + lastSegment(c.path), nil
		}},
		resource.TestStep{ResourceName: customObjectAddress, Config: config, ImportState: true, ImportStateKind: resource.ImportBlockWithResourceIdentity},
		// Removed fields are cleared.
		resource.TestStep{Config: c.sites() + c.object(`    name = "web"`), Check: c.has(map[string]string{
			"notes": "null", "cores": "null", "docs_title": `""`, "data": "null", "envs": "null", "site": "null", "sites": "[]", "any": "null", "anys": "[]", "points": "null", "place_latitude": "null",
		})},
		resource.TestStep{Config: config},
	)
}

func TestAccCustomObject_outsideChanges(t *testing.T) {
	t.Parallel()
	c := newCustomObjectTest(t)
	config := c.object("    name  = \"web\"\n    cores = 8\n    envs  = [\"a\", \"b\"]")
	runCustomObject(t,
		resource.TestStep{Config: config, Check: c.save},
		// Not configured, so not managed.
		resource.TestStep{PreConfig: c.patch(map[string]any{"weight": 3, "envs": []string{"b", "a"}}), Config: config, ConfigPlanChecks: expectAction(customObjectAddress, plancheck.ResourceActionNoop)},
		resource.TestStep{PreConfig: c.patch(map[string]any{"cores": 9}), Config: config, ConfigPlanChecks: expectAction(customObjectAddress, plancheck.ResourceActionUpdate),
			Check: c.has(map[string]string{"cores": "8", "weight": "3"})},
		resource.TestStep{PreConfig: func() { mustAPI(t, http.MethodDelete, c.path, nil) }, Config: config, ConfigPlanChecks: expectAction(customObjectAddress, plancheck.ResourceActionCreate)},
	)
}

func TestAccCustomObject_tagsAndReferences(t *testing.T) {
	t.Parallel()
	c := newCustomObjectTest(t)
	testutil.NewCleanupResource(t).RegisterObjectCleanup("extras/tags/", "slug", c.slug)
	config := fmt.Sprintf(`
resource "netbox_tag" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_custom_object" "parent" {
  type   = %[1]q
  fields = { name = "parent" }
}

resource "netbox_custom_object" "test" {
  type = %[1]q
  fields = {
    name = "child"
    any  = { object_type = "custom-objects.%[1]s", object_id = netbox_custom_object.parent.id }
  }
  tags = [netbox_tag.test.slug]
}
`, c.slug)
	runCustomObject(t,
		resource.TestStep{Config: config, Check: c.save},
		resource.TestStep{ResourceName: customObjectAddress, Config: config, ImportState: true, ImportStateKind: resource.ImportBlockWithResourceIdentity},
	)
}

func TestAccCustomObject_errors(t *testing.T) {
	t.Parallel()
	c := newCustomObjectTest(t)
	runCustomObject(t,
		resource.TestStep{Config: c.object("    name = \"web\"\n    croes = 8"), ExpectError: regexp.MustCompile(`has no\s+field\s+croes`)},
		resource.TestStep{Config: c.object("    cores = 8"), ExpectError: regexp.MustCompile("This field is required")},
		resource.TestStep{Config: c.object("    name = \"web\"\n    any = 5"), ExpectError: regexp.MustCompile("Field any")},
		resource.TestStep{Config: strings.ReplaceAll(c.object("    name = \"web\""), c.slug, "missing"), ExpectError: regexp.MustCompile("no custom object type")},
		resource.TestStep{Config: "resource \"netbox_custom_object\" \"test\" {\n  type = \"a\"\n  fields = [1]\n}\n", ExpectError: regexp.MustCompile("Invalid fields")},
	)
}

// The type doesn't exist when Terraform plans the object.
func TestAccCustomObject_typeInSameApply(t *testing.T) {
	t.Parallel()
	if !hasCustomObjects(t) {
		t.Skip("NetBox doesn't have the plugin Custom Objects")
	}
	slug := "tf_test_" + acctest.RandStringFromCharSet(8, acctest.CharSetAlpha)
	testutil.NewCleanupResource(t).RegisterObjectCleanup(customObjectsAPI+"custom-object-types/", "slug", slug)
	api := strings.TrimRight(os.Getenv("NETBOX_SERVER_URL"), "/") + "/api/" + customObjectsAPI
	runCustomObject(t, resource.TestStep{Config: fmt.Sprintf(`
resource "terraform_data" "type" {
  provisioner "local-exec" {
    command = <<-EOT
      set -e
      post() { curl -sf -H "Authorization: Token $NETBOX_API_TOKEN" -H "Content-Type: application/json" -d "$2" "%[2]s$1/"; }
      id=$(post custom-object-types '{"name": "%[1]s", "slug": "%[1]s"}' | sed 's/^{"id":\([0-9]*\).*/\1/')
      post custom-object-type-fields "{\"custom_object_type\": $id, \"name\": \"cores\", \"type\": \"integer\"}"
    EOT
  }
}

resource "netbox_custom_object" "test" {
  type       = %[1]q
  fields     = { cores = 8 }
  depends_on = [terraform_data.type]
}
`, slug, api), Check: resource.TestCheckResourceAttr(customObjectAddress, "fields.cores", "8")})
}

func TestAccCustomObject_withoutPlugin(t *testing.T) {
	t.Parallel()
	if hasCustomObjects(t) {
		t.Skip("NetBox has the plugin Custom Objects")
	}
	runCustomObject(t, resource.TestStep{
		Config:      "resource \"netbox_custom_object\" \"test\" {\n  type = \"a\"\n  fields = { a = 1 }\n}\n",
		ExpectError: regexp.MustCompile("NetBox plugin not installed"),
	})
}
