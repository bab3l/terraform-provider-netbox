package resources_acceptance_tests

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	tfconfig "github.com/hashicorp/terraform-plugin-testing/config"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// importTest creates objects, and imports one of them by ID and by identity. An
// import with a configuration fails if it would change the object.
func importTest(t *testing.T, address, config string, kinds ...resource.ImportStateKind) {
	t.Helper()
	steps := []resource.TestStep{{Config: config}}
	for _, kind := range kinds {
		steps = append(steps, resource.TestStep{ResourceName: address, Config: config, ImportState: true, ImportStateKind: kind})
	}
	resource.Test(t, resource.TestCase{ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories, Steps: steps})
}

// importBase has a site, a tag and a cluster without a site.
func importBase(t *testing.T) (name, config string) {
	name = testutil.RandomSlug("tf-test-import-gap")
	cleanup := testutil.NewCleanupResource(t)
	for _, objects := range []string{"dcim/sites/", "extras/tags/", "virtualization/cluster-types/"} {
		cleanup.RegisterObjectCleanup(objects, "name", name)
	}
	cleanup.RegisterObjectCleanup("virtualization/clusters/", "name", name)
	return name, fmt.Sprintf(`
resource "netbox_site" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_tag" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_cluster_type" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_cluster" "test" {
  name = %[1]q
  type = netbox_cluster_type.test.id
}
`, name)
}

func TestAccImport_virtualMachineSite(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()
	for name, tt := range map[string]struct{ cluster, attributes string }{
		"without a cluster":             {"", "  site = netbox_site.test.id\n"},
		"in a cluster without a site":   {"", "  site = netbox_site.test.id\n  cluster = netbox_cluster.test.id\n"},
		"from the cluster":              {"site", "  cluster = netbox_cluster.scoped.id\n"},
		"from the location of the same": {"location", "  cluster = netbox_cluster.scoped.id\n"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			objectName, config := importBase(t)
			cleanup := testutil.NewCleanupResource(t)
			cleanup.RegisterObjectCleanup("virtualization/clusters/", "name", objectName+"-scoped")
			cleanup.RegisterObjectCleanup("dcim/locations/", "name", objectName)
			if tt.cluster == "location" {
				config += fmt.Sprintf("\nresource \"netbox_location\" \"test\" {\n  name = %[1]q\n  slug = %[1]q\n  site = netbox_site.test.id\n}\n", objectName)
			}
			if tt.cluster != "" {
				config += fmt.Sprintf("\nresource \"netbox_cluster\" \"scoped\" {\n  name = \"%s-scoped\"\n  type = netbox_cluster_type.test.id\n  scope_type = \"dcim.%s\"\n  scope_id = netbox_%[2]s.test.id\n}\n", objectName, tt.cluster)
			}
			config += fmt.Sprintf("\nresource \"netbox_virtual_machine\" \"test\" {\n  name = %q\n%s  tags = [netbox_tag.test.slug]\n}\n", objectName, tt.attributes)
			importTest(t, "netbox_virtual_machine.test", config, resource.ImportBlockWithID, resource.ImportBlockWithResourceIdentity)
		})
	}
}

func TestAccImport_tunnelTerminationOutsideIP(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()
	name, config := importBase(t)
	testutil.NewCleanupResource(t).RegisterObjectCleanup("vpn/tunnels/", "name", name)
	config += fmt.Sprintf(`
resource "netbox_virtual_machine" "test" {
  name = %[1]q
  site = netbox_site.test.id
}

resource "netbox_vm_interface" "test" {
  name            = "eth0"
  virtual_machine = netbox_virtual_machine.test.id
}

resource "netbox_ip_address" "test" {
  address = %[2]q
}

resource "netbox_tunnel" "test" {
  name          = %[1]q
  status        = "active"
  encapsulation = "gre"
}

resource "netbox_tunnel_termination" "test" {
  tunnel           = netbox_tunnel.test.id
  role             = "peer"
  termination_type = "virtualization.vminterface"
  termination_id   = netbox_vm_interface.test.id
  outside_ip       = netbox_ip_address.test.id
  tags             = [netbox_tag.test.slug]
}
`, name, testutil.RandomIPv4Address())
	importTest(t, "netbox_tunnel_termination.test", config, resource.ImportBlockWithID, resource.ImportBlockWithResourceIdentity)
}

// The tags say which devices get the context.
func TestAccImport_configContextTags(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()
	name, config := importBase(t)
	testutil.NewCleanupResource(t).RegisterObjectCleanup("extras/config-contexts/", "name", name)
	config += fmt.Sprintf("\nresource \"netbox_config_context\" \"test\" {\n  name = %q\n  data = jsonencode({ a = 1 })\n  tags = [netbox_tag.test.slug]\n}\n", name)
	importTest(t, "netbox_config_context.test", config, resource.ImportBlockWithID)
}

// reimport removes an object from the state, and imports it with an import block.
// The argument of the block is formatted with what id returns.
func reimport(address, rest, config, argument string, id func() []any, step resource.TestStep) []resource.TestStep {
	variables := tfconfig.Variables{}
	forget := resource.TestStep{Config: rest + fmt.Sprintf("\nremoved {\n  from = %s\n  lifecycle {\n    destroy = false\n  }\n}\n", address)}
	step.Config = config + fmt.Sprintf("\nvariable \"import_id\" {\n  type = string\n}\n\nimport {\n  to = %s\n  %s\n}\n", address, argument)
	step.ConfigVariables = variables
	step.PreConfig = func() { variables["import_id"] = tfconfig.StringVariable(fmt.Sprint(id()...)) }
	return []resource.TestStep{forget, step}
}

