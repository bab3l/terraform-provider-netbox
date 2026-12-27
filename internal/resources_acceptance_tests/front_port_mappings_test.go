package resources_acceptance_tests

import (
	"context"
	"fmt"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// frontPortKind is netbox_front_port or netbox_front_port_template. NetBox 4.5
// changed their mappings in the same way, so they share these tests.
type frontPortKind struct {
	resource string // without the netbox_ prefix
	rear     string
	parent   string
	read     func(ctx context.Context, client *netbox.APIClient, id int64) ([]utils.FrontPortMapping, error)
	// set changes the mapping outside Terraform. Before NetBox 4.5 there must be
	// exactly one.
	set func(ctx context.Context, client *netbox.APIClient, id int64, mappings []netbox.FrontPortMappingRequest, legacy map[string]interface{}) error
}

var frontPortKinds = []frontPortKind{
	{
		resource: "front_port", rear: "rear_port", parent: "device = netbox_device.test.id",
		read: func(ctx context.Context, client *netbox.APIClient, id int64) ([]utils.FrontPortMapping, error) {
			port, resp, err := client.DcimAPI.DcimFrontPortsRetrieve(ctx, id).Execute()
			defer utils.CloseResponseBody(resp)
			if err != nil {
				return nil, err
			}
			return utils.FrontPortMappingsFromAPI(port.RearPorts, port.AdditionalProperties), nil
		},
		set: func(ctx context.Context, client *netbox.APIClient, id int64, mappings []netbox.FrontPortMappingRequest, legacy map[string]interface{}) error {
			_, resp, err := client.DcimAPI.DcimFrontPortsPartialUpdate(ctx, id).PatchedWritableFrontPortRequest(
				netbox.PatchedWritableFrontPortRequest{RearPorts: mappings, AdditionalProperties: legacy}).Execute()
			defer utils.CloseResponseBody(resp)
			return err
		},
	},
	{
		resource: "front_port_template", rear: "rear_port_template", parent: "device_type = netbox_device_type.test.id",
		read: func(ctx context.Context, client *netbox.APIClient, id int64) ([]utils.FrontPortMapping, error) {
			port, resp, err := client.DcimAPI.DcimFrontPortTemplatesRetrieve(ctx, id).Execute()
			defer utils.CloseResponseBody(resp)
			if err != nil {
				return nil, err
			}
			return utils.FrontPortTemplateMappingsFromAPI(port.RearPorts, port.AdditionalProperties), nil
		},
		set: func(ctx context.Context, client *netbox.APIClient, id int64, mappings []netbox.FrontPortMappingRequest, legacy map[string]interface{}) error {
			patch := netbox.PatchedWritableFrontPortTemplateRequest{AdditionalProperties: legacy}
			if mappings != nil {
				patch.RearPorts = []netbox.FrontPortTemplateMappingRequest{}
				for _, m := range mappings {
					patch.RearPorts = append(patch.RearPorts, netbox.FrontPortTemplateMappingRequest(m))
				}
			}
			_, resp, err := client.DcimAPI.DcimFrontPortTemplatesPartialUpdate(ctx, id).PatchedWritableFrontPortTemplateRequest(patch).Execute()
			defer utils.CloseResponseBody(resp)
			return err
		},
	},
}

func (k frontPortKind) address() string { return "netbox_" + k.resource + ".test" }

// config returns a front port with two rear ports, a and b, of 4 positions each.
func (k frontPortKind) config(prefix, attrs string) string {
	// Only front ports need a device. With templates there must be none: NetBox
	// copies the templates to a new device, and answers 500 if a front port
	// template appears while it does that (create_port_mappings in
	// dcim/utils.py reads the mapping, but not the port).
	device := ""
	if k.resource == "front_port" {
		device = fmt.Sprintf(`
resource "netbox_site" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_device_role" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_device" "test" {
  name        = %[1]q
  site        = netbox_site.test.id
  role        = netbox_device_role.test.id
  device_type = netbox_device_type.test.id
}
`, prefix)
	}
	return device + fmt.Sprintf(`
resource "netbox_manufacturer" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_device_type" "test" {
  manufacturer = netbox_manufacturer.test.id
  model        = %[1]q
  slug         = %[1]q
}

resource "netbox_%[2]s" "a" {
  name      = "rear-a"
  type      = "lc"
  positions = 4
  %[3]s
}

resource "netbox_%[2]s" "b" {
  name      = "rear-b"
  type      = "lc"
  positions = 4
  %[3]s
}

resource "netbox_%[4]s" "test" {
  name = "front"
  type = "lc"
  %[3]s
  %[5]s
}
`, prefix, k.rear, k.parent, k.resource, attrs)
}

// mapping is a mapping to the rear port a or b.
type mapping struct {
	position     int32
	rear         string
	rearPosition int32
}

// mapped returns the rear_ports attribute.
func (k frontPortKind) mapped(mappings ...mapping) string {
	s := "rear_ports = ["
	for _, m := range mappings {
		s += fmt.Sprintf("\n    { position = %d, rear_port = netbox_%s.%s.id, rear_port_position = %d },", m.position, k.rear, m.rear, m.rearPosition)
	}
	return s + "\n  ]"
}

func stateID(s *terraform.State, address string) (int64, error) {
	rs, ok := s.RootModule().Resources[address]
	if !ok {
		return 0, fmt.Errorf("%s is not in the state", address)
	}
	return strconv.ParseInt(rs.Primary.ID, 10, 64)
}

// checkServer checks the mappings NetBox holds, not what the state says.
func (k frontPortKind) checkServer(want ...mapping) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		client, err := testutil.GetSharedClient()
		if err != nil {
			return err
		}
		id, err := stateID(s, k.address())
		if err != nil {
			return err
		}
		got, err := k.read(context.Background(), client, id)
		if err != nil {
			return err
		}
		expected := []utils.FrontPortMapping{}
		for _, m := range want {
			rearID, err := stateID(s, "netbox_"+k.rear+"."+m.rear)
			if err != nil {
				return err
			}
			expected = append(expected, utils.FrontPortMapping{Position: m.position, RearPort: rearID, RearPortPosition: m.rearPosition})
		}
		sort.Slice(got, func(i, j int) bool { return got[i].Position < got[j].Position })
		if !reflect.DeepEqual(got, expected) {
			return fmt.Errorf("NetBox has the mappings %v, want %v", got, expected)
		}
		return nil
	}
}

