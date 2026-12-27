package resources

import (
	"context"
	"fmt"
	"regexp"
	"strconv"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/choices"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// The ports of netbox_service and netbox_service_template.
//
// NetBox 4.7 replaced protocol and ports with port_mappings, which can hold
// several protocols. The provider's protocol and ports remain as deprecated
// aliases for ports with one protocol. The state holds both forms; the planner
// derives the one that is not configured.

// PortMappingsModel holds the port attributes of a service.
type PortMappingsModel struct {
	Protocol     types.String `tfsdk:"protocol"`
	Ports        types.List   `tfsdk:"ports"`
	PortMappings types.Set    `tfsdk:"port_mappings"`
}

const (
	portsDeprecation        = "Use port_mappings instead. ports will be removed in version 0.3 of the provider."
	portProtocolDeprecation = "Use port_mappings instead. protocol will be removed in version 0.3 of the provider."
)

// portMappingAttributes returns the port attributes, with the protocol of the
// calling resource. ports are more validators for ports.
func portMappingAttributes(protocol schema.StringAttribute, ports ...validator.List) map[string]schema.Attribute {
	protocol.DeprecationMessage = portProtocolDeprecation
	protocol.Optional, protocol.Computed = true, true
	return map[string]schema.Attribute{
		"protocol": protocol,
		"ports": schema.ListAttribute{
			MarkdownDescription: "List of port numbers the service listens on, all with the same `protocol`. Null if `port_mappings` has several protocols. Exactly one of `ports` and `port_mappings` is required.",
			DeprecationMessage:  portsDeprecation,
			Optional:            true,
			Computed:            true,
			ElementType:         types.Int64Type,
			Validators:          append(ports, listvalidator.ExactlyOneOf(path.MatchRoot("port_mappings"))),
		},
		"port_mappings": schema.SetAttribute{
			MarkdownDescription: "The ports the service listens on, each with its protocol (" + choices.List(netbox.AllowedServiceProtocolValueEnumValues) + "), for example `[\"tcp/53\", \"udp/53\"]`. Exactly one of `ports` and `port_mappings` is required. Several protocols require NetBox 4.7 or later.",
			Optional:            true,
			Computed:            true,
			ElementType:         types.StringType,
			Validators: []validator.Set{
				setvalidator.ConflictsWith(path.MatchRoot("protocol")),
				setvalidator.SizeAtLeast(1),
				setvalidator.ValueStringsAre(portMappingValidator{}),
			},
		},
	}
}

// portMappingValidator accepts port mappings as NetBox stores them. NetBox also
// takes others, such as "TCP/080", but reports them as "tcp/80".
type portMappingValidator struct{}

var portMappingPattern = regexp.MustCompile(`^([a-z]+)/([1-9][0-9]{0,4})$`)

func (portMappingValidator) Description(context.Context) string {
	return `must be a lowercase protocol and a port number from 1 to 65535, such as "tcp/80"`
}

func (v portMappingValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v portMappingValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if !utils.IsSet(req.ConfigValue) {
		return
	}
	match := portMappingPattern.FindStringSubmatch(req.ConfigValue.ValueString())
	if match != nil {
		port, _ := strconv.Atoi(match[2])
		if port <= 65535 && netbox.ServiceProtocolValue(match[1]).IsValid() {
			return
		}
	}
	resp.Diagnostics.AddAttributeError(req.Path, "Invalid Port Mapping",
		fmt.Sprintf("%q %s. The protocols are %s.", req.ConfigValue.ValueString(), v.Description(ctx), choices.List(netbox.AllowedServiceProtocolValueEnumValues)))
}

// planPortMappings plans the form of the ports that isn't configured from the
// one that is, and checks that the NetBox release can store them.
func planPortMappings(ctx context.Context, client *netbox.APIClient, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	var config, plan, state PortMappingsModel
	config.get(ctx, req.Config.GetAttribute, &resp.Diagnostics)
	plan.get(ctx, req.Plan.GetAttribute, &resp.Diagnostics)
	if !req.State.Raw.IsNull() {
		state.get(ctx, req.State.GetAttribute, &resp.Diagnostics)
	}
	if resp.Diagnostics.HasError() {
		return
	}

	switch {
	case config.PortMappings.IsNull():
		if config.Protocol.IsNull() && plan.Protocol.IsUnknown() {
			plan.Protocol = types.StringValue(plan.protocolOrDefault())
		}
		// A state written by provider 0.2.0 has no port mappings. As long as the
		// ports don't change, filling them in is no reason for an update.
		upgraded := !req.State.Raw.IsNull() && state.PortMappings.IsNull() &&
			plan.Protocol.Equal(state.Protocol) && plan.Ports.Equal(state.Ports)
		if !upgraded {
			plan.PortMappings = plan.aliasMappings()
		}
	case !config.Ports.IsNull() || !config.Protocol.IsNull():
		// The validators skip this check while one of the values is unknown.
		resp.Diagnostics.AddAttributeError(path.Root("port_mappings"), "Invalid Attribute Combination",
			"port_mappings can't be used together with protocol and ports.")
		return
	default:
		mappings, known := portMappingStrings(config.PortMappings)
		if !known {
			plan.Protocol, plan.Ports = types.StringUnknown(), types.ListUnknown(types.Int64Type)
			break
		}
		ports := utils.ServicePortsFromMappings(mappings)
		if ports.Ports == nil && !netboxversion.Require(client, netboxversion.ServicePortMappings, path.Root("port_mappings"), &resp.Diagnostics) {
			return
		}
		plan.Protocol, plan.Ports = ports.ProtocolValue(), ports.PortsValue(state.Ports)
	}

	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("protocol"), plan.Protocol)...)
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("ports"), plan.Ports)...)
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("port_mappings"), plan.PortMappings)...)
}

