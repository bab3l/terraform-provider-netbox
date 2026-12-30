package resources_acceptance_tests

import (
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
	typeAddress       = "netbox_custom_object_type.test"
	fieldAddress      = "netbox_custom_object_type_field.test"
	constraintAddress = "netbox_custom_object_type_constraint.test"

	typesAPI       = customObjectsAPI + "custom-object-types/"
	fieldsAPI      = customObjectsAPI + "custom-object-type-fields/"
	constraintsAPI = customObjectsAPI + "custom-object-type-constraints/"
)

// newTypeName returns the name and slug for a type that the test creates.
func newTypeName(t *testing.T) string {
	t.Helper()
	if !hasCustomObjects(t) {
		t.Skip("NetBox doesn't have the plugin Custom Objects")
	}
	name := "tf_test_" + acctest.RandStringFromCharSet(8, acctest.CharSetAlpha)
	testutil.NewCleanupResource(t).RegisterObjectCleanup(typesAPI, "name", name)
	return name
}

func typeConfig(name, attributes string) string {
	return fmt.Sprintf("resource \"netbox_custom_object_type\" \"test\" {\n  name = %q\n  slug = %q\n%s\n}\n\n", name, strings.ReplaceAll(name, "_", "-"), attributes)
}

func fieldConfig(label, name, kind, attributes string) string {
	return fmt.Sprintf("resource \"netbox_custom_object_type_field\" %q {\n  custom_object_type = netbox_custom_object_type.test.id\n  name = %q\n  type = %q\n%s\n}\n\n", label, name, kind, attributes)
}

func constraintConfig(attributes string) string {
	return "resource \"netbox_custom_object_type_constraint\" \"test\" {\n  custom_object_type = netbox_custom_object_type.test.id\n  name = \"rule\"\n" + attributes + "\n}\n\n"
}

func importByID(address, config string) resource.TestStep {
	return resource.TestStep{ResourceName: address, Config: config, ImportState: true, ImportStateKind: resource.ImportBlockWithID}
}

func importByIdentity(address, config string) resource.TestStep {
	return resource.TestStep{ResourceName: address, Config: config, ImportState: true, ImportStateKind: resource.ImportBlockWithResourceIdentity}
}

func planned(config, address string, action plancheck.ResourceActionType, checks ...resource.TestCheckFunc) resource.TestStep {
	step := resource.TestStep{Config: config, ConfigPlanChecks: expectAction(address, action)}
	if len(checks) > 0 {
		step.Check = resource.ComposeTestCheckFunc(checks...)
	}
	return step
}

func TestAccCustomObjectType_full(t *testing.T) {
	t.Parallel()
	name := newTypeName(t)
	testutil.NewCleanupResource(t).RegisterObjectCleanup("extras/tags/", "slug", name)
	tag := fmt.Sprintf("resource \"netbox_tag\" \"test\" {\n  name = %[1]q\n  slug = %[1]q\n}\n\n", name)
	full := tag + typeConfig(name, `
  verbose_name        = "Scope"
  verbose_name_plural = "Scopes"
  description         = "DHCP scopes"
  version             = "1.2.0"
  group_name          = "DHCP"
  display_expression  = "{{ id }}!"
  tags                = [netbox_tag.test.slug]`)
	minimal := tag + typeConfig(name, "")
	path := ""
	outside := func(body map[string]any) func() {
		return func() { mustAPI(t, http.MethodPatch, path, body) }
	}
	runCustomObject(t,
		resource.TestStep{Config: full, Check: resource.ComposeTestCheckFunc(
			saveAPIPath(typeAddress, typesAPI, &path),
			resource.TestMatchResourceAttr(typeAddress, "object_type", regexp.MustCompile(`^netbox_custom_objects\.table\d+model$`)),
			resource.TestCheckResourceAttr(typeAddress, "tags.#", "1"),
		)},
		importByID(typeAddress, full),
		importByIdentity(typeAddress, full),
		// Removed attributes are cleared.
		planned(minimal, typeAddress, plancheck.ResourceActionUpdate, func(*terraform.State) error {
			got := mustAPI(t, http.MethodGet, path, nil)
			for _, attribute := range []string{"verbose_name", "verbose_name_plural", "description", "version", "group_name", "display_expression"} {
				if got[attribute] != "" {
					return fmt.Errorf("NetBox still has %s = %v", attribute, got[attribute])
				}
			}
			return nil
		}),
		resource.TestStep{PreConfig: outside(map[string]any{"description": "x"}), Config: minimal, ConfigPlanChecks: expectAction(typeAddress, plancheck.ResourceActionUpdate)},
		planned(tag+typeConfig(name, "  config_context_enabled = true"), typeAddress, plancheck.ResourceActionDestroyBeforeCreate, saveAPIPath(typeAddress, typesAPI, &path)),
		resource.TestStep{PreConfig: func() { mustAPI(t, http.MethodDelete, path, nil) }, Config: minimal, ConfigPlanChecks: expectAction(typeAddress, plancheck.ResourceActionCreate)},
	)
}

