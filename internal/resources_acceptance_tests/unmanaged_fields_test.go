package resources_acceptance_tests

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// netboxAPI calls the NetBox API directly, for fields the provider has no
// attribute for. It returns the status code and the decoded object.
func netboxAPI(method, path string, body any) (int, map[string]any, error) {
	var content io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		content = bytes.NewReader(encoded)
	}
	req, err := http.NewRequest(method, strings.TrimSuffix(os.Getenv("NETBOX_SERVER_URL"), "/")+"/api/"+path, content) //nolint:gosec // The URL of the test server.
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Token "+os.Getenv("NETBOX_API_TOKEN"))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req) //nolint:gosec // The URL of the test server.
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, nil, err
	}
	if resp.StatusCode >= 400 {
		return resp.StatusCode, nil, fmt.Errorf("%s %s: %s: %s", method, path, resp.Status, data)
	}
	var object map[string]any
	if len(data) > 0 {
		err = json.Unmarshal(data, &object)
	}
	return resp.StatusCode, object, err
}

// sameFields compares fields of an object from the API with the values they were
// set to. It returns the first field that differs and its current value.
func sameFields(object, want map[string]any) (string, any, bool) {
	for field, value := range want {
		current := object[field]
		if related, ok := current.(map[string]any); ok {
			current = related["id"]
			if choice, ok := related["value"]; ok {
				current = choice
			}
		}
		if id, ok := current.(float64); ok {
			current = int64(id)
		}
		if current != value {
			return field, current, false
		}
	}
	return "", nil, true
}

// createInNetBox creates an object that Terraform doesn't know about, and
// deletes it when the test ends. It returns the object's ID.
func createInNetBox(t *testing.T, path string, body map[string]any) int64 {
	t.Helper()
	_, object, err := netboxAPI(http.MethodPost, path, body)
	if err != nil {
		t.Fatal(err)
	}
	id := int64(object["id"].(float64))
	t.Cleanup(func() {
		if _, _, err := netboxAPI(http.MethodDelete, fmt.Sprintf("%s%d/", path, id), nil); err != nil {
			t.Logf("cleanup: %v", err)
		}
	})
	return id
}