func (k frontPortKind) run(t *testing.T, prefix string, steps ...resource.TestStep) {
	t.Helper()
	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterManufacturerCleanup(prefix)
	cleanup.RegisterDeviceTypeCleanup(prefix)
	cleanup.RegisterSiteCleanup(prefix)
	cleanup.RegisterDeviceRoleCleanup(prefix)
	cleanup.RegisterDeviceCleanup(prefix)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps:                    steps,
	})
}

func forFrontPortKinds(t *testing.T, test func(t *testing.T, k frontPortKind, prefix string)) {
	t.Parallel()
	for _, k := range frontPortKinds {
		t.Run(k.resource, func(t *testing.T) {
			t.Parallel()
			testutil.TestAccPreCheck(t)
			test(t, k, testutil.RandomSlug("tf-test-map"))
		})
	}
}

func planAction(address string, action plancheck.ResourceActionType) resource.ConfigPlanChecks {
	return resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, action)}}
}

func (k frontPortKind) aliasAttrs() string {
	return "rear_port = netbox_" + k.rear + ".a.id\n  rear_port_position = 2"
}

// Both forms describe the same mapping, on every NetBox release, so switching
// between them changes nothing.
func TestAccFrontPortMappings_aliasAndMappingsAreEquivalent(t *testing.T) {
	forFrontPortKinds(t, func(t *testing.T, k frontPortKind, prefix string) {
		state := resource.ComposeTestCheckFunc(
			k.checkServer(mapping{1, "a", 2}),
			resource.TestCheckResourceAttrPair(k.address(), "rear_port", "netbox_"+k.rear+".a", "id"),
			resource.TestCheckResourceAttr(k.address(), "rear_port_position", "2"),
			resource.TestCheckResourceAttr(k.address(), "positions", "1"),
			resource.TestCheckResourceAttr(k.address(), "rear_ports.#", "1"),
			resource.TestCheckResourceAttr(k.address(), "rear_ports.0.position", "1"),
			resource.TestCheckResourceAttrPair(k.address(), "rear_ports.0.rear_port", "netbox_"+k.rear+".a", "id"),
			resource.TestCheckResourceAttr(k.address(), "rear_ports.0.rear_port_position", "2"),
		)
		noop := planAction(k.address(), plancheck.ResourceActionNoop)
		update := planAction(k.address(), plancheck.ResourceActionUpdate)
		k.run(t, prefix,
			resource.TestStep{Config: k.config(prefix, k.aliasAttrs()), Check: state},
			resource.TestStep{ResourceName: k.address(), ImportState: true, ImportStateVerify: true},
			resource.TestStep{Config: k.config(prefix, k.mapped(mapping{1, "a", 2})), ConfigPlanChecks: noop, Check: state},
			resource.TestStep{Config: k.config(prefix, "positions = 1\n"+k.mapped(mapping{1, "a", 2})), ConfigPlanChecks: noop, Check: state},
			resource.TestStep{Config: k.config(prefix, k.aliasAttrs()), ConfigPlanChecks: noop, Check: state},
			// An update of something else keeps the mapping.
			resource.TestStep{Config: k.config(prefix, k.aliasAttrs()+"\n  description = \"x\""), ConfigPlanChecks: update, Check: state},
			resource.TestStep{Config: k.config(prefix, k.mapped(mapping{1, "a", 2})), ConfigPlanChecks: update, Check: state},
			// Each form can change the mapping.
			resource.TestStep{Config: k.config(prefix, k.mapped(mapping{1, "b", 3})), ConfigPlanChecks: update, Check: k.checkServer(mapping{1, "b", 3})},
			resource.TestStep{Config: k.config(prefix, "rear_port = netbox_"+k.rear+".b.id"), ConfigPlanChecks: update, Check: k.checkServer(mapping{1, "b", 1})},
		)
	})
}