// A type or field with data is only destroyed with force_destroy.
func TestAccCustomObjectType_forceDestroy(t *testing.T) {
	t.Parallel()
	name := newTypeName(t)
	const force = "  force_destroy = true"
	field := fieldConfig("test", "cores", "integer", "")
	list := "plugins/custom-objects/" + strings.ReplaceAll(name, "_", "-") + "/"
	runCustomObject(t,
		resource.TestStep{Config: typeConfig(name, "") + field},
		// This object isn't in the configuration.
		resource.TestStep{
			PreConfig: func() { mustAPI(t, http.MethodPost, list, map[string]any{"cores": 8}) },
			Config:    typeConfig(name, "  config_context_enabled = true") + field, ExpectError: regexp.MustCompile(`would delete its\s+values`),
		},
		resource.TestStep{Config: typeConfig(name, "") + fieldConfig("test", "cores", "url", ""), ExpectError: regexp.MustCompile(`would delete its\s+values`)},
		resource.TestStep{Config: typeConfig(name, ""), ExpectError: regexp.MustCompile(`would delete its\s+values`)},
		resource.TestStep{Config: typeConfig(name, "") + fieldConfig("test", "cores", "integer", force)},
		planned(typeConfig(name, "")+fieldConfig("test", "cores", "url", force), fieldAddress, plancheck.ResourceActionDestroyBeforeCreate),
		// The object has no value anymore, but it still exists.
		resource.TestStep{Config: typeConfig(name, "  config_context_enabled = true"), ExpectError: regexp.MustCompile("has 1 objects")},
		resource.TestStep{Config: typeConfig(name, force)},
		planned(typeConfig(name, force+"\n  config_context_enabled = true"), typeAddress, plancheck.ResourceActionDestroyBeforeCreate),
	)
}

// NetBox deletes the fields of other types that refer to a type.
func TestAccCustomObjectType_referredTo(t *testing.T) {
	t.Parallel()
	name, other := newTypeName(t), newTypeName(t)
	refer := func() {
		types := mustAPI(t, http.MethodGet, typesAPI+"?slug="+strings.ReplaceAll(name, "_", "-"), nil)["results"].([]any)
		created := mustAPI(t, http.MethodPost, typesAPI, map[string]any{"name": other, "slug": other})
		target := strings.Split(types[0].(map[string]any)["object_type_name"].(string), ".")
		mustAPI(t, http.MethodPost, fieldsAPI, map[string]any{"custom_object_type": created["id"], "name": "ref", "type": "object", "app_label": target[0], "model": target[1]})
	}
	runCustomObject(t,
		resource.TestStep{Config: typeConfig(name, "")},
		resource.TestStep{PreConfig: refer, Config: typeConfig(name, ""), Destroy: true, ExpectError: regexp.MustCompile(`refer\s+to\s+this\s+one`)},
		resource.TestStep{Config: typeConfig(name, "  force_destroy = true")},
	)
}

// A conversion that can change values needs force_destroy. Objects keep their
// identity if another type gets the slug of theirs.
func TestAccCustomObject_conversionAndReusedSlug(t *testing.T) {
	t.Parallel()
	name := newTypeName(t)
	slug := strings.ReplaceAll(name, "_", "-")
	other := newTypeName(t)
	config := func(kind, attributes, value string) string {
		return typeConfig(name, "") + fieldConfig("test", "a", kind, attributes+"\n  comments = <<-EOT\n    Notes\n  EOT") + fmt.Sprintf("resource \"netbox_custom_object\" \"test\" {\n  type = netbox_custom_object_type.test.slug\n  fields = { a = %s }\n  depends_on = [netbox_custom_object_type_field.test]\n}\n", value)
	}
	path := ""
	has := func(want string) resource.TestCheckFunc {
		return func(s *terraform.State) error {
			if got := mustAPI(t, http.MethodGet, customObjectsAPI+slug+"/"+s.RootModule().Resources[customObjectAddress].Primary.ID+"/", nil)["a"]; fmt.Sprint(got) != want {
				return fmt.Errorf("NetBox has %v, want %s", got, want)
			}
			return nil
		}
	}
	runCustomObject(t,
		resource.TestStep{Config: config("decimal", "", "1.75"), Check: resource.ComposeTestCheckFunc(saveAPIPath(typeAddress, typesAPI, &path), has("1.75"))},
		resource.TestStep{Config: config("integer", "", "2"), ExpectError: regexp.MustCompile(`could\s+change\s+its\s+values`)},
		planned(config("integer", "  force_destroy = true", "2"), fieldAddress, plancheck.ResourceActionUpdate, has("2")),
		planned(config("text", "", "2.5"), fieldAddress, plancheck.ResourceActionUpdate, has("2.5")),
		// Another type gets the slug, and has an object with the same ID.
		resource.TestStep{PreConfig: func() {
			mustAPI(t, http.MethodPatch, path, map[string]any{"slug": slug + "-old"})
			created := mustAPI(t, http.MethodPost, typesAPI, map[string]any{"name": other, "slug": slug})
			mustAPI(t, http.MethodPost, fieldsAPI, map[string]any{"custom_object_type": created["id"], "name": "a", "type": "text"})
			mustAPI(t, http.MethodPost, customObjectsAPI+slug+"/", map[string]any{"a": "other"})
		}, Config: strings.Replace(config("text", "", "2.5"), "netbox_custom_object_type.test.slug", "netbox_custom_object_type.test.id", 1), ExpectError: regexp.MustCompile("slug")},
		resource.TestStep{Config: strings.ReplaceAll(config("text", "", "2.5"), fmt.Sprintf("%q", slug), fmt.Sprintf("%q", slug+"-old")), ConfigPlanChecks: expectAction(customObjectAddress, plancheck.ResourceActionNoop)},
	)
	if got := mustAPI(t, http.MethodGet, customObjectsAPI+slug+"/", nil)["count"]; fmt.Sprint(got) != "1" {
		t.Errorf("the other type has %v objects, want 1", got)
	}
}

