package resources

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework-validators/int32validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// The mapping of front ports to rear ports, shared by netbox_front_port and
// netbox_front_port_template.
//
// NetBox 4.5 replaced rear_port and rear_port_position with rear_ports, a list
// of position mappings, and positions, the number of positions of the front
// port. It silently ignores the old fields. The provider's rear_port and
// rear_port_position remain as deprecated aliases for a port with exactly one
// mapping. State always holds both forms; the planner derives the one that is
// not configured, so that a mapping which is missing or differs in NetBox shows
// up in the plan whichever form the configuration uses.

// FrontPortMappingsModel holds the mapping attributes of a front port.
type FrontPortMappingsModel struct {
	RearPort         types.String `tfsdk:"rear_port"`
	RearPortPosition types.Int32  `tfsdk:"rear_port_position"`
	Positions        types.Int32  `tfsdk:"positions"`
	RearPorts        types.Set    `tfsdk:"rear_ports"`
}

// frontPortMappingModel is one element of rear_ports.
type frontPortMappingModel struct {
	Position         types.Int32  `tfsdk:"position"`
	RearPort         types.String `tfsdk:"rear_port"`
	RearPortPosition types.Int32  `tfsdk:"rear_port_position"`
}

// frontPortMappingAttributes returns the mapping attributes. rearPort describes
// how to refer to a rear port.
func frontPortMappingAttributes(rearPort string) map[string]schema.Attribute {
	position := []validator.Int32{int32validator.Between(1, 1024)}
	return map[string]schema.Attribute{
		"rear_port": schema.StringAttribute{
			MarkdownDescription: rearPort + " Works only while the front port has exactly one mapping. Exactly one of `rear_port` and `rear_ports` is required.",
			DeprecationMessage:  "Use rear_ports instead. rear_port will be removed in version 0.3 of the provider.",
			Optional:            true,
			Computed:            true,
			Validators:          []validator.String{stringvalidator.ExactlyOneOf(path.MatchRoot("rear_ports"))},
		},
		"rear_port_position": schema.Int32Attribute{
			MarkdownDescription: "Position on the rear port that `rear_port` maps to (1-1024). Default is 1. Conflicts with `rear_ports`.",
			DeprecationMessage:  "Use rear_ports instead. rear_port_position will be removed in version 0.3 of the provider.",
			Optional:            true,
			Computed:            true,
			Validators:          []validator.Int32{int32validator.ConflictsWith(path.MatchRoot("rear_ports"))},
		},
		"positions": schema.Int32Attribute{
			MarkdownDescription: "Number of positions on the front port (1-1024). If not set, it is raised to the highest position in `rear_ports` when needed, and otherwise left as it is in NetBox (1 for a new port). Conflicts with `rear_port`. More than 1 requires NetBox 4.5 or later.",
			Optional:            true,
			Computed:            true,
			Validators:          append([]validator.Int32{int32validator.ConflictsWith(path.MatchRoot("rear_port"))}, position...),
		},
		"rear_ports": schema.SetNestedAttribute{
			MarkdownDescription: "The rear port positions that the positions of this front port map to. Exactly one of `rear_port` and `rear_ports` is required. Before NetBox 4.5 it must be a single mapping with `position = 1`; several mappings, other positions or an empty set (no mapping) require NetBox 4.5 or later.",
			Optional:            true,
			Computed:            true,
			NestedObject: schema.NestedAttributeObject{
				Attributes: map[string]schema.Attribute{
					"position": schema.Int32Attribute{
						MarkdownDescription: "Position on the front port (1-1024). Each position can be mapped once.",
						Required:            true,
						Validators:          position,
					},
					"rear_port": schema.StringAttribute{
						MarkdownDescription: rearPort,
						Required:            true,
					},
					"rear_port_position": schema.Int32Attribute{
						MarkdownDescription: "Position on the rear port (1-1024).",
						Required:            true,
						Validators:          position,
					},
				},
			},
		},
	}
}