// A mapping that is missing or different in NetBox shows up in the plan, and
// apply repairs it in place. 0.1 releases of the provider created front ports
// without their mapping on NetBox 4.5 and later, and hid it.
func TestAccFrontPortMappings_drift(t *testing.T) {
	forFrontPortKinds(t, func(t *testing.T, k frontPortKind, prefix string) {
		var id, rearA int64
		remember := func(s *terraform.State) (err error) {
			if id, err = stateID(s, k.address()); err == nil {
				rearA, err = stateID(s, "netbox_"+k.rear+".a")
			}
			return err
		}
		set := func(mappings []netbox.FrontPortMappingRequest, legacy map[string]interface{}) {
			client, err := testutil.GetSharedClient()
			if err == nil && mappings != nil {
				// NetBox rejects a mapping to a rear port position that the port uses already.
				err = k.set(context.Background(), client, id, []netbox.FrontPortMappingRequest{}, nil)
			}
			if err == nil {
				err = k.set(context.Background(), client, id, mappings, legacy)
			}
			if err != nil {
				t.Fatalf("changing the mappings outside Terraform: %v", err)
			}
		}

		// NetBox 4.5 replaced rear_port_position with rear_ports.
		hasMappings := testutil.NetBoxAtLeast(t, 4, 5)
		four := int32(4)
		changes := map[string]func(){"different": func() {
			if hasMappings {
				set([]netbox.FrontPortMappingRequest{{Position: 1, RearPort: rearA, RearPortPosition: &four}}, nil)
			} else {
				set(nil, map[string]interface{}{"rear_port_position": four})
			}
		}}
		if hasMappings {
			one, two := int32(1), int32(2)
			changes["missing"] = func() { set([]netbox.FrontPortMappingRequest{}, nil) }
			changes["other position"] = func() {
				set([]netbox.FrontPortMappingRequest{{Position: 2, RearPort: rearA, RearPortPosition: &two}}, nil)
			}
			changes["additional"] = func() {
				set([]netbox.FrontPortMappingRequest{
					{Position: 1, RearPort: rearA, RearPortPosition: &two},
					{Position: 2, RearPort: rearA, RearPortPosition: &one},
				}, nil)
			}
		}

		var steps []resource.TestStep
		for _, attrs := range []string{k.aliasAttrs(), k.mapped(mapping{1, "a", 2})} {
			config := k.config(prefix, attrs)
			steps = append(steps, resource.TestStep{Config: config, Check: remember})
			for _, change := range changes {
				steps = append(steps, resource.TestStep{
					PreConfig:        change,
					Config:           config,
					ConfigPlanChecks: planAction(k.address(), plancheck.ResourceActionUpdate),
					Check:            k.checkServer(mapping{1, "a", 2}),
				})
			}
		}
		k.run(t, prefix, steps...)
	})
}