// Changing the slug of a type must not replace its objects.
func TestAccCustomObjectType_renamed(t *testing.T) {
	t.Parallel()
	name := newTypeName(t)
	slug := strings.ReplaceAll(name, "_", "-")
	config := func(slug, reference string) string {
		return fmt.Sprintf(`
resource "netbox_custom_object_type" "test" {
  name = %q
  slug = %q
}
`, name, slug) + fieldConfig("test", "cores", "integer", "") + fmt.Sprintf(`
resource "netbox_custom_object" "test" {
  type       = %s
  fields     = { cores = 8 }
  depends_on = [netbox_custom_object_type_field.test]
}
`, reference)
	}
	other := slug + "-other"
	testutil.NewCleanupResource(t).RegisterObjectCleanup(typesAPI, "name", name+"_other")
	quoted := func(text string) string { return fmt.Sprintf("%q", text) }
	otherType := func(name string) string {
		return fmt.Sprintf("resource \"netbox_custom_object_type\" \"other\" {\n  name = \"%s_other\"\n  slug = %q\n}\n", name, other)
	}
	byID, bySlug := "netbox_custom_object_type.test.id", "netbox_custom_object_type.test.slug"
	path := ""
	rename := func(slug string) func() {
		return func() { mustAPI(t, http.MethodPatch, path, map[string]any{"slug": slug}) }
	}
	runCustomObject(t,
		resource.TestStep{Config: config(slug, byID), Check: saveAPIPath(typeAddress, typesAPI, &path)},
		planned(config(slug+"-2", byID), customObjectAddress, plancheck.ResourceActionNoop),
		planned(config(slug+"-2", bySlug), customObjectAddress, plancheck.ResourceActionNoop),
		// An existing object must not be deleted for a type that doesn't exist (yet).
		resource.TestStep{Config: config(slug+"-2", quoted("missing")), ExpectError: regexp.MustCompile(`can't\s+move\s+to\s+it`)},
		resource.TestStep{Config: config(slug+"-3", bySlug), ExpectError: regexp.MustCompile(`can't\s+move\s+to\s+it`)},
		// Another type is another object. After this, the state has the slug.
		planned(config(slug+"-2", "netbox_custom_object_type.test.slug")+otherType(name), customObjectAddress, plancheck.ResourceActionNoop),
		resource.TestStep{Config: strings.Replace(config(slug+"-2", quoted(other)), "cores = 8", "", 1) + otherType(name), ConfigPlanChecks: expectAction(customObjectAddress, plancheck.ResourceActionDestroyBeforeCreate)},
		planned(config(slug+"-2", bySlug)+otherType(name), customObjectAddress, plancheck.ResourceActionDestroyBeforeCreate),
		// Renamed in NetBox and in the configuration.
		resource.TestStep{PreConfig: rename(slug + "-3"), Config: config(slug+"-3", bySlug), ConfigPlanChecks: expectAction(customObjectAddress, plancheck.ResourceActionNoop)},
		// Renamed in NetBox and removed from the configuration.
		resource.TestStep{PreConfig: rename(slug + "-5"), Config: strings.Split(config(slug+"-5", bySlug), "resource \"netbox_custom_object\" ")[0], ConfigPlanChecks: expectAction(customObjectAddress, plancheck.ResourceActionDestroy)},
		resource.TestStep{Config: config(slug+"-3", byID)},
		// Renamed in NetBox only, which the apply takes back.
		planned(config(slug+"-3", byID), customObjectAddress, plancheck.ResourceActionNoop),
		resource.TestStep{PreConfig: rename(slug + "-4"), Config: config(slug+"-3", byID), ConfigPlanChecks: expectAction(customObjectAddress, plancheck.ResourceActionNoop)},
	)
}

