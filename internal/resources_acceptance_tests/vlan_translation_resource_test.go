package resources_acceptance_tests

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// testTagLine gives an object the tag of the test's configuration.
const testTagLine = "  tags = [netbox_tag.test.slug]\n"

// The API of VLAN translation policies has comments since NetBox 4.5, and the
// API of policies and rules has tags and custom fields since NetBox 4.7.1
// (netbox-community/netbox#23125).
func vlanTranslationHasComments(t *testing.T) bool { return testutil.NetBoxAtLeast(t, 4, 5) }
func vlanTranslationHasTags(t *testing.T) bool     { return testutil.NetBoxAtLeast(t, 4, 7) }

func vlanTranslationCleanup(t *testing.T, name string) {
	t.Helper()
	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterTagCleanup(name)
	cleanup.RegisterVLANTranslationPolicyCleanup(name, name+"-2")
}

func TestAccVLANTranslationPolicyResource_full(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()

	const address = "netbox_vlan_translation_policy.test"
	name := testutil.RandomSlug("tf-test-vtp")
	vlanTranslationCleanup(t, name)

	config := func(policyName, attributes string) string {
		return fmt.Sprintf(`
resource "netbox_tag" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_vlan_translation_policy" "test" {
  name = %[2]q
  %[3]s
}
`, name, policyName, attributes)
	}
	full := "description = \"Customer A\"\n"
	checks := []resource.TestCheckFunc{
		resource.TestCheckResourceAttr(address, "name", name),
		resource.TestCheckResourceAttr(address, "description", "Customer A"),
	}
	if vlanTranslationHasComments(t) {
		full += "  comments = \"Handover\"\n"
		checks = append(checks, resource.TestCheckResourceAttr(address, "comments", "Handover"))
	}
	if vlanTranslationHasTags(t) {
		full += testTagLine
		checks = append(checks, resource.TestCheckTypeSetElemAttr(address, "tags.*", name))
	}

	steps := []resource.TestStep{{Config: config(name, full), Check: resource.ComposeAggregateTestCheckFunc(checks...)}}
	steps = append(steps, importSteps(address, "tags")...)
	steps = append(steps, resource.TestStep{
		Config:           config(name+"-2", "tags = []"),
		ConfigPlanChecks: expectAction(address, plancheck.ResourceActionUpdate),
		Check: resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckResourceAttr(address, "name", name+"-2"),
			resource.TestCheckNoResourceAttr(address, "description"),
			resource.TestCheckNoResourceAttr(address, "comments"),
			resource.TestCheckResourceAttr(address, "tags.#", "0"),
		),
	})
	resource.Test(t, virtualCircuitTestCase(steps...))
}

func TestAccVLANTranslationRuleResource_full(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()

	const address = "netbox_vlan_translation_rule.test"
	name := testutil.RandomSlug("tf-test-vtr")
	vlanTranslationCleanup(t, name)

	config := func(policy string, local, remote int, attributes string) string {
		return fmt.Sprintf(`
resource "netbox_tag" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_vlan_translation_policy" "a" {
  name = %[1]q
}

resource "netbox_vlan_translation_policy" "b" {
  name = "%[1]s-2"
}

resource "netbox_vlan_translation_rule" "test" {
  policy     = netbox_vlan_translation_policy.%[2]s.id
  local_vid  = %[3]d
  remote_vid = %[4]d
  %[5]s
}
`, name, policy, local, remote, attributes)
	}
	full := "description = \"Voice\"\n"
	checks := []resource.TestCheckFunc{
		resource.TestCheckResourceAttrPair(address, "policy", "netbox_vlan_translation_policy.a", "id"),
		resource.TestCheckResourceAttr(address, "local_vid", "1"),
		resource.TestCheckResourceAttr(address, "remote_vid", "4094"),
		resource.TestCheckResourceAttr(address, "description", "Voice"),
	}
	if vlanTranslationHasTags(t) {
		full += testTagLine
		checks = append(checks, resource.TestCheckTypeSetElemAttr(address, "tags.*", name))
	}

	steps := []resource.TestStep{{Config: config("a", 1, 4094, full), Check: resource.ComposeAggregateTestCheckFunc(checks...)}}
	steps = append(steps, importSteps(address, "tags")...)
	steps = append(steps, resource.TestStep{
		Config:           config("b", 20, 21, "tags = []"),
		ConfigPlanChecks: expectAction(address, plancheck.ResourceActionUpdate),
		Check: resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckResourceAttrPair(address, "policy", "netbox_vlan_translation_policy.b", "id"),
			resource.TestCheckResourceAttr(address, "local_vid", "20"),
			resource.TestCheckResourceAttr(address, "remote_vid", "21"),
			resource.TestCheckNoResourceAttr(address, "description"),
			resource.TestCheckResourceAttr(address, "tags.#", "0"),
		),
	})
	resource.Test(t, virtualCircuitTestCase(steps...))
}