// Several mappings need NetBox 4.5.
func TestAccFrontPortMappings_multiple(t *testing.T) {
	forFrontPortKinds(t, func(t *testing.T, k frontPortKind, prefix string) {
		two := k.mapped(mapping{1, "a", 1}, mapping{2, "b", 1})

		if !testutil.NetBoxAtLeast(t, 4, 5) {
			unsupported := regexp.MustCompile(`Requires NetBox 4\.5 or later`)
			var steps []resource.TestStep
			for _, attrs := range []string{
				two,
				k.mapped(mapping{2, "a", 1}),
				k.mapped(),
				"positions = 2\n" + k.mapped(mapping{1, "a", 1}),
			} {
				steps = append(steps, resource.TestStep{Config: k.config(prefix, attrs), PlanOnly: true, ExpectError: unsupported})
			}
			k.run(t, prefix, steps...)
			return
		}

		update := planAction(k.address(), plancheck.ResourceActionUpdate)
		positions := func(n string) resource.TestCheckFunc {
			return resource.TestCheckResourceAttr(k.address(), "positions", n)
		}
		noAlias := resource.ComposeTestCheckFunc(
			resource.TestCheckNoResourceAttr(k.address(), "rear_port"),
			resource.TestCheckNoResourceAttr(k.address(), "rear_port_position"),
		)
		k.run(t, prefix,
			// positions follows the mappings when it is not configured.
			resource.TestStep{Config: k.config(prefix, two), Check: resource.ComposeTestCheckFunc(
				k.checkServer(mapping{1, "a", 1}, mapping{2, "b", 1}), positions("2"), noAlias)},
			resource.TestStep{ResourceName: k.address(), ImportState: true, ImportStateVerify: true},
			resource.TestStep{Config: k.config(prefix, two+"\n  description = \"x\""), ConfigPlanChecks: update,
				Check: k.checkServer(mapping{1, "a", 1}, mapping{2, "b", 1})},
			// Updating the rear ports leaves the mappings alone.
			resource.TestStep{Config: regexp.MustCompile(`name( +)= "rear-`).ReplaceAllString(k.config(prefix, two), `name$1= "renamed-`),
				Check: k.checkServer(mapping{1, "a", 1}, mapping{2, "b", 1})},
			// One mapping stays, one changes, one is new.
			resource.TestStep{Config: k.config(prefix, k.mapped(mapping{1, "a", 1}, mapping{2, "b", 2}, mapping{4, "a", 4})), ConfigPlanChecks: update,
				Check: resource.ComposeTestCheckFunc(k.checkServer(mapping{1, "a", 1}, mapping{2, "b", 2}, mapping{4, "a", 4}), positions("4"))},
			// The positions swap their rear port positions.
			resource.TestStep{Config: k.config(prefix, "positions = 4\n"+k.mapped(mapping{1, "b", 2}, mapping{2, "a", 1})), ConfigPlanChecks: update,
				Check: resource.ComposeTestCheckFunc(k.checkServer(mapping{1, "b", 2}, mapping{2, "a", 1}), positions("4"))},
			// Fewer positions than there were mappings.
			resource.TestStep{Config: k.config(prefix, "positions = 1\n"+k.mapped(mapping{1, "b", 4})), ConfigPlanChecks: update,
				Check: resource.ComposeTestCheckFunc(k.checkServer(mapping{1, "b", 4}), positions("1"))},
			// Cleared, and set again through the alias.
			resource.TestStep{Config: k.config(prefix, k.mapped()), ConfigPlanChecks: update,
				Check: resource.ComposeTestCheckFunc(k.checkServer(), noAlias)},
			resource.TestStep{Config: k.config(prefix, k.aliasAttrs()), ConfigPlanChecks: update, Check: k.checkServer(mapping{1, "a", 2})},
			// Replacing the rear port removes the mapping in NetBox; the same apply restores it.
			resource.TestStep{Taint: []string{"netbox_" + k.rear + ".a"}, Config: k.config(prefix, k.aliasAttrs()), Check: k.checkServer(mapping{1, "a", 2})},
		)
	})
}