// Every kind of field with every attribute that it can have.
func allFieldsConfig(name string) (config string, labels []string) {
	common := `
  label             = "Label"
  description       = "Description"
  group_name        = "Group"
  comments          = "Notes"
  weight            = 50
  ui_visible        = "if-set"
  ui_editable       = "no"
  is_cloneable      = true
  deprecated        = true
  deprecated_since  = "1.0.0"
  scheduled_removal = "2.0.0"
`
	var fields strings.Builder
	add := func(name, kind, attributes string) {
		labels = append(labels, name)
		fields.WriteString(fieldConfig(name, name, kind, attributes))
	}
	add("name", "text", common+"  required = true\n  primary = true\n  search_weight = 100\n  filter_logic = \"exact\"\n  validation_regex = \"^[a-z]+$\"\n  default = \"web\"")
	add("notes", "longtext", `  default = "none"`)
	add("cores", "integer", "  validation_minimum = 1\n  validation_maximum = 64\n  default = 2")
	add("weight", "decimal", "  default = 1.50")
	add("active", "boolean", "  default = false\n  context = true")
	add("day", "date", `  default = "2026-01-02"`)
	add("at", "datetime", `  default = "2026-01-02T03:04:05Z"`)
	add("docs", "url", `  unique = true`)
	add("data", "json", `  default = { a = [1, 2.5, null], b = { c = true } }`)
	add("env", "select", "  choice_set = netbox_custom_field_choice_set.test.id\n  default = \"a\"")
	add("envs", "multiselect", "  choice_set = netbox_custom_field_choice_set.test.id\n  default = [\"b\", \"a\"]")
	add("site", "object", "  related_object_type = \"dcim.site\"\n  related_name = \"scopes\"\n  on_delete_behavior = \"protect\"\n  related_object_filter = { status = [\"active\"] }")
	add("place_site", "object", "  related_object_type = \"dcim.site\"\n  default = netbox_site.test.id")
	add("sites", "multiobject", "  default = [netbox_site.test.id]\n"+`  related_object_type = "dcim.site"`)
	add("parent", "object", "  related_object_type = netbox_custom_object_type.test.object_type\n  on_delete_behavior = \"cascade\"")
	add("sibling", "object", `  related_object_type = "custom-objects.${netbox_custom_object_type.test.slug}"`)
	add("target", "object", `  related_object_types = ["dcim.site", "dcim.rack", netbox_custom_object_type.test.object_type]`)
	add("targets", "multiobject", `  related_object_types = ["dcim.site", "custom-objects.${netbox_custom_object_type.test.slug}"]`)
	add("color", "color", `  default = "00ff00"`)
	add("mac", "mac_address", "")
	add("points", "array", "  array_element_type = \"integer\"\n  array_tuple_size = 2\n  array_min_length = 1\n  array_max_length = 4")
	add("place", "coordinates", "")
	choices := fmt.Sprintf(`
resource "netbox_custom_field_choice_set" "test" {
  name = %q
  extra_choices = [
    { value = "a", label = "A" },
    { value = "b", label = "B" },
  ]
}

`, name)
	choices += fmt.Sprintf("resource \"netbox_site\" \"test\" {\n  name = %[1]q\n  slug = %[1]q\n}\n\n", strings.ReplaceAll(name, "_", "-"))
	return choices + typeConfig(name, "") + fields.String(), labels
}

// Everything is created in one apply, with an object that uses it.
func TestAccCustomObjectTypeField_everyKind(t *testing.T) {
	t.Parallel()
	name := newTypeName(t)
	testutil.NewCleanupResource(t).RegisterObjectCleanup("extras/custom-field-choice-sets/", "name", name)
	testutil.NewCleanupResource(t).RegisterObjectCleanup("dcim/sites/", "slug", strings.ReplaceAll(name, "_", "-"))
	config, labels := allFieldsConfig(name)
	dependencies := make([]string, len(labels))
	steps := []resource.TestStep{{}}
	for i, label := range labels {
		dependencies[i] = "netbox_custom_object_type_field." + label
	}
	config += fmt.Sprintf(`
resource "netbox_custom_object" "test" {
  type       = netbox_custom_object_type.test.id
  fields     = { name = "db", cores = 8, points = [[1, 2]], place_latitude = 1.5, place_longitude = 2 }
  depends_on = [%s]
}
`, strings.Join(dependencies, ", "))
	steps[0] = resource.TestStep{Config: config, Check: resource.ComposeTestCheckFunc(
		resource.TestCheckResourceAttr("netbox_custom_object_type_field.place", "search_weight", "0"),
		resource.TestCheckResourceAttr("netbox_custom_object_type_field.mac", "search_weight", "500"),
		resource.TestCheckResourceAttr(customObjectAddress, "fields.cores", "8"),
	)}
	for _, address := range dependencies {
		steps = append(steps, importByID(address, config))
	}
	runCustomObject(t, append(steps, importByIdentity(dependencies[0], config))...)
}

