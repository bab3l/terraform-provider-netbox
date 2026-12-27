package utils

import (
	"slices"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// ServicePorts holds the ports of a service or service template in both forms.
//
// NetBox 4.7 replaced protocol and ports with port_mappings, a list of strings
// such as "tcp/80" that can have several protocols. It still reports the old
// fields for a service with one protocol.
type ServicePorts struct {
	// Mappings holds the ports with their protocol.
	Mappings []string
	// Protocol and Ports are the old form. Protocol is empty and Ports nil if
	// that can't hold the mappings.
	Protocol string
	Ports    []int64
}

// ServicePortMapping returns the port mapping of a protocol and a port.
func ServicePortMapping(protocol string, port int64) string {
	return protocol + "/" + strconv.FormatInt(port, 10)
}

// ServicePortsFromMappings returns the ports for a list of port mappings.
func ServicePortsFromMappings(mappings []string) ServicePorts {
	result := ServicePorts{Mappings: mappings}
	ports := make([]int64, 0, len(mappings))
	protocol := ""
	for _, mapping := range mappings {
		p, text, _ := strings.Cut(mapping, "/")
		port, err := strconv.ParseInt(text, 10, 32)
		if err != nil || protocol != "" && p != protocol {
			return result
		}
		protocol = p
		ports = append(ports, port)
	}
	slices.Sort(ports)
	result.Protocol, result.Ports = protocol, ports
	return result
}

// ServicePortsFromAPI returns the ports in a response. Before NetBox 4.7 it has
// no port mappings, only a protocol and ports.
func ServicePortsFromAPI(mappings []string, protocol string, ports []int32) ServicePorts {
	if mappings != nil {
		return ServicePortsFromMappings(mappings)
	}
	result := ServicePorts{Protocol: protocol, Ports: make([]int64, len(ports))}
	for i, port := range ports {
		result.Ports[i] = int64(port)
		if mapping := ServicePortMapping(protocol, int64(port)); !slices.Contains(result.Mappings, mapping) {
			result.Mappings = append(result.Mappings, mapping)
		}
	}
	return result
}

// ProtocolValue returns the protocol attribute.
func (p ServicePorts) ProtocolValue() types.String {
	if p.Protocol == "" {
		return types.StringNull()
	}
	return types.StringValue(p.Protocol)
}

// PortsValue returns the ports attribute. The order of ports has no meaning, and
// NetBox 4.7 sorts them, so it keeps the order of current if that has the same
// ports.
func (p ServicePorts) PortsValue(current types.List) types.List {
	if p.Ports == nil {
		return types.ListNull(types.Int64Type)
	}
	ports := make([]attr.Value, len(p.Ports))
	for i, port := range p.Ports {
		ports[i] = types.Int64Value(port)
	}
	value := types.ListValueMust(types.Int64Type, ports)
	if sameElements(current.Elements(), ports) {
		return current
	}
	return value
}

// MappingsValue returns the port_mappings attribute.
func (p ServicePorts) MappingsValue() types.Set {
	mappings := make([]attr.Value, len(p.Mappings))
	for i, mapping := range p.Mappings {
		mappings[i] = types.StringValue(mapping)
	}
	return types.SetValueMust(types.StringType, mappings)
}

// sameElements reports whether two lists differ at most in their order.
func sameElements(a, b []attr.Value) bool {
	if len(a) == 0 || len(a) != len(b) {
		return false
	}
	rest := slices.Clone(b)
	for _, element := range a {
		i := slices.IndexFunc(rest, element.Equal)
		if i < 0 {
			return false
		}
		rest = slices.Delete(rest, i, i+1)
	}
	return true
}