// planFrontPortMappings plans the form of the mappings that is not configured,
// and checks the configured one against itself, the NetBox release and the plans
// of the rear ports.
func planFrontPortMappings(ctx context.Context, client *netbox.APIClient, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse, rearPort rearPortPlanLookup) {
	if req.Plan.Raw.IsNull() {
		return
	}

	var config FrontPortMappingsModel
	for name, target := range map[string]any{
		"rear_port":          &config.RearPort,
		"rear_port_position": &config.RearPortPosition,
		"positions":          &config.Positions,
		"rear_ports":         &config.RearPorts,
	} {
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(name), target)...)
	}
	var state FrontPortMappingsModel
	if !req.State.Raw.IsNull() {
		resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("positions"), &state.Positions)...)
		resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("rear_ports"), &state.RearPorts)...)
	}
	if resp.Diagnostics.HasError() {
		return
	}

	config.checkConflicts(&resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	if config.Positions.ValueInt32() > 1 &&
		!netboxversion.Require(client, netboxversion.PortMappings, path.Root("positions"), &resp.Diagnostics) {
		return
	}
	planned := config.planned(ctx, state.Positions, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	planned.check(ctx, client, &resp.Diagnostics)
	attribute := path.Root("rear_ports")
	if config.RearPorts.IsNull() {
		attribute = path.Root("rear_port")
	}
	planned.checkPlannedRearPortPositions(ctx, state, attribute, rearPort, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	for name, value := range map[string]attr.Value{
		"rear_port":          planned.RearPort,
		"rear_port_position": planned.RearPortPosition,
		"positions":          planned.Positions,
		"rear_ports":         planned.RearPorts,
	} {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root(name), value)...)
	}
}

// checkConflicts reports a configuration that mixes both forms. The validators
// of the attributes do too, but they skip the check while one of the values is
// unknown, such as the ID of a rear port that is yet to be created.
func (m FrontPortMappingsModel) checkConflicts(diags *diag.Diagnostics) {
	conflict := func(attribute, other string) {
		diags.AddAttributeError(path.Root(attribute), "Invalid Attribute Combination",
			fmt.Sprintf("Attribute %q cannot be specified when %q is specified.", attribute, other))
	}
	if !m.RearPorts.IsNull() {
		if !m.RearPort.IsNull() {
			conflict("rear_port", "rear_ports")
		}
		if !m.RearPortPosition.IsNull() {
			conflict("rear_port_position", "rear_ports")
		}
	} else if !m.Positions.IsNull() {
		conflict("positions", "rear_port")
	}
}

// planned returns the configuration with the attributes that are not configured
// filled in.
func (m FrontPortMappingsModel) planned(ctx context.Context, statePositions types.Int32, diags *diag.Diagnostics) FrontPortMappingsModel {
	planned := m

	if m.RearPorts.IsNull() {
		// The aliases describe a mapping of position 1. The number of positions
		// is not theirs to change.
		if m.RearPortPosition.IsNull() {
			planned.RearPortPosition = types.Int32Value(1)
		}
		planned.RearPorts = types.SetValueMust(utils.FrontPortMappingType, []attr.Value{
			utils.FrontPortMappingValue(types.Int32Value(1), m.RearPort, planned.RearPortPosition),
		})
		planned.Positions = statePositions
		if statePositions.IsNull() {
			planned.Positions = types.Int32Unknown()
		}
		return planned
	}

	mappings, known := m.elements(ctx, diags)

	switch {
	case !known:
		planned.RearPort, planned.RearPortPosition = types.StringUnknown(), types.Int32Unknown()
	case len(mappings) == 1:
		planned.RearPort, planned.RearPortPosition = mappings[0].RearPort, mappings[0].RearPortPosition
	default:
		planned.RearPort, planned.RearPortPosition = types.StringNull(), types.Int32Null()
	}

	if m.Positions.IsNull() {
		positions := max(1, statePositions.ValueInt32())
		for _, mapping := range mappings {
			known = known && !mapping.Position.IsUnknown()
			positions = max(positions, mapping.Position.ValueInt32())
		}
		if known {
			planned.Positions = types.Int32Value(positions)
		} else {
			planned.Positions = types.Int32Unknown()
		}
	}
	return planned
}

// elements returns the elements of rear_ports. The second result is false while
// their number is unknown.
func (m FrontPortMappingsModel) elements(ctx context.Context, diags *diag.Diagnostics) ([]frontPortMappingModel, bool) {
	if m.RearPorts.IsUnknown() {
		return nil, false
	}
	// Import starts from a zero Set, which has no element type.
	if m.RearPorts.IsNull() {
		return nil, true
	}
	for _, element := range m.RearPorts.Elements() {
		if element.IsUnknown() {
			return nil, false
		}
	}
	var mappings []frontPortMappingModel
	diags.Append(m.RearPorts.ElementsAs(ctx, &mappings, false)...)
	return mappings, true
}