func TestAccFrontPortMappings_validation(t *testing.T) {
	forFrontPortKinds(t, func(t *testing.T, k frontPortKind, prefix string) {
		var steps []resource.TestStep
		for _, tc := range []struct{ attrs, err string }{
			{"", `(?s)one\s+\(and\s+only\s+one\).*required`},
			{k.aliasAttrs() + "\n" + k.mapped(mapping{1, "a", 1}), `Invalid Attribute Combination`},
			{"rear_port_position = 1\n" + k.mapped(mapping{1, "a", 1}), `Invalid Attribute Combination`},
			{"positions = 1\n" + k.aliasAttrs(), `Invalid Attribute Combination`},
			{"positions = 1\n" + k.mapped(mapping{2, "a", 1}), `Too few front port positions|Requires NetBox`},
			{k.mapped(mapping{1, "a", 1}, mapping{1, "b", 1}), `Duplicate front port position`},
			{k.mapped(mapping{0, "a", 1}), `Invalid Attribute Value`},
			{"rear_ports = [{ position = 1, rear_port = \"1\", rear_port_position = 2 }, { position = 2, rear_port = \"1\", rear_port_position = 2 }]", `Duplicate rear port position`},
		} {
			steps = append(steps, resource.TestStep{Config: k.config(prefix, tc.attrs), PlanOnly: true, ExpectError: regexp.MustCompile(tc.err)})
		}
		k.run(t, prefix, steps...)
	})
}

// A template can refer to rear port templates by name, in both forms.
func TestAccFrontPortTemplateMappings_byName(t *testing.T) {
	t.Parallel()
	k := frontPortKinds[1]
	prefix := testutil.RandomSlug("tf-test-map")
	byName := "rear_ports = [{ position = 1, rear_port = netbox_rear_port_template.a.name, rear_port_position = 2 }]"
	noop := planAction(k.address(), plancheck.ResourceActionNoop)
	k.run(t, prefix,
		resource.TestStep{Config: k.config(prefix, "rear_port = netbox_rear_port_template.a.name\n  rear_port_position = 2"), Check: resource.ComposeTestCheckFunc(
			k.checkServer(mapping{1, "a", 2}), resource.TestCheckResourceAttr(k.address(), "rear_port", "rear-a"))},
		resource.TestStep{Config: k.config(prefix, byName), ConfigPlanChecks: noop, Check: k.checkServer(mapping{1, "a", 2})},
		resource.TestStep{Config: k.config(prefix, k.mapped(mapping{1, "b", 1})), Check: k.checkServer(mapping{1, "b", 1})},
		resource.TestStep{Config: k.config(prefix, byName), Check: k.checkServer(mapping{1, "a", 2})},
	)
}

// withPositions returns the configuration with another number of positions of the
// rear port a.
func withPositions(config string, positions int) string {
	return strings.Replace(config, "positions = 4", fmt.Sprintf("positions = %d", positions), 1)
}

