package resources_acceptance_tests

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

// Tests for what circuit terminations and circuit group assignments refer to:
// the type and ID attributes, and the deprecated site, provider_network and
// circuit_id.

const circuitTargetsTermination = "netbox_circuit_termination.test"

// circuitTargetsConfig returns objects of every type a circuit termination can
// attach to, a circuit group, and a circuit termination or circuit group
// assignment with the given attributes. The site and circuit are named name.
func circuitTargetsConfig(name, resourceType, attributes string) string {
	base := `
resource "netbox_provider" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_provider_network" "test" {
  name             = %[1]q
  circuit_provider = netbox_provider.test.id
}

resource "netbox_circuit_type" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_circuit" "test" {
  cid              = %[1]q
  circuit_provider = netbox_provider.test.id
  type             = netbox_circuit_type.test.id
}

resource "netbox_circuit_group" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_region" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_site_group" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_site" "test" {
  name = %[1]q
  slug = %[1]q
}

resource "netbox_location" "test" {
  name = %[1]q
  slug = %[1]q
  site = netbox_site.test.id
}
`
	required := `
  circuit   = netbox_circuit.test.id
  term_side = "A"`
	if resourceType == "netbox_circuit_group_assignment" {
		required = `
  group_id = netbox_circuit_group.test.id`
	}
	return fmt.Sprintf(base, name) + fmt.Sprintf(`
resource %q "test" {%s
  %s

  depends_on = [netbox_circuit.test, netbox_site.test, netbox_provider_network.test]
}
`, resourceType, required, attributes)
}

func circuitTargetsCleanup(t *testing.T, name string) {
	t.Helper()
	cleanup := testutil.NewCleanupResource(t)
	cleanup.RegisterProviderCleanup(name)
	cleanup.RegisterCircuitTypeCleanup(name)
	cleanup.RegisterRegionCleanup(name)
	cleanup.RegisterSiteGroupCleanup(name)
	cleanup.RegisterSiteCleanup(name)
	cleanup.RegisterLocationCleanup(name)
	cleanup.RegisterCircuitGroupCleanup(name)
	cleanup.RegisterCircuitCleanup(name)
}

func expectAction(address string, action plancheck.ResourceActionType) resource.ConfigPlanChecks {
	return resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, action)}}
}

// TestAccCircuitTerminationResource_terminationTypes attaches a termination to
// each type of object in turn, updating it in place.
func TestAccCircuitTerminationResource_terminationTypes(t *testing.T) {
	t.Parallel()
	name := testutil.RandomSlug("tf-test-ct-types")
	circuitTargetsCleanup(t, name)

	var steps []resource.TestStep
	action := plancheck.ResourceActionCreate
	for _, target := range []struct{ objectType, address, alias string }{
		{"dcim.region", "netbox_region.test", ""},
		{"dcim.sitegroup", "netbox_site_group.test", ""},
		{"dcim.location", "netbox_location.test", ""},
		{"circuits.providernetwork", "netbox_provider_network.test", "provider_network"},
		{"dcim.site", "netbox_site.test", "site"},
	} {
		checks := []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(circuitTargetsTermination, "termination_type", target.objectType),
			resource.TestCheckResourceAttrPair(circuitTargetsTermination, "termination_id", target.address, "id"),
		}
		for _, alias := range []string{"site", "provider_network"} {
			if alias == target.alias {
				checks = append(checks, resource.TestCheckResourceAttrPair(circuitTargetsTermination, alias, target.address, "id"))
			} else {
				checks = append(checks, resource.TestCheckNoResourceAttr(circuitTargetsTermination, alias))
			}
		}
		steps = append(steps,
			resource.TestStep{
				Config: circuitTargetsConfig(name, "netbox_circuit_termination", fmt.Sprintf(`
  termination_type = %q
  termination_id   = %s.id`, target.objectType, target.address)),
				ConfigPlanChecks: expectAction(circuitTargetsTermination, action),
				Check:            resource.ComposeAggregateTestCheckFunc(checks...),
			},
			resource.TestStep{
				ResourceName:      circuitTargetsTermination,
				ImportState:       true,
				ImportStateVerify: true,
			},
		)
		action = plancheck.ResourceActionUpdate
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps:                    steps,
	})
}

// circuitTargetsSwitch tests moving a configuration from an alias to the type
// and ID attributes and back, which must not change anything.
func circuitTargetsSwitch(t *testing.T, resourceType, alias, target, typeAttr, idAttr, objectType string) {
	t.Helper()
	address := resourceType + ".test"
	pair := fmt.Sprintf(`
  %s = %q
  %s = %s.id`, typeAttr, objectType, idAttr, target)

	for form, value := range map[string]func(name string) string{
		"by ID":   func(string) string { return target + ".id" },
		"by name": func(name string) string { return fmt.Sprintf("%q", name) },
	} {
		t.Run(form, func(t *testing.T) {
			t.Parallel()
			name := testutil.RandomSlug("tf-test-switch")
			circuitTargetsCleanup(t, name)
			old := circuitTargetsConfig(name, resourceType, alias+" = "+value(name))
			check := resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(address, typeAttr, objectType),
				resource.TestCheckResourceAttrPair(address, idAttr, target, "id"),
				resource.TestCheckResourceAttrSet(address, alias),
			)
			unchanged := resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { testutil.TestAccPreCheck(t) },
				ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{
					{Config: old, Check: check},
					{Config: circuitTargetsConfig(name, resourceType, pair), ConfigPlanChecks: unchanged, Check: check},
					{Config: old, ConfigPlanChecks: unchanged, Check: check},
				},
			})
		})
	}
}

func TestAccCircuitTerminationResource_switchFromSite(t *testing.T) {
	t.Parallel()
	circuitTargetsSwitch(t, "netbox_circuit_termination", "site", "netbox_site.test", "termination_type", "termination_id", "dcim.site")
}