// check reports mappings that contradict each other or that need a newer NetBox.
func (m FrontPortMappingsModel) check(ctx context.Context, client *netbox.APIClient, diags *diag.Diagnostics) {
	mappings, known := m.elements(ctx, diags)
	if !known {
		return
	}

	simple := len(mappings) == 1
	seen := map[int32]bool{}
	seenRear := map[string]bool{}
	for _, mapping := range mappings {
		if utils.IsSet(mapping.RearPort) && utils.IsSet(mapping.RearPortPosition) {
			rear := fmt.Sprintf("Position %d of rear port %s", mapping.RearPortPosition.ValueInt32(), mapping.RearPort.ValueString())
			if seenRear[rear] {
				addDuplicateRearPortPosition(rear, diags)
			}
			seenRear[rear] = true
		}
		if mapping.Position.IsUnknown() {
			continue
		}
		position := mapping.Position.ValueInt32()
		simple = simple && position == 1
		if seen[position] {
			diags.AddAttributeError(path.Root("rear_ports"), "Duplicate front port position",
				fmt.Sprintf("Position %d of the front port is mapped more than once in rear_ports.", position))
		}
		seen[position] = true
		// NetBox accepts such a mapping, and then rejects later edits of the port.
		if !m.Positions.IsUnknown() && position > m.Positions.ValueInt32() {
			diags.AddAttributeError(path.Root("positions"), "Too few front port positions",
				fmt.Sprintf("rear_ports maps position %d, but the front port has only %d (positions).", position, m.Positions.ValueInt32()))
		}
	}
	if !simple {
		netboxversion.Require(client, netboxversion.PortMappings, path.Root("rear_ports"), diags)
	}
}

func addDuplicateRearPortPosition(position string, diags *diag.Diagnostics) {
	diags.AddAttributeError(path.Root("rear_ports"), "Duplicate rear port position", position+" is mapped more than once in rear_ports.")
}

// resolve returns the planned mappings with the IDs of their rear ports. lookup
// finds the ID a reference to a rear port denotes. The plan can't tell that two
// different references denote the same rear port, so this checks for duplicates
// again.
func (m FrontPortMappingsModel) resolve(ctx context.Context, lookup func(reference string) (int64, diag.Diagnostics), diags *diag.Diagnostics) []utils.FrontPortMapping {
	elements, _ := m.elements(ctx, diags)
	ids := map[string]int64{}
	seen := map[string]bool{}
	mappings := make([]utils.FrontPortMapping, 0, len(elements))
	for _, element := range elements {
		reference := element.RearPort.ValueString()
		id, ok := ids[reference]
		if !ok {
			var lookupDiags diag.Diagnostics
			id, lookupDiags = lookup(reference)
			diags.Append(lookupDiags...)
			if lookupDiags.HasError() {
				return nil
			}
			ids[reference] = id
		}
		rear := fmt.Sprintf("Position %d of the rear port with ID %d", element.RearPortPosition.ValueInt32(), id)
		if seen[rear] {
			addDuplicateRearPortPosition(rear, diags)
		}
		seen[rear] = true
		mappings = append(mappings, utils.FrontPortMapping{
			Position:         element.Position.ValueInt32(),
			RearPort:         id,
			RearPortPosition: element.RearPortPosition.ValueInt32(),
		})
	}
	return mappings
}

// refresh sets the attributes to the mappings NetBox reports. It keeps the way
// the user refers to a rear port as long as sameRearPort says the reference
// still denotes the reported one, and reports the ID otherwise.
func (m *FrontPortMappingsModel) refresh(ctx context.Context, positions *int32, mappings []utils.FrontPortMapping, sameRearPort func(reference string, id int64) bool, diags *diag.Diagnostics) {
	prior, _ := m.elements(ctx, diags)

	reference := func(mapping utils.FrontPortMapping) string {
		var samePosition, others []string
		for _, p := range prior {
			if p.Position.ValueInt32() == mapping.Position {
				samePosition = append(samePosition, p.RearPort.ValueString())
			} else {
				others = append(others, p.RearPort.ValueString())
			}
		}
		// State written before rear_ports existed has only the alias.
		if !m.RearPort.IsNull() && !m.RearPort.IsUnknown() {
			samePosition = append(samePosition, m.RearPort.ValueString())
		}
		for _, candidate := range append(samePosition, others...) {
			if sameRearPort(candidate, mapping.RearPort) {
				return candidate
			}
		}
		return strconv.FormatInt(mapping.RearPort, 10)
	}

	m.RearPorts = utils.FrontPortMappingsSet(mappings, reference)
	m.Positions = utils.FrontPortPositionsFromAPI(positions)
	if len(mappings) == 1 {
		m.RearPort = types.StringValue(reference(mappings[0]))
		m.RearPortPosition = types.Int32Value(mappings[0].RearPortPosition)
	} else {
		// The aliases can't describe this, so the plan shows the difference.
		m.RearPort = types.StringNull()
		m.RearPortPosition = types.Int32Null()
	}
}

// isRearPortID is the sameRearPort for references that can only be IDs.
func isRearPortID(reference string, id int64) bool {
	referenceID, err := utils.ParseID(reference)
	return err == nil && referenceID == id
}