// A mapping to a rear port position that doesn't exist is an error. NetBox 4.5
// and later would accept it.
func TestAccFrontPortMappings_rearPortPositionDoesNotExist(t *testing.T) {
	forFrontPortKinds(t, func(t *testing.T, k frontPortKind, prefix string) {
		invalid := regexp.MustCompile(`Rear port position doesn't exist`)
		// Releases before 4.5 reject the request themselves.
		invalidAtApply := regexp.MustCompile(`Rear port position doesn't exist|Invalid rear port position`)
		alias := func(position int) string {
			return fmt.Sprintf("rear_port = netbox_%s.a.id\n  rear_port_position = %d", k.rear, position)
		}
		update := planAction(k.address(), plancheck.ResourceActionUpdate)
		without := strings.Split(k.config(prefix, ""), fmt.Sprintf("resource \"netbox_%s\"", k.resource))[0]
		k.run(t, prefix,
			// The rear port is new, so its ID is unknown in the plan.
			resource.TestStep{Config: k.config(prefix, k.mapped(mapping{1, "a", 5})), ExpectError: invalidAtApply},
			resource.TestStep{Config: k.config(prefix, alias(5)), PlanOnly: true, ExpectError: invalid},
			// The rear port exists, and the front port is new.
			resource.TestStep{Config: without},
			resource.TestStep{Config: k.config(prefix, k.mapped(mapping{1, "a", 5})), PlanOnly: true, ExpectError: invalid},
			resource.TestStep{Config: k.config(prefix, k.mapped(mapping{1, "a", 4})), Check: k.checkServer(mapping{1, "a", 4})},
			// Both exist.
			resource.TestStep{Config: k.config(prefix, k.mapped(mapping{1, "a", 5})), PlanOnly: true, ExpectError: invalid},
			resource.TestStep{Config: k.config(prefix, alias(5)), PlanOnly: true, ExpectError: invalid},
			// The same apply changes the number of positions.
			resource.TestStep{Config: withPositions(k.config(prefix, k.mapped(mapping{1, "a", 6})), 6), ConfigPlanChecks: update, Check: k.checkServer(mapping{1, "a", 6})},
			resource.TestStep{Config: withPositions(k.config(prefix, alias(8)), 8), ConfigPlanChecks: update, Check: k.checkServer(mapping{1, "a", 8})},
			resource.TestStep{Config: withPositions(k.config(prefix, alias(8)), 7), PlanOnly: true, ExpectError: invalid},
			resource.TestStep{Config: withPositions(k.config(prefix, alias(1)), 1), ConfigPlanChecks: update, Check: k.checkServer(mapping{1, "a", 1})},
			resource.TestStep{Config: withPositions(k.config(prefix, alias(4)), 4), ConfigPlanChecks: update, Check: k.checkServer(mapping{1, "a", 4})},
		)
	})
}

// A position that is unknown in the plan is checked before the mapping is sent.
func TestAccFrontPortMappings_rearPortPositionCheckedAtApply(t *testing.T) {
	forFrontPortKinds(t, func(t *testing.T, k frontPortKind, prefix string) {
		config := func(position int) string {
			return fmt.Sprintf(`
resource "terraform_data" "position" {
  input            = %[1]d
  triggers_replace = %[1]d
}
`, position) + k.config(prefix, "rear_port = netbox_"+k.rear+".a.id\n  rear_port_position = terraform_data.position.output")
		}
		k.run(t, prefix,
			resource.TestStep{Config: config(3), Check: k.checkServer(mapping{1, "a", 3})},
			resource.TestStep{Config: config(5), ExpectError: regexp.MustCompile(`Rear port position doesn't exist|Invalid rear port position`)},
			resource.TestStep{Config: config(4), Check: k.checkServer(mapping{1, "a", 4})},
		)
	})
}

