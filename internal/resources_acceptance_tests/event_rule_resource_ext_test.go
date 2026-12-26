package resources_acceptance_tests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

// TestAccEventRuleResource_removeOptionalFields_extended tests removing action_object_id.
// NetBox 4.5 and later answer "This field cannot be null." without it. There, leaving it out is a plan error, on create and on update. Before 4.5, removing it
// replaces the event rule with one that has no action object.
//
// The conditions field is not covered: the provider passes the JSON as a string
// instead of as an object.
func TestAccEventRuleResource_removeOptionalFields_extended(t *testing.T) {
	testutil.SkipNetBoxFrom(t, 4, 5, "B7: event rule action_object_id must not be null")
	t.Parallel()

	eventRuleName := testutil.RandomName("event-rule-rem")
	webhookName := testutil.RandomName("webhook-rem")

	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterWebhookCleanup(webhookName)
	cleanup.RegisterEventRuleCleanup(eventRuleName)

	const rule = "netbox_event_rule.test"
	without := testAccEventRuleResourceConfig_removeOptionalFields_base(eventRuleName, webhookName)
	with := resource.TestStep{
		Config: testAccEventRuleResourceConfig_removeOptionalFields_withFields(eventRuleName, webhookName),
		Check:  resource.TestCheckResourceAttrPair(rule, "action_object_id", "netbox_webhook.test", "id"),
	}

	var steps []resource.TestStep
	if testutil.NetBoxAtLeast(t, 4, 5) {
		missing := resource.TestStep{Config: without, ExpectError: regexp.MustCompile("Missing action_object_id")}
		steps = []resource.TestStep{missing, with, missing, with}
	} else {
		steps = []resource.TestStep{
			with,
			{
				Config: without,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(rule, plancheck.ResourceActionReplace),
				}},
				Check: resource.TestCheckNoResourceAttr(rule, "action_object_id"),
			},
			{Config: without, PlanOnly: true},
			{
				Config: with.Config,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(rule, plancheck.ResourceActionUpdate),
				}},
				Check: with.Check,
			},
		}
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		CheckDestroy: testutil.ComposeCheckDestroy(
			testutil.CheckEventRuleDestroy,
			testutil.CheckWebhookDestroy,
		),
		Steps: steps,
	})
}

// testAccEventRuleResourceConfig_removeOptionalFields_base creates a basic event rule
// with only required fields (no action_object_id, no conditions).
func testAccEventRuleResourceConfig_removeOptionalFields_base(eventRuleName, webhookName string) string {
	return fmt.Sprintf(`
resource "netbox_webhook" "test" {
  name        = %[2]q
  payload_url = "https://example.com/webhook"
}

resource "netbox_event_rule" "test" {
  name               = %[1]q
  object_types       = ["dcim.device"]
  event_types        = ["object_created"]
  action_type        = "webhook"
  action_object_type = "extras.webhook"
}
`, eventRuleName, webhookName)
}

// testAccEventRuleResourceConfig_removeOptionalFields_withFields creates an event rule
// with action_object_id set. (conditions excluded due to provider bug).
func testAccEventRuleResourceConfig_removeOptionalFields_withFields(eventRuleName, webhookName string) string {
	return fmt.Sprintf(`
resource "netbox_webhook" "test" {
  name        = %[2]q
  payload_url = "https://example.com/webhook"
}

resource "netbox_event_rule" "test" {
  name               = %[1]q
  object_types       = ["dcim.device"]
  event_types        = ["object_created"]
  action_type        = "webhook"
  action_object_type = "extras.webhook"
  action_object_id   = netbox_webhook.test.id
}
`, eventRuleName, webhookName)
}
