package resources_acceptance_tests

import (
	"fmt"
	"net/http"
	"regexp"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// apiFields compares fields of an object in NetBox. A choice is compared by its
// value.
func apiFields(path *string, want map[string]any) resource.TestCheckFunc {
	return func(*terraform.State) error {
		_, got, err := netboxAPI(http.MethodGet, *path, nil)
		if err != nil {
			return err
		}
		for field, value := range want {
			current := got[field]
			if choice, ok := current.(map[string]any); ok {
				current = choice["value"]
			}
			if fmt.Sprint(current) != fmt.Sprint(value) {
				return fmt.Errorf("NetBox has %s = %v, want %v", field, current, value)
			}
		}
		return nil
	}
}

func saveAPIPath(address, objects string, path *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		id, err := refStateID(s, address)
		*path = fmt.Sprintf("%s%d/", objects, id)
		return err
	}
}

func patchAPI(t *testing.T, path *string, fields map[string]any) func() {
	return func() {
		if _, _, err := netboxAPI(http.MethodPatch, *path, fields); err != nil {
			t.Fatal(err)
		}
	}
}

func rackConfig(name, attributes string) string {
	return fmt.Sprintf("resource \"netbox_site\" \"test\" {\n  name = %[1]q\n  slug = %[1]q\n}\n\nresource \"netbox_rack\" \"test\" {\n  name = %[1]q\n  site = netbox_site.test.id\n%[2]s}\n", name, attributes)
}

// Values that aren't configured used to be reset by any other update.
func TestAccUnconfiguredAttributesAreKept(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()

	for name, tt := range map[string]struct {
		address, objects string
		config           func(name, attributes string) string
		// fields are set outside Terraform.
		fields map[string]any
	}{
		"rack": {
			address: "netbox_rack.test", objects: "dcim/racks/", config: rackConfig,
			fields: map[string]any{
				"form_factor": "4-post-cabinet", "desc_units": true, "u_height": 20, "starting_unit": 2, "width": 23,
				"weight_unit": "kg",
			},
		},
		"service template": {
			address: "netbox_service_template.test", objects: "ipam/service-templates/",
			config: func(name, attributes string) string {
				return fmt.Sprintf("resource \"netbox_service_template\" \"test\" {\n  name = %q\n  ports = [53]\n%s}\n", name, attributes)
			},
			fields: map[string]any{"protocol": "udp"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			objectName := testutil.RandomSlug("tf-test-kept")
			var path string
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{
					{Config: tt.config(objectName, ""), Check: saveAPIPath(tt.address, tt.objects, &path)},
					{
						PreConfig:        patchAPI(t, &path, tt.fields),
						Config:           tt.config(objectName, ""),
						ConfigPlanChecks: expectAction(tt.address, plancheck.ResourceActionNoop),
					},
					{Config: tt.config(objectName, "  description = \"changed\"\n"), Check: apiFields(&path, tt.fields)},
				},
			})
		})
	}
}

func TestAccRackResource_removedAttributes(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()

	const configured = "  form_factor = \"4-post-cabinet\"\n  weight = 5\n  weight_unit = \"kg\"\n  outer_width = 600\n  outer_unit = \"mm\"\n"
	name := testutil.RandomSlug("tf-test-removed")
	var path string
	update := expectAction("netbox_rack.test", plancheck.ResourceActionUpdate)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: rackConfig(name, configured), Check: saveAPIPath("netbox_rack.test", "dcim/racks/", &path)},
			{
				Config: rackConfig(name, ""), ConfigPlanChecks: update,
				Check: apiFields(&path, map[string]any{"form_factor": nil, "weight": nil, "weight_unit": nil, "outer_width": nil, "outer_unit": nil}),
			},
			{Config: rackConfig(name, "  form_factor = \"wall-frame\"\n"), ConfigPlanChecks: update},
			// Without any other change.
			{Config: rackConfig(name, ""), ConfigPlanChecks: update, Check: apiFields(&path, map[string]any{"form_factor": nil})},
		},
	})
}

// v0.2.0 reset these when they were removed together with another change.
func TestAccRackResource_removedUnits(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()

	name := testutil.RandomSlug("tf-test-removed")
	var path string
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: rackConfig(name, "  desc_units = true\n  weight_unit = \"kg\"\n"),
				Check:  saveAPIPath("netbox_rack.test", "dcim/racks/", &path),
			},
			{
				Config: rackConfig(name, "  description = \"changed\"\n"),
				Check:  apiFields(&path, map[string]any{"desc_units": false, "weight_unit": nil}),
			},
		},
	})
}