// A front port that was mapped to a missing position by provider 0.2.0 or
// another client can still be changed otherwise. The plan warns about it.
func TestAccFrontPortMappings_existingInvalidPosition(t *testing.T) {
	forFrontPortKinds(t, func(t *testing.T, k frontPortKind, prefix string) {
		// Before NetBox 4.5 there can't be such a mapping.
		if !testutil.NetBoxAtLeast(t, 4, 5) {
			return
		}
		var id, rearA int64
		attrs := "rear_port = netbox_" + k.rear + ".a.id\n  rear_port_position = 9"
		nine := int32(9)
		k.run(t, prefix,
			resource.TestStep{Config: k.config(prefix, k.aliasAttrs()), Check: func(s *terraform.State) (err error) {
				if id, err = stateID(s, k.address()); err == nil {
					rearA, err = stateID(s, "netbox_"+k.rear+".a")
				}
				return err
			}},
			resource.TestStep{
				PreConfig: func() {
					client, err := testutil.GetSharedClient()
					if err == nil {
						err = k.set(context.Background(), client, id, []netbox.FrontPortMappingRequest{{Position: 1, RearPort: rearA, RearPortPosition: &nine}}, nil)
					}
					if err != nil {
						t.Fatalf("changing the mapping outside Terraform: %v", err)
					}
				},
				Config:           k.config(prefix, attrs),
				ConfigPlanChecks: planAction(k.address(), plancheck.ResourceActionNoop),
			},
			resource.TestStep{Config: k.config(prefix, attrs+"\n  description = \"x\""), ConfigPlanChecks: planAction(k.address(), plancheck.ResourceActionUpdate),
				Check: k.checkServer(mapping{1, "a", 9})},
			resource.TestStep{Config: k.config(prefix, k.aliasAttrs()), Check: k.checkServer(mapping{1, "a", 2})},
		)
	})
}

// Positions that are known only during apply can't be mapped twice either.
// NetBox 4.7 would drop one of two mappings of a front port position.
func TestAccFrontPortMappings_duplicatesAtApply(t *testing.T) {
	forFrontPortKinds(t, func(t *testing.T, k frontPortKind, prefix string) {
		config := func(trigger, position, rearPosition string) string {
			return fmt.Sprintf(`
resource "terraform_data" "one" {
  input            = 1
  triggers_replace = %q
}
`, trigger) + k.config(prefix, fmt.Sprintf(`
  rear_ports = [
    { position = 1, rear_port = netbox_%[1]s.a.id, rear_port_position = 1 },
    { position = %[2]s, rear_port = netbox_%[1]s.a.id, rear_port_position = %[3]s },
  ]`, k.rear, position, rearPosition))
		}
		const one = "terraform_data.one.output"
		// Before NetBox 4.5 there can be only one mapping.
		k.run(t, prefix,
			resource.TestStep{Config: config("a", "2", one), ExpectError: regexp.MustCompile(`Duplicate rear port position|Requires NetBox`)},
			resource.TestStep{Config: config("b", one, "2"), ExpectError: regexp.MustCompile(`Duplicate front port position|Requires NetBox`)},
		)
	})
}

// A template can refer to rear port templates by name.
func TestAccFrontPortTemplateMappings_byNamePositionDoesNotExist(t *testing.T) {
	t.Parallel()
	k := frontPortKinds[1]
	prefix := testutil.RandomSlug("tf-test-map")
	byName := func(position int) string {
		return fmt.Sprintf("rear_ports = [{ position = 1, rear_port = netbox_rear_port_template.a.name, rear_port_position = %d }]", position)
	}
	update := planAction(k.address(), plancheck.ResourceActionUpdate)
	k.run(t, prefix,
		resource.TestStep{Config: k.config(prefix, byName(4)), Check: k.checkServer(mapping{1, "a", 4})},
		resource.TestStep{Config: k.config(prefix, byName(5)), PlanOnly: true, ExpectError: regexp.MustCompile(`Rear port position doesn't exist`)},
		resource.TestStep{Config: withPositions(k.config(prefix, byName(5)), 5), ConfigPlanChecks: update, Check: k.checkServer(mapping{1, "a", 5})},
		// The same apply renames the rear ports.
		resource.TestStep{Config: strings.Replace(strings.Replace(withPositions(k.config(prefix, byName(5)), 5), `"rear-b"`, `"rear-c"`, 1), `"rear-a"`, `"rear-d"`, 1),
			Check: k.checkServer(mapping{1, "a", 5})},
		// The two forms of the reference denote the same rear port, which only shows during apply.
		resource.TestStep{Config: k.config(prefix, `rear_ports = [
    { position = 1, rear_port = netbox_rear_port_template.a.name, rear_port_position = 1 },
    { position = 2, rear_port = netbox_rear_port_template.a.id, rear_port_position = 1 },
  ]`), ExpectError: regexp.MustCompile(`Duplicate rear port position|Requires NetBox`)},
	)
}
