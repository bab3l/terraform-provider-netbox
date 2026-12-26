package resources_acceptance_tests

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// Attributes that hold JSON. The same value written differently (key order,
// whitespace) must not cause an error or a diff, and a changed value must.
const (
	jsonCompact   = `{"and":[{"attr":"name","value":"a<b"},{"attr":"status.value","op":"eq","value":"active"}]}`
	jsonFormatted = `{
  "and": [
    { "value": "a<b", "attr": "name" },
    { "value": "active", "op": "eq", "attr": "status.value" }
  ]
}`
	jsonChanged = `{ "attr": "name", "value": "changed" }`
)

func heredoc(value string) string {
	return "<<-EOT\n" + value + "\nEOT"
}

// withAttribute adds an attribute to the resource called test.
func withAttribute(config, resourceType, attribute, expression string) string {
	header := fmt.Sprintf("resource %q \"test\" {", resourceType)
	return strings.Replace(config, header, header+"\n  "+attribute+" = "+expression, 1)
}

func expectAction(name string, action plancheck.ResourceActionType) resource.ConfigPlanChecks {
	return resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(name, action)}}
}

// checkRemoteJSON compares what NetBox holds for the resource with want.
func checkRemoteJSON(name, want string, get func(ctx context.Context, client *netbox.APIClient, id int64) (any, error)) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[name]
		if !ok {
			return fmt.Errorf("%s is not in the state", name)
		}
		id, err := utils.ParseID(rs.Primary.ID)
		if err != nil {
			return err
		}
		client, err := testutil.GetSharedClient()
		if err != nil {
			return err
		}
		value, err := get(context.Background(), client, id)
		if err != nil {
			return err
		}
		got, err := json.Marshal(value)
		if err != nil {
			return err
		}
		var wantValue any
		if err := json.Unmarshal([]byte(want), &wantValue); err != nil {
			return err
		}
		normalized, err := json.Marshal(wantValue)
		if err != nil {
			return err
		}
		if string(got) != string(normalized) {
			return fmt.Errorf("NetBox has %s, want %s", got, normalized)
		}
		return nil
	}
}

func remoteConditions(ctx context.Context, client *netbox.APIClient, id int64) (any, error) {
	rule, _, err := client.ExtrasAPI.ExtrasEventRulesRetrieve(ctx, id).Execute()
	if err != nil {
		return nil, err
	}
	return rule.GetConditions(), nil
}

func TestAccEventRuleResource_conditions(t *testing.T) {
	t.Parallel()

	const rule = "netbox_event_rule.test"
	name := testutil.RandomName("tf-test-conditions")
	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterWebhookCleanup(name)
	cleanup.RegisterEventRuleCleanup(name)

	without := testAccEventRuleResourceConfig_basic(name, name)
	with := func(expression string) string {
		return withAttribute(without, "netbox_event_rule", "conditions", expression)
	}
	dataSource := `
data "netbox_event_rule" "test" {
  id = netbox_event_rule.test.id
}
`
	var ruleID int64

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		CheckDestroy:             testutil.ComposeCheckDestroy(testutil.CheckEventRuleDestroy, testutil.CheckWebhookDestroy),
		Steps: []resource.TestStep{
			{Config: with(`"not json"`), ExpectError: regexp.MustCompile("must be a JSON object")},
			{Config: with(`jsonencode([])`), ExpectError: regexp.MustCompile("must be a JSON object")},
			{
				Config: with(heredoc(jsonFormatted)) + dataSource,
				Check: resource.ComposeTestCheckFunc(
					checkRemoteJSON(rule, jsonFormatted, remoteConditions),
					resource.TestCheckResourceAttrWith("data.netbox_event_rule.test", "conditions", func(got string) error {
						var decoded map[string]any
						return json.Unmarshal([]byte(got), &decoded)
					}),
					func(s *terraform.State) (err error) {
						ruleID, err = utils.ParseID(s.RootModule().Resources[rule].Primary.ID)
						return err
					},
				),
			},
			{Config: with(heredoc(jsonFormatted)), PlanOnly: true},
			{
				// The same conditions written differently.
				Config:           with("jsonencode(" + jsonCompact + ")"),
				ConfigPlanChecks: expectAction(rule, plancheck.ResourceActionNoop),
			},
			{
				Config:           with(heredoc(jsonChanged)),
				ConfigPlanChecks: expectAction(rule, plancheck.ResourceActionUpdate),
				Check:            checkRemoteJSON(rule, jsonChanged, remoteConditions),
			},
			{
				// Changed in NetBox: the plan shows it, and applying restores it.
				PreConfig: func() {
					client, err := testutil.GetSharedClient()
					if err != nil {
						t.Fatal(err)
					}
					_, _, err = client.ExtrasAPI.ExtrasEventRulesPartialUpdate(context.Background(), ruleID).
						PatchedWritableEventRuleRequest(netbox.PatchedWritableEventRuleRequest{
							Conditions: map[string]any{"attr": "name", "value": "drift"},
						}).Execute()
					if err != nil {
						t.Fatal(err)
					}
				},
				Config:           with(heredoc(jsonChanged)),
				ConfigPlanChecks: expectAction(rule, plancheck.ResourceActionUpdate),
				Check:            checkRemoteJSON(rule, jsonChanged, remoteConditions),
			},
			{
				ResourceName:            rule,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"conditions"}, // same JSON, formatted by the provider
			},
			{
				Config: without,
				Check: resource.ComposeTestCheckFunc(
					checkRemoteJSON(rule, `null`, remoteConditions),
					resource.TestCheckNoResourceAttr(rule, "conditions"),
				),
			},
			{Config: with(`"{}"`), Check: checkRemoteJSON(rule, `{}`, remoteConditions)},
			{Config: with(`""`), Check: checkRemoteJSON(rule, `null`, remoteConditions)},
		},
	})
}