func (m *PortMappingsModel) get(ctx context.Context, getAttribute func(context.Context, path.Path, interface{}) diag.Diagnostics, diags *diag.Diagnostics) {
	diags.Append(getAttribute(ctx, path.Root("protocol"), &m.Protocol)...)
	diags.Append(getAttribute(ctx, path.Root("ports"), &m.Ports)...)
	diags.Append(getAttribute(ctx, path.Root("port_mappings"), &m.PortMappings)...)
}

// protocolOrDefault returns the protocol of ports. Only a service template can
// leave it out.
func (m PortMappingsModel) protocolOrDefault() string {
	if !utils.IsSet(m.Protocol) {
		return string(netbox.SERVICETEMPLATEPROTOCOLVALUE_TCP)
	}
	return m.Protocol.ValueString()
}

// aliasMappings returns the port mappings that protocol and ports describe.
func (m PortMappingsModel) aliasMappings() types.Set {
	if m.Protocol.IsUnknown() || m.Ports.IsUnknown() {
		return types.SetUnknown(types.StringType)
	}
	var mappings []attr.Value
	seen := map[string]bool{}
	for _, element := range m.Ports.Elements() {
		port, ok := element.(types.Int64)
		if !ok || port.IsUnknown() {
			return types.SetUnknown(types.StringType)
		}
		mapping := utils.ServicePortMapping(m.protocolOrDefault(), port.ValueInt64())
		if !seen[mapping] {
			mappings = append(mappings, types.StringValue(mapping))
		}
		seen[mapping] = true
	}
	return types.SetValueMust(types.StringType, mappings)
}

// portMappingStrings returns the elements of port_mappings. The second result is
// false if any of them is unknown.
func portMappingStrings(set types.Set) ([]string, bool) {
	if set.IsUnknown() {
		return nil, false
	}
	mappings := make([]string, 0, len(set.Elements()))
	for _, element := range set.Elements() {
		mapping, ok := element.(types.String)
		if !ok || mapping.IsUnknown() {
			return nil, false
		}
		mappings = append(mappings, mapping.ValueString())
	}
	return mappings, true
}

// servicePortsRequest is the request for a service or a service template.
type servicePortsRequest interface {
	SetPortMappings([]string)
	SetPorts([]int32)
}

// apply writes the planned ports to a request.
//
// Ports with one protocol are sent in both forms: NetBox before 4.7 ignores
// port_mappings, and later releases accept protocol and ports that say the same.
// That works even if the version of NetBox is not known.
func (m PortMappingsModel) apply(client *netbox.APIClient, request servicePortsRequest, setProtocol func(string), diags *diag.Diagnostics) {
	mappings, _ := portMappingStrings(m.PortMappings)
	if !utils.IsSet(m.PortMappings) {
		mappings, _ = portMappingStrings(m.aliasMappings())
	}

	var protocol string
	var ports []int64
	if utils.IsSet(m.Ports) {
		protocol = m.protocolOrDefault()
		for _, element := range m.Ports.Elements() {
			if port, ok := element.(types.Int64); ok {
				ports = append(ports, port.ValueInt64())
			}
		}
	} else {
		old := utils.ServicePortsFromMappings(mappings)
		if old.Ports == nil {
			// The plan checks this too, unless the mappings were unknown then.
			if netboxversion.Require(client, netboxversion.ServicePortMappings, path.Root("port_mappings"), diags) {
				request.SetPortMappings(mappings)
			}
			return
		}
		protocol, ports = old.Protocol, old.Ports
	}

	converted := make([]int32, len(ports))
	for i, port := range ports {
		p, err := utils.SafeInt32(port)
		if err != nil {
			diags.AddError("Invalid port", fmt.Sprintf("Port value overflow: %s", err))
			return
		}
		converted[i] = p
	}
	setProtocol(protocol)
	request.SetPorts(converted)
	// NetBox before 4.7 accepts a port twice. Later releases explain that error
	// best if they get only the form in which it was made.
	if len(mappings) == len(ports) && len(mappings) > 0 {
		request.SetPortMappings(mappings)
	}
}

// refresh sets the attributes to the ports NetBox reports.
func (m *PortMappingsModel) refresh(ports utils.ServicePorts) {
	m.Protocol = ports.ProtocolValue()
	m.Ports = ports.PortsValue(m.Ports)
	m.PortMappings = ports.MappingsValue()
}