// Updating a resource must not touch what was set outside Terraform and isn't in
// the configuration. NetBox resets some fields to a default when a full update
// (PUT) leaves them out, so these resources have to update with PATCH.
func TestAccUnmanagedFieldsSurviveUpdate(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()

	const device = `
resource "netbox_manufacturer" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_device_type" "test" {
  manufacturer = netbox_manufacturer.test.id
  model        = %[1]q
  slug         = %[1]q
}

resource "netbox_device_role" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_site" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_device" "test" {
  name        = %[1]q
  device_type = netbox_device_type.test.id
  role        = netbox_device_role.test.id
  site        = netbox_site.test.id
`

	tests := map[string]struct {
		address, path string
		// config is formatted with a name and a description.
		config string
		// set returns the fields to set outside Terraform.
		set func(t *testing.T, name string) map[string]any
	}{
		"platform config template": {
			address: "netbox_platform.test", path: "dcim/platforms/",
			config: "resource \"netbox_platform\" \"test\" {\n  name = %[1]q\n  slug = %[1]q\n  description = %[2]q\n}\n",
			set: func(t *testing.T, name string) map[string]any {
				return map[string]any{"config_template": createInNetBox(t, "extras/config-templates/", map[string]any{"name": name, "template_code": "x"})}
			},
		},
		"journal entry author": {
			address: "netbox_journal_entry.test", path: "extras/journal-entries/",
			config: "resource \"netbox_site\" \"test\" {\n  name = %[1]q\n  slug = %[1]q\n}\n\nresource \"netbox_journal_entry\" \"test\" {\n  assigned_object_type = \"dcim.site\"\n  assigned_object_id = netbox_site.test.id\n  comments = %[2]q\n}\n",
			set: func(t *testing.T, name string) map[string]any {
				return map[string]any{"created_by": createInNetBox(t, "users/users/", map[string]any{"username": name, "password": "Unused-" + name + "-1A"})}
			},
		},
		"device virtual chassis": {
			address: "netbox_device.test", path: "dcim/devices/",
			config: device + "  vc_position = 1\n  description = %[2]q\n}\n",
			set: func(t *testing.T, name string) map[string]any {
				return map[string]any{"virtual_chassis": createInNetBox(t, "dcim/virtual-chassis/", map[string]any{"name": name})}
			},
		},
		"module bay module": {
			address: "netbox_module_bay.test", path: "dcim/module-bays/",
			config: device + `}

resource "netbox_module_type" "test" {
  manufacturer = netbox_manufacturer.test.id
  model        = %[1]q
}

resource "netbox_module_bay" "parent" {
  device = netbox_device.test.id
  name   = "parent"

  # NetBox corrupts its tree of module bays when they are created concurrently.
  depends_on = [netbox_module_bay.test]
}

resource "netbox_module" "test" {
  device      = netbox_device.test.id
  module_bay  = netbox_module_bay.parent.id
  module_type = netbox_module_type.test.id
  serial      = %[1]q
}

resource "netbox_module_bay" "test" {
  device      = netbox_device.test.id
  name        = "test"
  description = %[2]q
}
`,
			set: func(t *testing.T, name string) map[string]any {
				_, found, err := netboxAPI(http.MethodGet, "dcim/modules/?serial="+name, nil)
				if err != nil {
					t.Fatal(err)
				}
				return map[string]any{"module": int64(found["results"].([]any)[0].(map[string]any)["id"].(float64))}
			},
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			objectName := testutil.RandomSlug("tf-test-unmanaged")
			var object string
			var want map[string]any
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{
					{
						Config: fmt.Sprintf(tt.config, objectName, "before"),
						Check: func(s *terraform.State) error {
							id, err := refStateID(s, tt.address)
							object = fmt.Sprintf("%s%d/", tt.path, id)
							return err
						},
					},
					{
						PreConfig: func() {
							want = tt.set(t, objectName)
							_, got, err := netboxAPI(http.MethodPatch, object, want)
							if err != nil {
								t.Fatal(err)
							}
							if field, current, ok := sameFields(got, want); !ok {
								t.Fatalf("NetBox accepted %s = %v but has %v", field, want[field], current)
							}
						},
						Config: fmt.Sprintf(tt.config, objectName, "after"),
						Check: func(*terraform.State) error {
							_, got, err := netboxAPI(http.MethodGet, object, nil)
							if err != nil {
								return err
							}
							if field, current, ok := sameFields(got, want); !ok {
								return fmt.Errorf("the update changed %s from %v to %v", field, want[field], current)
							}
							return nil
						},
					},
				},
			})
		})
	}
}

// Removing vc_position from the configuration takes a device out of its virtual
// chassis, because a member must have a position.
func TestAccDeviceResource_removeVCPosition(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()

	name := testutil.RandomSlug("tf-test-unmanaged-vc")
	config := func(position string) string {
		return fmt.Sprintf(`
resource "netbox_manufacturer" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_device_type" "test" {
  manufacturer = netbox_manufacturer.test.id
  model        = %[1]q
  slug         = %[1]q
}

resource "netbox_device_role" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_site" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_device" "test" {
  name        = %[1]q
  device_type = netbox_device_type.test.id
  role        = netbox_device_role.test.id
  site        = netbox_site.test.id
  %[2]s
}
`, name, position)
	}
	var object string
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config("vc_position = 1"),
				Check: func(s *terraform.State) error {
					id, err := refStateID(s, "netbox_device.test")
					object = fmt.Sprintf("dcim/devices/%d/", id)
					return err
				},
			},
			{
				PreConfig: func() {
					chassis := createInNetBox(t, "dcim/virtual-chassis/", map[string]any{"name": name})
					if _, _, err := netboxAPI(http.MethodPatch, object, map[string]any{"virtual_chassis": chassis}); err != nil {
						t.Fatal(err)
					}
				},
				Config: config(""),
				Check: func(*terraform.State) error {
					_, got, err := netboxAPI(http.MethodGet, object, nil)
					if err != nil {
						return err
					}
					if got["virtual_chassis"] != nil || got["vc_position"] != nil {
						return fmt.Errorf("the device is still in virtual chassis %v at position %v", got["virtual_chassis"], got["vc_position"])
					}
					return nil
				},
			},
		},
	})
}