func TestAccCustomObjectTypeField_changes(t *testing.T) {
	t.Parallel()
	name := newTypeName(t)
	config := func(name_, kind, attributes string) string {
		return typeConfig(name, "") + fieldConfig("test", name_, kind, attributes+"\n  force_destroy = true") + "resource \"netbox_custom_object\" \"test\" {\n  type = netbox_custom_object_type.test.id\n  fields = {}\n  depends_on = [netbox_custom_object_type_field.test]\n}\n"
	}
	path := ""
	saved := func(want map[string]string) resource.TestCheckFunc {
		return func(*terraform.State) error {
			got := mustAPI(t, http.MethodGet, path, nil)
			for attribute, value := range want {
				if text := fmt.Sprint(got[attribute]); text != value {
					return fmt.Errorf("NetBox has %s = %s, want %s", attribute, text, value)
				}
			}
			return nil
		}
	}
	const related = "  related_object_type = \"dcim.site\""
	runCustomObject(t,
		resource.TestStep{Config: config("a", "text", "  label = \"A\"\n  default = \"x\"\n  validation_regex = \"x\"\n  group_name = \"g\"\n  comments = \"c\"\n  weight = 5\n  search_weight = 5"),
			Check: saveAPIPath(fieldAddress, fieldsAPI, &path)},
		// Removed attributes get the default.
		planned(config("a", "text", ""), fieldAddress, plancheck.ResourceActionUpdate,
			saved(map[string]string{"label": "", "default": "<nil>", "validation_regex": "", "group_name": "", "comments": "", "weight": "100", "search_weight": "500"})),
		planned(config("b", "text", ""), fieldAddress, plancheck.ResourceActionUpdate, saved(map[string]string{"name": "b"})),
		planned(config("b", "longtext", ""), fieldAddress, plancheck.ResourceActionUpdate),
		resource.TestStep{PreConfig: func() { mustAPI(t, http.MethodPatch, path, map[string]any{"label": "Z", "required": true}) }, Config: config("b", "longtext", ""), ConfigPlanChecks: expectAction(fieldAddress, plancheck.ResourceActionUpdate)},
		planned(config("b", "text", ""), fieldAddress, plancheck.ResourceActionUpdate),
		planned(config("b", "url", ""), fieldAddress, plancheck.ResourceActionDestroyBeforeCreate),
		planned(config("b", "integer", ""), fieldAddress, plancheck.ResourceActionDestroyBeforeCreate),
		planned(config("b", "decimal", ""), fieldAddress, plancheck.ResourceActionUpdate),
		planned(config("b", "date", ""), fieldAddress, plancheck.ResourceActionDestroyBeforeCreate),
		planned(config("b", "object", related), fieldAddress, plancheck.ResourceActionDestroyBeforeCreate, saveAPIPath(fieldAddress, fieldsAPI, &path)),
		planned(config("b", "object", related+"\n  on_delete_behavior = \"cascade\"\n  related_name = \"r\"\n  related_object_filter = { status = \"active\" }"), fieldAddress, plancheck.ResourceActionUpdate),
		planned(config("c", "object", "  related_object_type = \"dcim.Site\""), fieldAddress, plancheck.ResourceActionUpdate, saved(map[string]string{"related_name": "", "related_object_filter": "<nil>"})),
		planned(config("c", "object", "  related_object_type = \"dcim.rack\""), fieldAddress, plancheck.ResourceActionDestroyBeforeCreate),
		planned(config("c", "object", "  related_object_types = [\"dcim.rack\", \"dcim.site\"]"), fieldAddress, plancheck.ResourceActionDestroyBeforeCreate, saveAPIPath(fieldAddress, fieldsAPI, &path)),
		planned(config("c", "object", "  label = \"C\"\n  related_object_types = [\"dcim.site\", \"dcim.rack\"]"), fieldAddress, plancheck.ResourceActionUpdate),
		// NetBox can't rename a field for several types.
		planned(config("d", "object", "  related_object_types = [\"dcim.site\", \"dcim.rack\"]"), fieldAddress, plancheck.ResourceActionDestroyBeforeCreate),
		planned(config("d", "array", "  array_element_type = \"integer\""), fieldAddress, plancheck.ResourceActionDestroyBeforeCreate),
		planned(config("d", "array", "  array_element_type = \"integer\"\n  array_max_length = 3"), fieldAddress, plancheck.ResourceActionUpdate),
		planned(config("d", "array", "  array_element_type = \"text\""), fieldAddress, plancheck.ResourceActionDestroyBeforeCreate, saveAPIPath(fieldAddress, fieldsAPI, &path)),
		resource.TestStep{PreConfig: func() { mustAPI(t, http.MethodDelete, path, nil) }, Config: config("d", "array", "  array_element_type = \"text\""), ConfigPlanChecks: expectAction(fieldAddress, plancheck.ResourceActionCreate)},
	)
}