func TestAccImport_tags(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()
	name, base := importBase(t)
	testutil.NewCleanupResource(t).RegisterObjectCleanup("tenancy/tenants/", "name", name)
	const address = "netbox_tenant.test"
	config := func(more string) string {
		return base + fmt.Sprintf("\nresource \"netbox_tenant\" \"test\" {\n  name = %[1]q\n  slug = %[1]q\n%[2]s  depends_on = [netbox_tag.test]\n}\n", name, more)
	}
	tagged := config("  tags = [netbox_tag.test.slug]\n")
	var path string
	steps := []resource.TestStep{
		{Config: tagged, Check: saveAPIPath(address, "tenancy/tenants/", &path)},
		{ResourceName: address, Config: tagged, ImportState: true, ImportStateKind: resource.ImportBlockWithID},
		{ResourceName: address, Config: tagged, ImportState: true, ImportStateKind: resource.ImportBlockWithResourceIdentity},
		{ResourceName: address, ImportState: true, ImportStateVerify: true},
	}
	// Tags that aren't configured stay in NetBox.
	steps = append(steps, reimport(address, base, config("  description = \"changed\"\n"), "id = var.import_id", func() []any { return []any{lastSegment(path)} }, resource.TestStep{
		Check: resource.ComposeTestCheckFunc(
			resource.TestCheckNoResourceAttr(address, "tags.#"),
			func(*terraform.State) error {
				_, got, err := netboxAPI(http.MethodGet, path, nil)
				if tags, _ := got["tags"].([]any); err != nil || len(tags) != 1 || got["description"] != "changed" {
					return fmt.Errorf("NetBox has tags %v and description %v (%w)", got["tags"], got["description"], err)
				}
				return nil
			},
		),
	})...)
	resource.Test(t, resource.TestCase{ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories, Steps: steps})
}

func lastSegment(path string) string {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	return parts[len(parts)-1]
}

func TestAccRequiredByNetBox(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()
	for name, tt := range map[string]struct{ config, want string }{
		"contact_assignment": {"resource \"netbox_contact_assignment\" \"test\" {\n  object_type = \"dcim.site\"\n  object_id = \"1\"\n  contact_id = \"1\"\n}\n", "NetBox requires role_id"},
		"journal_entry":      {"resource \"netbox_journal_entry\" \"test\" {\n  assigned_object_type = \"dcim.site\"\n  assigned_object_id = 1\n}\n", "NetBox requires comments"},
		"ike_policy":         {"resource \"netbox_ike_policy\" \"test\" {\n  name = \"test\"\n}\n", "NetBox requires version"},
		"rack_type":          {"resource \"netbox_rack_type\" \"test\" {\n  manufacturer = \"1\"\n  model = \"test\"\n  slug = \"test\"\n}\n", "NetBox requires form_factor"},
		"tunnel_termination": {"resource \"netbox_tunnel_termination\" \"test\" {\n  tunnel = \"1\"\n  termination_type = \"dcim.device\"\n}\n", "NetBox requires role"},
		"empty":              {"resource \"netbox_journal_entry\" \"test\" {\n  assigned_object_type = \"dcim.site\"\n  assigned_object_id = 1\n  comments = \"\"\n}\n", "NetBox requires comments"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{
					{Config: tt.config, PlanOnly: true, ExpectError: regexp.MustCompile(tt.want)},
					// Unused ones are no problem.
					{Config: regexp.MustCompile(`" \{\n`).ReplaceAllString(tt.config, "\" {\n  count = 0\n"), PlanOnly: true},
				},
			})
		})
	}
}

// The identity of an allocated object can include what it was allocated from, as
// the import ID can.
func TestAccImport_availableByIdentity(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()
	const address = "netbox_available_ip_address.test"
	for name, argument := range map[string]string{"ID": "id = var.import_id", "identity": "identity = {\n    id = var.import_id\n  }"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newIPRangeTest(t)
			rest := r.config(r.subnet+".10/24", r.subnet+".20/24", "")
			config := rest + "\nresource \"netbox_available_ip_address\" \"test\" {\n  ip_range_id = netbox_ip_range.test.id\n}\n"
			var path string
			steps := []resource.TestStep{{Config: config, Check: resource.ComposeTestCheckFunc(
				saveAPIPath(ipRangeAddress, "ipam/ip-ranges/", &r.path), saveAPIPath(address, "ipam/ip-addresses/", &path))}}
			steps = append(steps, reimport(address, rest, config, argument, func() []any {
				return []any{"ip_range_id:" + lastSegment(r.path) + ":" + lastSegment(path)}
			}, resource.TestStep{
				ConfigPlanChecks: expectAction(address, plancheck.ResourceActionNoop),
				Check:            resource.TestCheckResourceAttrPair(address, "ip_range_id", ipRangeAddress, "id"),
			})...)
			resource.Test(t, resource.TestCase{ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories, Steps: steps})
		})
	}
}
