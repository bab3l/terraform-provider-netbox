package utils

import (
	"strconv"

	"github.com/bab3l/go-netbox"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// FrontPortMapping maps a position on a front port (or front port template) to
// a position on a rear port (template).
type FrontPortMapping struct {
	Position         int32
	RearPort         int64
	RearPortPosition int32
}

// FrontPortMappingType is the element type of the rear_ports attribute.
var FrontPortMappingType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"position":           types.Int32Type,
	"rear_port":          types.StringType,
	"rear_port_position": types.Int32Type,
}}

// FrontPortMappingsFromAPI returns the mappings of a front port response.
//
// NetBox 4.5 replaced rear_port and rear_port_position, which described one
// mapping of the port's only position, with the list rear_ports. The old fields
// are not declared in go-netbox, so they are read from additionalProperties.
func FrontPortMappingsFromAPI(rearPorts []netbox.FrontPortMapping, additionalProperties map[string]interface{}) []FrontPortMapping {
	if rearPort := GetLegacyObject(additionalProperties, "rear_port"); rearPort != nil {
		position, ok := GetLegacyInt64(additionalProperties, "rear_port_position")
		if !ok {
			position = 1
		}
		return []FrontPortMapping{{Position: 1, RearPort: rearPort.GetId(), RearPortPosition: int32(position)}} // #nosec G115 -- NetBox limits positions to 1024
	}

	mappings := make([]FrontPortMapping, 0, len(rearPorts))
	for _, m := range rearPorts {
		mapping := FrontPortMapping{Position: m.Position, RearPort: m.RearPort, RearPortPosition: 1}
		if m.RearPortPosition != nil {
			mapping.RearPortPosition = *m.RearPortPosition
		}
		mappings = append(mappings, mapping)
	}
	return mappings
}

// FrontPortTemplateMappingsFromAPI is FrontPortMappingsFromAPI for a front port
// template response.
func FrontPortTemplateMappingsFromAPI(rearPorts []netbox.FrontPortTemplateMapping, additionalProperties map[string]interface{}) []FrontPortMapping {
	converted := make([]netbox.FrontPortMapping, len(rearPorts))
	for i, m := range rearPorts {
		converted[i] = netbox.FrontPortMapping(m)
	}
	return FrontPortMappingsFromAPI(converted, additionalProperties)
}

// FrontPortPositionsFromAPI returns a front port's number of positions. Before
// NetBox 4.5 every front port had exactly one, and the field did not exist.
func FrontPortPositionsFromAPI(positions *int32) types.Int32 {
	if positions == nil {
		return types.Int32Value(1)
	}
	return types.Int32Value(*positions)
}

// FrontPortMappingValue returns one element of the rear_ports attribute.
func FrontPortMappingValue(position types.Int32, rearPort types.String, rearPortPosition types.Int32) attr.Value {
	return types.ObjectValueMust(FrontPortMappingType.AttrTypes, map[string]attr.Value{
		"position":           position,
		"rear_port":          rearPort,
		"rear_port_position": rearPortPosition,
	})
}

// FrontPortMappingsSet returns the rear_ports attribute for a list of mappings.
// reference gives the string that denotes each mapping's rear port; nil means
// its ID.
func FrontPortMappingsSet(mappings []FrontPortMapping, reference func(FrontPortMapping) string) types.Set {
	elements := make([]attr.Value, len(mappings))
	for i, m := range mappings {
		rearPort := strconv.FormatInt(m.RearPort, 10)
		if reference != nil {
			rearPort = reference(m)
		}
		elements[i] = FrontPortMappingValue(types.Int32Value(m.Position), types.StringValue(rearPort), types.Int32Value(m.RearPortPosition))
	}
	return types.SetValueMust(FrontPortMappingType, elements)
}