func TestAccCustomObjectTypeField_errors(t *testing.T) {
	t.Parallel()
	name := newTypeName(t)
	for kind, tt := range map[string]struct{ attributes, want string }{
		"select":      {"", "requires choice_set"},
		"text":        {"  array_max_length = 3", "can't have\\s+array_max_length"},
		"array":       {"", "requires\\s+array_element_type"},
		"object":      {"", "requires\\s+related_object_type"},
		"multiobject": {"  related_object_type = \"dcim.site\"\n  on_delete_behavior = \"cascade\"", "can't have\\s+on_delete_behavior"},
		"number":      {"", "value must be one of"},
		"json":        {"  validation_minimum = \"x\"", "number"},
	} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			runCustomObject(t, resource.TestStep{Config: typeConfig(name, "") + fieldConfig("test", "a", kind, tt.attributes), PlanOnly: true, ExpectError: regexp.MustCompile(tt.want)})
		})
	}
	other := newTypeName(t)
	runCustomObject(t,
		resource.TestStep{Config: typeConfig(other, "") + fieldConfig("test", "a", "object", "  related_object_type = \"site\""), ExpectError: regexp.MustCompile("not a type of objects")},
		resource.TestStep{Config: typeConfig(other, "") + fieldConfig("test", "a", "object", "  related_object_type = \"dcim.nothing\""), ExpectError: regexp.MustCompile("Could not create custom object type field")},
	)
}

func TestAccCustomObjectTypeConstraint_full(t *testing.T) {
	t.Parallel()
	name := newTypeName(t)
	config := func(aKind, constraint string) string {
		return typeConfig(name, "") + fieldConfig("a", "a", aKind, "") + fieldConfig("b", "b", "integer", "") + fieldConfig("c", "c", "integer", "") + fieldConfig("at", "at", "datetime", "") + constraint
	}
	const a, b, c = "netbox_custom_object_type_field.a.id", "netbox_custom_object_type_field.b.id", "netbox_custom_object_type_field.c.id"
	unique := constraintConfig("  fields = [" + a + ", " + b + "]\n  description = \"d\"\n  nulls_distinct = false\n  case_insensitive = true\n" +
		"  condition = [\n    { field = " + c + ", lookup = \"in\", value = [1, 2] },\n    { field = " + b + ", lookup = \"isnull\", value = false },\n" +
		"    { field = netbox_custom_object_type_field.at.id, lookup = \"gt\", value = \"2026-01-02T03:04:05+08:00\" },\n  ]")
	plain := constraintConfig("  fields = [" + b + ", " + a + "]")
	check := constraintConfig("  type = \"check\"\n  error_message = \"b must be larger\"\n  rule = [{ field = " + b + ", lookup = \"gt\", value = { field = " + c + " } }]")
	path := ""
	object := "resource \"netbox_custom_object\" \"test\" {\n  type = netbox_custom_object_type.test.id\n  fields = { b = 1, c = 2 }\n  depends_on = [netbox_custom_object_type_constraint.test]\n}\n"
	runCustomObject(t,
		resource.TestStep{Config: config("text", unique), Check: resource.TestCheckResourceAttr(constraintAddress, "condition.#", "3")},
		importByID(constraintAddress, config("text", unique)),
		importByIdentity(constraintAddress, config("text", unique)),
		planned(config("text", plain), constraintAddress, plancheck.ResourceActionUpdate, saveAPIPath(constraintAddress, constraintsAPI, &path),
			resource.TestCheckNoResourceAttr(constraintAddress, "condition"), resource.TestCheckResourceAttr(constraintAddress, "nulls_distinct", "true")),
		resource.TestStep{PreConfig: func() { mustAPI(t, http.MethodPatch, path, map[string]any{"description": "x"}) }, Config: config("text", plain), ConfigPlanChecks: expectAction(constraintAddress, plancheck.ResourceActionUpdate)},
		// NetBox deletes the constraint with its field.
		planned(config("url", plain), constraintAddress, plancheck.ResourceActionDestroyBeforeCreate),
		planned(config("url", check), constraintAddress, plancheck.ResourceActionUpdate),
		importByID(constraintAddress, config("url", check)),
		resource.TestStep{Config: config("url", check) + object, ExpectError: regexp.MustCompile("b must be larger")},
		resource.TestStep{Config: config("url", constraintConfig("  type = \"check\"")), ExpectError: regexp.MustCompile("requires rule")},
		resource.TestStep{Config: config("url", constraintConfig("  fields = []\n  rule = []")), ExpectError: regexp.MustCompile(`can't have\s+rule`)},
		resource.TestStep{Config: config("url", constraintConfig("  type = \"check\"\n  rule = [{ field = 1 }]")), ExpectError: regexp.MustCompile("each element must be")},
		// The test destroys the last configuration.
		resource.TestStep{Config: config("url", check)},
	)
}

