package resources

import (
	"context"
	"fmt"
	"runtime"
	"sync"
	"weak"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// NetBox 4.5 and later accept a mapping of a front port to a rear port position
// that doesn't exist; earlier releases reject it. So the provider checks the
// mappings, in two places:
//
//   - In the plan, against the number of positions that the rear port is planned
//     to have. NetBox can't tell that number: the same apply may change it. The
//     rear port resources record it here when they are planned, which is before
//     the front ports that refer to them. A rear port that is not recorded (it
//     belongs to another configuration, or nothing makes Terraform plan it
//     first) is not checked in the plan.
//   - Before the request that sets the mapping, against NetBox.

// rearPortKey identifies a rear port, or a rear port template, in references.
type rearPortKey struct {
	template bool
	id       int64
	// A template can also be referred to by its name within its parent.
	deviceType, moduleType, name string
}

// rearPortPlan is the number of positions of a rear port before and after the
// apply. It is null or unknown where that is not known.
type rearPortPlan struct {
	before, after types.Int32
}

// rearPortPlans holds the planned rear ports of one provider configuration.
type rearPortPlans struct {
	mu    sync.Mutex
	plans map[rearPortKey]rearPortPlan
}

// plannedRearPorts maps each API client, and so each provider configuration, to
// its *rearPortPlans. An entry is removed with its client.
var plannedRearPorts sync.Map

func rearPortPlansOf(client *netbox.APIClient) *rearPortPlans {
	key := weak.Make(client)
	plans, exists := plannedRearPorts.LoadOrStore(key, &rearPortPlans{plans: map[rearPortKey]rearPortPlan{}})
	if !exists {
		runtime.AddCleanup(client, func(key weak.Pointer[netbox.APIClient]) { plannedRearPorts.Delete(key) }, key)
	}
	return plans.(*rearPortPlans)
}

func (p *rearPortPlans) set(key rearPortKey, plan rearPortPlan) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.plans[key] = plan
}

func (p *rearPortPlans) get(key rearPortKey) (rearPortPlan, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	plan, ok := p.plans[key]
	return plan, ok
}

// recordRearPortPlan records the planned number of positions for the front ports
// that are planned later. keys returns the ways to refer to the rear port.
func recordRearPortPlan(ctx context.Context, client *netbox.APIClient, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse, keys func() []rearPortKey) {
	if client == nil || req.Plan.Raw.IsNull() {
		return
	}
	var plan rearPortPlan
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("positions"), &plan.after)...)
	if !req.State.Raw.IsNull() {
		resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("positions"), &plan.before)...)
	}
	planned := keys()
	if resp.Diagnostics.HasError() {
		return
	}
	for _, key := range planned {
		rearPortPlansOf(client).set(key, plan)
	}
}

// ModifyPlan records the number of positions for the front ports.
func (r *RearPortResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	r.requireOwner(ctx, req, resp)
	recordRearPortPlan(ctx, r.client, req, resp, func() []rearPortKey {
		var id types.String
		resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("id"), &id)...)
		if n, err := utils.ParseID(id.ValueString()); err == nil {
			return []rearPortKey{{id: n}}
		}
		return nil
	})
}

// recordRearPortTemplatePlan is recordRearPortPlan for a rear port template.
func recordRearPortTemplatePlan(ctx context.Context, client *netbox.APIClient, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	recordRearPortPlan(ctx, client, req, resp, func() []rearPortKey {
		var keys []rearPortKey
		var id types.Int64
		var name types.String
		resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("id"), &id)...)
		resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("name"), &name)...)
		if utils.IsSet(id) {
			keys = append(keys, rearPortKey{template: true, id: id.ValueInt64()})
		}
		if parent, known := plannedTemplateParent(ctx, req, &resp.Diagnostics); known && utils.IsSet(name) {
			parent.name = name.ValueString()
			keys = append(keys, parent)
		}
		return keys
	})
}

// plannedTemplateParent returns a key with only the parent of a component
// template, and whether the parent is known. Parents are compared as they are
// written: if the front port writes it differently, the plan doesn't find the
// rear port.
func plannedTemplateParent(ctx context.Context, req resource.ModifyPlanRequest, diags *diag.Diagnostics) (rearPortKey, bool) {
	var deviceType, moduleType types.String
	diags.Append(req.Plan.GetAttribute(ctx, path.Root("device_type"), &deviceType)...)
	diags.Append(req.Plan.GetAttribute(ctx, path.Root("module_type"), &moduleType)...)
	key := rearPortKey{template: true, deviceType: deviceType.ValueString(), moduleType: moduleType.ValueString()}
	return key, !deviceType.IsUnknown() && !moduleType.IsUnknown()
}