// The rack type decides the form factor of its racks, so removing the attribute
// from such a rack must not plan to clear it.
func TestAccRackResource_formFactorFromRackType(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()

	name := testutil.RandomSlug("tf-test-removed")
	config := func(attributes string) string {
		return fmt.Sprintf("resource \"netbox_manufacturer\" \"test\" {\n  name = %[1]q\n  slug = %[1]q\n}\n\nresource \"netbox_rack_type\" \"test\" {\n  manufacturer = netbox_manufacturer.test.id\n  model = %[1]q\n  slug = %[1]q\n  form_factor = \"4-post-cabinet\"\n}\n\n", name) +
			rackConfig(name, attributes)
	}
	const rackType = "  rack_type = netbox_rack_type.test.id\n"
	has := resource.TestCheckResourceAttr("netbox_rack.test", "form_factor", "4-post-cabinet")
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config(rackType + "  form_factor = \"4-post-cabinet\"\n"), Check: has},
			{Config: config(rackType), Check: has},
			{Config: config(rackType + "  description = \"changed\"\n"), Check: has},
			// NetBox keeps what it copied when the rack loses its type.
			{Config: config(""), Check: has},
		},
	})
}

func TestAccLocalContextData_notAnObject(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()

	for _, r := range localContextResources {
		for value, message := range map[string]string{"null": `jsonencode\(null\) isn't one`, `["a"]`: `must be a JSON object`} {
			t.Run(r.resourceType+"/"+value, func(t *testing.T) {
				t.Parallel()
				resource.Test(t, resource.TestCase{
					ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
					Steps: []resource.TestStep{{
						Config:   r.with(r.config(testutil.RandomSlug("tf-test-context")), value),
						PlanOnly: true, ExpectError: regexp.MustCompile(message),
					}},
				})
			})
		}
	}
}

// The provider doesn't show a site that isn't configured. It must keep one that
// was set in NetBox, and let NetBox take it from another cluster.
func TestAccVirtualMachineResource_unconfiguredSite(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()

	name := testutil.RandomSlug("tf-test-site")
	config := func(cluster, description string) string {
		return fmt.Sprintf(`
resource "netbox_site" "a" {
  name = "%[1]s-a"
  slug = "%[1]s-a"
}

resource "netbox_site" "b" {
  name = "%[1]s-b"
  slug = "%[1]s-b"
}

resource "netbox_cluster_type" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_cluster" "none" {
  name = "%[1]s-none"
  type = netbox_cluster_type.test.id
}

resource "netbox_cluster" "b" {
  name       = "%[1]s-b"
  type       = netbox_cluster_type.test.id
  scope_type = "dcim.site"
  scope_id   = netbox_site.b.id
}

resource "netbox_virtual_machine" "test" {
  name        = %[1]q
  cluster     = netbox_cluster.%[2]s.id
  description = %[3]q
}
`, name, cluster, description)
	}
	var path string
	var site int64
	hasSite := func(address string) resource.TestCheckFunc {
		return func(s *terraform.State) error {
			want, err := refStateID(s, address)
			if err != nil {
				return err
			}
			_, vm, err := netboxAPI(http.MethodGet, path, nil)
			if err != nil {
				return err
			}
			if got, _ := vm["site"].(map[string]any); got == nil || fmt.Sprint(got["id"]) != fmt.Sprint(want) {
				return fmt.Errorf("the virtual machine has the site %v, want %d", vm["site"], want)
			}
			return resource.TestCheckNoResourceAttr("netbox_virtual_machine.test", "site")(s)
		}
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config("none", "before"),
				Check: func(s *terraform.State) (err error) {
					if site, err = refStateID(s, "netbox_site.a"); err != nil {
						return err
					}
					return saveAPIPath("netbox_virtual_machine.test", "virtualization/virtual-machines/", &path)(s)
				},
			},
			{
				PreConfig: func() { patchAPI(t, &path, map[string]any{"site": site})() },
				Config:    config("none", "after"),
				Check:     hasSite("netbox_site.a"),
			},
			{Config: config("b", "after"), Check: hasSite("netbox_site.b")},
			{Config: config("b", "again"), Check: hasSite("netbox_site.b")},
		},
	})
}