func TestAccCustomObject_ownerAndContext(t *testing.T) {
	t.Parallel()
	name := newTypeName(t)
	testutil.NewCleanupResource(t).RegisterObjectCleanup("users/owners/", "name", name)
	config := func(contextEnabled bool, attributes string) string {
		return typeConfig(name, fmt.Sprintf("  force_destroy = true\n  config_context_enabled = %t", contextEnabled)) + fieldConfig("test", "a", "text", "  force_destroy = true") + fmt.Sprintf(`
resource "netbox_owner" "test" {
  name = %q
}

resource "netbox_custom_object" "test" {
  type       = netbox_custom_object_type.test.id
  fields     = { a = "b" }
  depends_on = [netbox_custom_object_type_field.test, netbox_owner.test]
%s
}
`, name, attributes)
	}
	full := config(true, "  owner = netbox_owner.test.name\n  local_context_data = jsonencode({ b = [1, 2], a = { c = null } })")
	id := func(s *terraform.State) (string, error) {
		return strings.ReplaceAll(name, "_", "-") + "/" + s.RootModule().Resources[customObjectAddress].Primary.ID, nil
	}
	runCustomObject(t,
		resource.TestStep{Config: full},
		planned(strings.Replace(full, "test.name\n", "test.id\n", 1), customObjectAddress, plancheck.ResourceActionUpdate),
		resource.TestStep{Config: strings.Replace(full, "jsonencode({ b = [1, 2], a = { c = null } })", "\"{ \\\"b\\\": [1, 2], \\\"a\\\": {\\\"c\\\": null}}\"", 1), ConfigPlanChecks: expectAction(customObjectAddress, plancheck.ResourceActionUpdate)},
		resource.TestStep{ResourceName: customObjectAddress, ImportState: true, ImportStateIdFunc: id, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"owner", "type", "local_context_data"}},
		resource.TestStep{Config: config(true, ""), Check: resource.ComposeTestCheckFunc(
			resource.TestCheckNoResourceAttr(customObjectAddress, "owner"), resource.TestCheckNoResourceAttr(customObjectAddress, "local_context_data"),
			func(s *terraform.State) error {
				path, _ := id(s)
				if got := mustAPI(t, http.MethodGet, customObjectsAPI+path+"/", nil); got["owner"] != nil || got["local_context_data"] != nil {
					return fmt.Errorf("NetBox still has owner %v and data %v", got["owner"], got["local_context_data"])
				}
				return nil
			},
		)},
		resource.TestStep{Config: config(true, "  local_context_data = \"[]\""), ExpectError: regexp.MustCompile("must be a JSON object")},
		resource.TestStep{Config: config(false, "  local_context_data = \"{}\""), ExpectError: regexp.MustCompile("Config context not enabled")},
		resource.TestStep{Config: config(true, "")},
	)
}