// testAccJSONAttribute runs the steps every JSON attribute has to pass.
func testAccJSONAttribute(t *testing.T, resourceType, attribute, base string, get func(context.Context, *netbox.APIClient, int64) (any, error)) {
	t.Helper()
	name := resourceType + ".test"
	with := func(expression string) string { return withAttribute(base, resourceType, attribute, expression) }
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: with(heredoc(jsonFormatted)), Check: checkRemoteJSON(name, jsonFormatted, get)},
			{Config: with(heredoc(jsonFormatted)), PlanOnly: true},
			{
				Config:           with("jsonencode(" + jsonCompact + ")"),
				ConfigPlanChecks: expectAction(name, plancheck.ResourceActionNoop),
			},
			{
				Config:           with(heredoc(jsonChanged)),
				ConfigPlanChecks: expectAction(name, plancheck.ResourceActionUpdate),
				Check:            checkRemoteJSON(name, jsonChanged, get),
			},
		},
	})
}

func TestAccDeviceResource_localContextDataFormatting(t *testing.T) {
	t.Parallel()
	name, slug := testutil.RandomName("tf-test-json"), testutil.RandomSlug("tf-test-json")
	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterManufacturerCleanup(slug)
	cleanup.RegisterSiteCleanup(slug)
	cleanup.RegisterDeviceRoleCleanup(slug)
	cleanup.RegisterDeviceTypeCleanup(slug)
	cleanup.RegisterDeviceCleanup(name)
	testAccJSONAttribute(t, "netbox_device", "local_context_data",
		testAccDeviceResourceConfig_minimal(name, name, slug, name, slug, name, slug, name, slug),
		func(ctx context.Context, client *netbox.APIClient, id int64) (any, error) {
			device, _, err := client.DcimAPI.DcimDevicesRetrieve(ctx, id).Execute()
			if err != nil {
				return nil, err
			}
			return device.LocalContextData, nil
		})
}

func TestAccVirtualMachineResource_localContextDataFormatting(t *testing.T) {
	t.Parallel()
	name, slug := testutil.RandomName("tf-test-json"), testutil.RandomSlug("tf-test-json")
	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterClusterTypeCleanup(slug)
	cleanup.RegisterClusterCleanup(name)
	cleanup.RegisterVirtualMachineCleanup(name)
	testAccJSONAttribute(t, "netbox_virtual_machine", "local_context_data",
		testAccVirtualMachineResourceConfig_basic(name, slug, name, name),
		func(ctx context.Context, client *netbox.APIClient, id int64) (any, error) {
			vm, _, err := client.VirtualizationAPI.VirtualizationVirtualMachinesRetrieve(ctx, id).Execute()
			if err != nil {
				return nil, err
			}
			return vm.LocalContextData, nil
		})
}

func TestAccConfigContextResource_dataFormatting(t *testing.T) {
	t.Parallel()
	name := testutil.RandomName("tf-test-json")
	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterConfigContextCleanup(name)
	testAccJSONAttribute(t, "netbox_config_context", "data",
		fmt.Sprintf("resource \"netbox_config_context\" \"test\" {\n  name = %q\n}\n", name),
		func(ctx context.Context, client *netbox.APIClient, id int64) (any, error) {
			config, _, err := client.ExtrasAPI.ExtrasConfigContextsRetrieve(ctx, id).Execute()
			if err != nil {
				return nil, err
			}
			return config.GetData(), nil
		})
}