// rearPortPlanLookup finds the plan of the rear port a reference denotes.
type rearPortPlanLookup func(reference string) (rearPortPlan, bool)

func plannedRearPort(client *netbox.APIClient) rearPortPlanLookup {
	return func(reference string) (rearPortPlan, bool) {
		id, err := utils.ParseID(reference)
		if client == nil || err != nil {
			return rearPortPlan{}, false
		}
		return rearPortPlansOf(client).get(rearPortKey{id: id})
	}
}

func plannedRearPortTemplate(ctx context.Context, client *netbox.APIClient, req resource.ModifyPlanRequest, diags *diag.Diagnostics) rearPortPlanLookup {
	return func(reference string) (rearPortPlan, bool) {
		if client == nil {
			return rearPortPlan{}, false
		}
		if id, ok := utils.ParseReferenceID(reference); ok {
			return rearPortPlansOf(client).get(rearPortKey{template: true, id: id})
		}
		key, known := plannedTemplateParent(ctx, req, diags)
		if !known {
			return rearPortPlan{}, false
		}
		key.name = reference
		return rearPortPlansOf(client).get(key)
	}
}

// checkPlannedRearPortPositions reports the planned mappings to positions that
// their rear port won't have.
//
// A mapping that is invalid in NetBox already, and that the plan leaves as it
// is, is only a warning. Provider 0.2.0 and other clients could create those,
// and an error would block every change in the configuration.
func (m FrontPortMappingsModel) checkPlannedRearPortPositions(ctx context.Context, state FrontPortMappingsModel, attribute path.Path, lookup rearPortPlanLookup, diags *diag.Diagnostics) {
	mappings, _ := m.elements(ctx, diags)
	current, _ := state.elements(ctx, diags)
	for _, mapping := range mappings {
		if !utils.IsSet(mapping.RearPort) || !utils.IsSet(mapping.RearPortPosition) {
			continue
		}
		plan, ok := lookup(mapping.RearPort.ValueString())
		position := mapping.RearPortPosition.ValueInt32()
		if !ok || !utils.IsSet(plan.after) || position <= plan.after.ValueInt32() {
			continue
		}
		unchanged := false
		for _, c := range current {
			unchanged = unchanged || c.RearPort.Equal(mapping.RearPort) && c.RearPortPosition.Equal(mapping.RearPortPosition)
		}
		if unchanged && utils.IsSet(plan.before) && position > plan.before.ValueInt32() {
			diags.AddAttributeWarning(attribute, rearPortPositionSummary, rearPortPositionDetail(position, mapping.RearPort.ValueString(), plan.after.ValueInt32())+
				" NetBox has this mapping already, so the plan leaves it alone.")
			continue
		}
		diags.AddAttributeError(attribute, rearPortPositionSummary, rearPortPositionDetail(position, mapping.RearPort.ValueString(), plan.after.ValueInt32()))
	}
}

const rearPortPositionSummary = "Rear port position doesn't exist"

func rearPortPositionDetail(position int32, rearPort string, positions int32) string {
	return fmt.Sprintf("The front port is mapped to position %d (rear_port_position) of rear port %s, but the number of positions of that rear port is %d.", position, rearPort, positions)
}

// checkRearPortPositions reports the planned mappings to positions that their
// rear port doesn't have in NetBox. It skips the ones the front port has already,
// which are not sent. read returns a rear port's number of positions.
func checkRearPortPositions(planned, current []utils.FrontPortMapping, read func(id int64) (*int32, error), diags *diag.Diagnostics) {
	type rearPosition struct {
		rearPort int64
		position int32
	}
	mapped := map[rearPosition]bool{}
	for _, m := range current {
		mapped[rearPosition{m.RearPort, m.RearPortPosition}] = true
	}
	type rearPort struct {
		positions *int32
		err       error
	}
	rearPorts := map[int64]rearPort{}
	for _, m := range planned {
		// Every rear port has a first position.
		if m.RearPortPosition <= 1 || mapped[rearPosition{m.RearPort, m.RearPortPosition}] {
			continue
		}
		rear, ok := rearPorts[m.RearPort]
		if !ok {
			rear.positions, rear.err = read(m.RearPort)
			rearPorts[m.RearPort] = rear
			if rear.err != nil {
				// The token may set mappings but not view rear ports. If the rear
				// port doesn't exist, NetBox rejects the request.
				diags.AddWarning("Could not check the rear port position", rear.err.Error())
			}
		}
		if rear.positions != nil && m.RearPortPosition > *rear.positions {
			diags.AddError(rearPortPositionSummary, rearPortPositionDetail(m.RearPortPosition, fmt.Sprintf("ID %d", m.RearPort), *rear.positions))
		}
	}
}