func TestAccCircuitTerminationResource_switchFromProviderNetwork(t *testing.T) {
	t.Parallel()
	circuitTargetsSwitch(t, "netbox_circuit_termination", "provider_network", "netbox_provider_network.test", "termination_type", "termination_id", "circuits.providernetwork")
}

func TestAccCircuitGroupAssignmentResource_switchFromCircuit(t *testing.T) {
	t.Parallel()
	circuitTargetsSwitch(t, "netbox_circuit_group_assignment", "circuit_id", "netbox_circuit.test", "member_type", "member_id", "circuits.circuit")
}

// TestAccCircuitTerminationResource_siteDrift moves a termination configured
// with site to a region behind Terraform's back: the plan moves it back.
func TestAccCircuitTerminationResource_siteDrift(t *testing.T) {
	t.Parallel()
	name := testutil.RandomSlug("tf-test-ct-drift")
	circuitTargetsCleanup(t, name)
	config := circuitTargetsConfig(name, "netbox_circuit_termination", "site = netbox_site.test.id")
	check := resource.ComposeAggregateTestCheckFunc(
		resource.TestCheckResourceAttrPair(circuitTargetsTermination, "site", "netbox_site.test", "id"),
		resource.TestCheckResourceAttr(circuitTargetsTermination, "termination_type", "dcim.site"),
		resource.TestCheckResourceAttrPair(circuitTargetsTermination, "termination_id", "netbox_site.test", "id"),
	)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config, Check: check},
			{
				PreConfig:        func() { moveTerminationToRegion(t, name) },
				Config:           config,
				ConfigPlanChecks: expectAction(circuitTargetsTermination, plancheck.ResourceActionUpdate),
				Check:            check,
			},
		},
	})
}

func moveTerminationToRegion(t *testing.T, name string) {
	t.Helper()
	client, err := testutil.GetSharedClient()
	if err != nil {
		t.Fatalf("Failed to get shared client: %v", err)
	}
	ctx := context.Background()
	regions, resp, err := client.DcimAPI.DcimRegionsList(ctx).Slug([]string{name}).Execute()
	utils.CloseResponseBody(resp)
	if err != nil || len(regions.Results) != 1 {
		t.Fatalf("Failed to find region %s: %v", name, err)
	}
	terminations, resp, err := client.CircuitsAPI.CircuitsCircuitTerminationsList(ctx).Site([]string{name}).Execute()
	utils.CloseResponseBody(resp)
	if err != nil || len(terminations.Results) != 1 {
		t.Fatalf("Failed to find the termination at site %s: %v", name, err)
	}
	patch := netbox.NewPatchedCircuitTerminationRequest()
	patch.SetTerminationType("dcim.region")
	patch.SetTerminationId(regions.Results[0].Id)
	_, resp, err = client.CircuitsAPI.CircuitsCircuitTerminationsPartialUpdate(ctx, terminations.Results[0].Id).PatchedCircuitTerminationRequest(*patch).Execute()
	utils.CloseResponseBody(resp)
	if err != nil {
		t.Fatalf("Failed to move the termination: %v", err)
	}
}

// TestAccCircuitTerminationResource_errorMessage checks that errors carry
// NetBox's explanation rather than a dump of the HTTP response.
func TestAccCircuitTerminationResource_errorMessage(t *testing.T) {
	t.Parallel()
	name := testutil.RandomSlug("tf-test-ct-error")
	circuitTargetsCleanup(t, name)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: circuitTargetsConfig(name, "netbox_circuit_termination", `
  termination_type = "dcim.region"
  termination_id   = 2000000000`),
				ExpectError: regexp.MustCompile(`(?s)Could not create circuit termination.*Response\s+body:`),
			},
		},
	})
}

// TestAccCircuitGroupAssignmentResource_virtualCircuit moves an assignment from
// a circuit to a virtual circuit and back.
func TestAccCircuitGroupAssignmentResource_virtualCircuit(t *testing.T) {
	t.Parallel()
	const address = "netbox_circuit_group_assignment.test"
	virtualCircuitID := testutil.CreateVirtualCircuit(t)
	name := testutil.RandomSlug("tf-test-cga-vc")
	circuitTargetsCleanup(t, name)

	circuitConfig := circuitTargetsConfig(name, "netbox_circuit_group_assignment", "circuit_id = netbox_circuit.test.cid")
	virtualConfig := circuitTargetsConfig(name, "netbox_circuit_group_assignment", fmt.Sprintf(`
  member_type = "circuits.virtualcircuit"
  member_id   = %d`, virtualCircuitID))

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutil.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		CheckDestroy:             testutil.CheckCircuitGroupAssignmentDestroy,
		Steps: []resource.TestStep{
			{
				Config: virtualConfig,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "member_type", "circuits.virtualcircuit"),
					resource.TestCheckResourceAttr(address, "member_id", fmt.Sprint(virtualCircuitID)),
					resource.TestCheckNoResourceAttr(address, "circuit_id"),
				),
			},
			{
				ResourceName:      address,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config:           circuitConfig,
				ConfigPlanChecks: expectAction(address, plancheck.ResourceActionUpdate),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "member_type", "circuits.circuit"),
					resource.TestCheckResourceAttrPair(address, "member_id", "netbox_circuit.test", "id"),
					resource.TestCheckResourceAttr(address, "circuit_id", name),
				),
			},
			{
				Config:           virtualConfig,
				ConfigPlanChecks: expectAction(address, plancheck.ResourceActionUpdate),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "member_type", "circuits.virtualcircuit"),
					resource.TestCheckNoResourceAttr(address, "circuit_id"),
				),
			},
		},
	})
}