// rearPortNames returns the sameRearPort for references that are IDs or names.
// name returns the name of the rear port with the given ID.
func rearPortNames(name func(id int64) string) func(reference string, id int64) bool {
	names := map[int64]string{}
	return func(reference string, id int64) bool {
		if _, err := utils.ParseID(reference); err == nil {
			return isRearPortID(reference, id)
		}
		if _, ok := names[id]; !ok {
			names[id] = name(id)
		}
		return reference != "" && strings.EqualFold(reference, names[id])
	}
}

// setLegacyFrontPortMapping writes the mapping in the form of NetBox before 4.5,
// where a front port has exactly one. The planner rejects anything else.
func setLegacyFrontPortMapping(properties *map[string]interface{}, mappings []utils.FrontPortMapping) {
	for _, m := range mappings {
		utils.SetLegacyField(properties, "rear_port", m.RearPort)
		utils.SetLegacyField(properties, "rear_port_position", m.RearPortPosition)
	}
}

func frontPortMappingRequests(mappings []utils.FrontPortMapping) []netbox.FrontPortMappingRequest {
	// An empty list removes all mappings; nil would leave them as they are.
	requests := make([]netbox.FrontPortMappingRequest, len(mappings))
	for i, m := range mappings {
		requests[i] = netbox.FrontPortMappingRequest{Position: m.Position, RearPort: m.RearPort, RearPortPosition: &m.RearPortPosition}
	}
	return requests
}

func frontPortTemplateMappingRequests(mappings []utils.FrontPortMapping) []netbox.FrontPortTemplateMappingRequest {
	requests := make([]netbox.FrontPortTemplateMappingRequest, len(mappings))
	for i, m := range frontPortMappingRequests(mappings) {
		requests[i] = netbox.FrontPortTemplateMappingRequest(m)
	}
	return requests
}

// frontPortMappingChange tells how to get from the current mappings to the
// planned ones on NetBox 4.5 and later.
//
// NetBox checks a new mapping against the ones that exist before the request,
// including those of the same port that the request replaces. So a request must
// leave out rear_ports when nothing changes (send is false), and the current
// mappings must be removed by a request of their own (clear is true) when the
// planned ones reuse one of their rear port positions, or when the number of
// positions drops below the current number of mappings.
func frontPortMappingChange(current, planned []utils.FrontPortMapping, positions types.Int32) (send, clearFirst bool) {
	type rearPosition struct {
		rearPort int64
		position int32
	}
	mapped := map[utils.FrontPortMapping]bool{}
	used := map[rearPosition]bool{}
	for _, m := range current {
		mapped[m] = true
		used[rearPosition{m.RearPort, m.RearPortPosition}] = true
	}
	send = len(planned) != len(current)
	for _, m := range planned {
		send = send || !mapped[m]
		clearFirst = clearFirst || used[rearPosition{m.RearPort, m.RearPortPosition}]
	}
	if !positions.IsNull() && !positions.IsUnknown() && int(positions.ValueInt32()) < len(current) {
		clearFirst = true
	}
	return send, send && clearFirst
}

// updateFrontPortMappings changes the mappings of an existing port on NetBox 4.5
// and later. It reads the current mappings from NetBox rather than from state,
// which may be out of date (removing a rear port also removes its mappings).
//
// setMappings adds mappings to the update request, update sends it, and patch
// sets only the mappings and the number of positions. If the update fails after the current mappings had to
// be removed, they are put back.
func updateFrontPortMappings(
	current []utils.FrontPortMapping,
	currentPositions *int32,
	planned []utils.FrontPortMapping,
	positions types.Int32,
	setMappings func([]utils.FrontPortMapping),
	patch func(mappings []utils.FrontPortMapping, positions int32) error,
	update func() bool,
	diags *diag.Diagnostics,
) bool {
	send, clearFirst := frontPortMappingChange(current, planned, positions)
	if send {
		setMappings(planned)
	}
	// NetBox lets a port get more mappings than positions, but then rejects every
	// request that doesn't also raise the number of positions.
	enoughPositions := int32(len(current)) // #nosec G115 -- NetBox limits positions to 1024
	if currentPositions != nil {
		enoughPositions = max(enoughPositions, *currentPositions)
	}
	if clearFirst {
		if err := patch(nil, enoughPositions); err != nil {
			diags.AddError("Error replacing the rear port mappings", err.Error())
			return false
		}
	}
	if update() {
		return true
	}
	if clearFirst {
		if err := patch(current, enoughPositions); err != nil {
			diags.AddError("Error restoring the rear port mappings",
				"The update failed after the port's mappings had been removed, and putting them back failed too. The next plan shows the port without mappings; applying it sets them again. "+err.Error())
		}
	}
	return false
}