func TestAccVLANTranslationResources_externalDeletion(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()

	for _, resourceType := range []string{"netbox_vlan_translation_policy", "netbox_vlan_translation_rule"} {
		t.Run(resourceType, func(t *testing.T) {
			t.Parallel()
			name := testutil.RandomSlug("tf-test-vt-del")
			vlanTranslationCleanup(t, name)
			testutil.RunExternalDeletionTest(t, testutil.ExternalDeletionTestConfig{
				ResourceName: resourceType,
				Config: func() string {
					return fmt.Sprintf(`
resource "netbox_vlan_translation_policy" "test" {
  name = %q
}

resource "netbox_vlan_translation_rule" "test" {
  policy     = netbox_vlan_translation_policy.test.id
  local_vid  = 10
  remote_vid = 20
}
`, name)
				},
				DeleteFunc:   testutil.DeleteObjectOfType(t, resourceType),
				CheckDestroy: testutil.CheckVirtualCircuitsAndVLANTranslationDestroy,
			})
		})
	}
}

// What the server's release doesn't have is an error in the plan.
func TestAccVLANTranslationResources_unsupportedAttributes(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()
	if vlanTranslationHasTags(t) {
		t.Skip("NetBox 4.7.1 and later have every attribute")
	}
	for name, attributes := range map[string]string{
		"tags":          `tags = ["a"]`,
		"custom_fields": `custom_fields = [{ name = "a", type = "text", value = "b" }]`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			resource.Test(t, virtualCircuitTestCase(resource.TestStep{
				Config:      fmt.Sprintf("resource \"netbox_vlan_translation_policy\" \"test\" {\n  name = %q\n  %s\n}\n", testutil.RandomName("tf-test-vt"), attributes),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile("Requires NetBox 4.7 or later"),
			}))
		})
	}
}

func TestAccVLANTranslationResources_validationErrors(t *testing.T) {
	rule := func(policy, local, message string) testutil.ValidationErrorCase {
		return testutil.ValidationErrorCase{
			Config: func() string {
				return fmt.Sprintf("resource \"netbox_vlan_translation_rule\" \"test\" {\n  policy = %q\n  local_vid = %s\n  remote_vid = 2\n}\n", policy, local)
			},
			ExpectedError: regexp.MustCompile(message),
		}
	}
	testutil.RunMultiValidationErrorTest(t, testutil.MultiValidationErrorTestConfig{
		TestCases: map[string]testutil.ValidationErrorCase{
			"policy without name": {
				Config:        func() string { return `resource "netbox_vlan_translation_policy" "test" {}` },
				ExpectedError: regexp.MustCompile(`The argument "name" is required`),
			},
			"policy name":     rule("a", "1", `must be a valid integer ID`),
			"VLAN ID 0":       rule("1", "0", `value must be between 1 and 4094`),
			"VLAN ID 4095":    rule("1", "4095", `value must be between 1 and 4094`),
			"missing VLAN ID": rule("1", "null", `Must set a configuration value for the local_vid`),
		},
	})
}

// translationInterface is an interface whose VLAN translation policy the test
// changes, on a device or a virtual machine.
type translationInterface struct {
	t       *testing.T
	address string
	path    string // in the API
	base    string // configuration of the policies a and b, and the parent of the interface
	body    string // attributes of the interface
	id      int64
	policy  map[string]int64
}

// step applies a configuration, expects the action in the plan, and checks the
// policy ("a", "b" or "") in NetBox and the attribute in the state.
func (i *translationInterface) step(attributes string, action plancheck.ResourceActionType, policy string, inState resource.TestCheckFunc) resource.TestStep {
	resourceType, name, _ := strings.Cut(i.address, ".")
	return resource.TestStep{
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Config:                   fmt.Sprintf("%s\nresource %q %q {\n%s\n%s\n}\n", i.base, resourceType, name, i.body, attributes),
		ConfigPlanChecks:         expectAction(i.address, action),
		Check:                    resource.ComposeAggregateTestCheckFunc(i.checkNetBox(policy), inState),
	}
}