func TestAccCustomObjectDataSources(t *testing.T) {
	t.Parallel()
	c := newCustomObjectTest(t)
	config := c.sites() + c.object(customObjectFields) + fmt.Sprintf(`
resource "netbox_custom_object" "empty" {
  type   = %[1]q
  fields = { name = "database", cores = 4, any = { object_type = "custom-objects.%[1]s", object_id = netbox_custom_object.test.id } }
}

data "netbox_custom_object_type" "slug" {
  slug = %[1]q
}

data "netbox_custom_object_type" "id" {
  id = data.netbox_custom_object_type.slug.id
}

data "netbox_custom_object_type" "name" {
  name = %[1]q
}

data "netbox_custom_object_type_field" "name" {
  custom_object_type = %[1]q
  name               = "any"
}

data "netbox_custom_object_type_field" "id" {
  id = data.netbox_custom_object_type_field.name.id
}

resource "netbox_custom_object_type_constraint" "test" {
  custom_object_type = data.netbox_custom_object_type.id.id
  name               = "larger"
  type               = "check"
  rule               = [{ field = one([for f in data.netbox_custom_object_type.id.fields : f.id if f.name == "cores"]), lookup = "gt", value = 1 }]
}

data "netbox_custom_object_type_constraint" "name" {
  custom_object_type = data.netbox_custom_object_type.id.id
  name               = netbox_custom_object_type_constraint.test.name
}

data "netbox_custom_object" "full" {
  type = %[1]q
  id   = netbox_custom_object.test.id
}

data "netbox_custom_object" "empty" {
  type = data.netbox_custom_object_type.id.id
  id   = netbox_custom_object.empty.id
}

data "netbox_custom_objects" "all" {
  type       = %[1]q
  depends_on = [netbox_custom_object.test, netbox_custom_object.empty]
}

data "netbox_custom_objects" "filtered" {
  type = %[1]q
  filter {
    name   = "cores__gte"
    values = ["5"]
  }
  filter {
    name   = "any_dcim_site"
    values = [netbox_site.z.id]
  }
  depends_on = [netbox_custom_object.test, netbox_custom_object.empty]
}

data "netbox_custom_object_links" "site" {
  object_type = "dcim.site"
  object_id   = netbox_site.z.id
  depends_on  = [netbox_custom_object.test]
}

data "netbox_custom_object_links" "object" {
  object_type = "custom-objects.%[1]s"
  object_id   = netbox_custom_object.test.id
  depends_on  = [netbox_custom_object.empty]
}

output "all" {
  value = join(",", [for o in data.netbox_custom_objects.all.objects : "${o.display_name}:${o.fields.cores}:${o.fields.notes == null}"])
}

output "links" {
  value = join(",", sort([for l in data.netbox_custom_object_links.site.links : l.field]))
}
`, c.slug)
	filter := func(name string) string {
		return fmt.Sprintf("data \"netbox_custom_objects\" \"test\" {\n  type = %q\n  filter {\n    name = %q\n    values = [\"1\"]\n  }\n}\n", c.slug, name)
	}
	equal := func(address, attribute, value string) resource.TestCheckFunc {
		return resource.TestCheckResourceAttr("data.netbox_custom_object"+address, attribute, value)
	}
	runCustomObject(t,
		resource.TestStep{Config: config, Check: resource.ComposeTestCheckFunc(
			equal("_type.id", "slug", c.slug), equal("_type.name", "slug", c.slug), equal("_type.id", "fields.#", "19"),
			equal("_type_field.id", "name", "any"), equal("_type_field.id", "related_object_types.#", "2"), equal("_type_field.name", "custom_object_type", c.slug),
			equal("_type_constraint.name", "rule.0.lookup", "gt"),
			equal(".full", "display_name", "web"), equal(".full", "fields.env", "a"), equal(".full", "fields.any.object_type", "dcim.site"),
			equal(".empty", "fields.cores", "4"), equal(".empty", "fields.any.object_type", "custom-objects."+c.slug),
			equal("s.all", "ids.#", "2"), equal("s.filtered", "ids.#", "1"),
			resource.TestCheckOutput("all", "web:8:false,database:4:true"), resource.TestCheckOutput("links", "any,anys,site,sites"),
			equal("_links.object", "links.0.display_name", "database"),
		)},
		resource.TestStep{Config: filter("croes"), ExpectError: regexp.MustCompile(`no\s+filter\s+croes`)},
		resource.TestStep{Config: filter("cores__ic"), ExpectError: regexp.MustCompile(`no\s+lookup\s+__ic`)},
		resource.TestStep{Config: filter("active__n"), ExpectError: regexp.MustCompile(`has\s+no\s+lookups`)},
		resource.TestStep{Config: "data \"netbox_custom_object_type\" \"test\" {\n  slug = \"missing\"\n}\n", ExpectError: regexp.MustCompile("Could not find custom object type")},
		resource.TestStep{Config: "data \"netbox_custom_object_type\" \"test\" {}\n", ExpectError: regexp.MustCompile("Invalid Attribute Combination")},
		resource.TestStep{Config: "data \"netbox_custom_object_type_field\" \"test\" {\n  name = \"a\"\n}\n", ExpectError: regexp.MustCompile("Invalid Attribute Combination")},
		// The test destroys the last configuration.
		resource.TestStep{Config: config},
	)
}

// The examples in the documentation work, with other names. The other two use
// for_each with names, which this test framework can't read from the state.
func TestAccCustomObject_examples(t *testing.T) {
	t.Parallel()
	for _, example := range []string{"netbox_custom_object_type", "netbox_custom_object_type_field"} {
		t.Run(example, func(t *testing.T) {
			t.Parallel()
			name := newTypeName(t)
			data, err := os.ReadFile("../../examples/resources/" + example + "/resource.tf") //nolint:gosec // one of the names above
			if err != nil {
				t.Fatal(err)
			}
			slug := strings.ReplaceAll(name, "_", "-")
			runCustomObject(t, resource.TestStep{Config: strings.NewReplacer(`"dhcp_scope"`+"\n", `"`+name+`"`+"\n", `"dhcp-scopes"`, `"`+slug+`"`).Replace(string(data))})
		})
	}
}