func (i *translationInterface) checkNetBox(policy string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		var err error
		if i.id, err = refStateID(s, i.address); err != nil {
			return err
		}
		i.policy = map[string]int64{}
		for _, name := range []string{"a", "b"} {
			if i.policy[name], err = refStateID(s, "netbox_vlan_translation_policy."+name); err != nil {
				return err
			}
		}
		_, object, err := netboxAPI(http.MethodGet, fmt.Sprintf("%s%d/", i.path, i.id), nil)
		if err != nil {
			return err
		}
		var got int64
		if current, ok := object["vlan_translation_policy"].(map[string]any); ok {
			got = int64(current["id"].(float64))
		}
		if got != i.policy[policy] {
			return fmt.Errorf("NetBox has the policy %d, want %d", got, i.policy[policy])
		}
		return nil
	}
}

// set changes the policy outside Terraform.
func (i *translationInterface) set(policy string) func() {
	return func() {
		var id any
		if policy != "" {
			id = i.policy[policy]
		}
		if _, _, err := netboxAPI(http.MethodPatch, fmt.Sprintf("%s%d/", i.path, i.id), map[string]any{"vlan_translation_policy": id}); err != nil {
			i.t.Fatal(err)
		}
	}
}

// Interfaces and VM interfaces with a VLAN translation policy that Terraform
// manages, and with one that it doesn't.
func TestAccInterfaceVLANTranslationPolicy(t *testing.T) {
	testutil.TestAccPreCheck(t)
	t.Parallel()

	const policies = `
resource "netbox_vlan_translation_policy" "a" {
  name = %[1]q
}

resource "netbox_vlan_translation_policy" "b" {
  name = "%[1]s-2"
}
`
	for kind, test := range map[string]translationInterface{
		"interface": {
			address: "netbox_interface.port", path: "dcim/interfaces/", base: policies + virtualCircuitDevice,
			body: "  device = netbox_device.test.id\n  name = \"port\"\n  type = \"1000base-t\"\n",
		},
		"vm_interface": {
			address: "netbox_vm_interface.port", path: "virtualization/interfaces/", base: policies + `
resource "netbox_cluster_type" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_cluster" "test" {
  name = %[1]q
  type = netbox_cluster_type.test.id
}

resource "netbox_virtual_machine" "test" {
  name    = %[1]q
  cluster = netbox_cluster.test.id
}
`,
			body: "  virtual_machine = netbox_virtual_machine.test.id\n  name = \"port\"\n",
		},
	} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			i := test
			name := testutil.RandomSlug("tf-test-vt-if")
			i.t, i.base = t, fmt.Sprintf(i.base, name)
			vlanTranslationCleanup(t, name)
			if kind == "interface" {
				virtualCircuitDeviceCleanup(t, name)
			} else {
				cleanup := testutil.NewCleanupResource(t)
				cleanup.RegisterClusterTypeCleanup(name)
				cleanup.RegisterClusterCleanup(name)
				cleanup.RegisterVirtualMachineCleanup(name)
			}

			const attribute = "vlan_translation_policy"
			byID := func(policy string) string {
				return fmt.Sprintf("%s = netbox_vlan_translation_policy.%s.id", attribute, policy)
			}
			is := func(policy string) resource.TestCheckFunc {
				return resource.TestCheckResourceAttrPair(i.address, attribute, "netbox_vlan_translation_policy."+policy, "id")
			}
			none := resource.TestCheckNoResourceAttr(i.address, attribute)
			outside := func(policy string, step resource.TestStep) resource.TestStep {
				step.PreConfig = i.set(policy)
				return step
			}
			const (
				noop   = plancheck.ResourceActionNoop
				update = plancheck.ResourceActionUpdate
			)
			steps := []resource.TestStep{
				i.step(byID("a"), plancheck.ResourceActionCreate, "a", is("a")),
				i.step(attribute+" = netbox_vlan_translation_policy.b.name", update, "b", resource.TestCheckResourceAttr(i.address, attribute, name+"-2")),
				// Terraform set it, so removing the attribute clears it.
				i.step("", update, "", none),
				// Set outside Terraform and not configured: shown, never changed.
				outside("a", i.step("", noop, "a", is("a"))),
				i.step(`description = "changed"`, update, "a", is("a")),
				i.step(`description = "changed"`+"\n"+attribute+` = ""`, update, "", resource.TestCheckResourceAttr(i.address, attribute, "")),
				// A change outside Terraform is undone if the attribute is configured.
				i.step(byID("a"), update, "a", is("a")),
				outside("b", i.step(byID("a"), update, "a", is("a"))),
			}
			for _, step := range importSteps(i.address) {
				step.ProtoV6ProviderFactories = testutil.TestAccProtoV6ProviderFactories
				steps = append(steps, step)
			}
			resource.Test(t, resource.TestCase{CheckDestroy: testutil.CheckVirtualCircuitsAndVLANTranslationDestroy, Steps: steps})
		})
	}
}
