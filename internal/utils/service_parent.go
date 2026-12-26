package utils

import "github.com/bab3l/go-netbox"

// Object types a service can belong to.
const (
	ServiceParentDevice         = "dcim.device"
	ServiceParentVirtualMachine = "virtualization.virtualmachine"
	ServiceParentFHRPGroup      = "ipam.fhrpgroup"
)

// ServiceParent is the object a service belongs to.
type ServiceParent struct {
	ObjectType string
	ID         int64
	Name       string // empty for objects without a name, such as FHRP groups
}

// ServiceParentFromAPI reads a service's parent. NetBox 4.3 replaced device and
// virtual_machine with parent_object_type and parent_object_id; older releases
// return the former. It returns nil if the response names no parent.
func ServiceParentFromAPI(service *netbox.Service) *ServiceParent {
	if objectType := service.GetParentObjectType(); objectType != "" {
		parent := &ServiceParent{ObjectType: objectType, ID: service.GetParentObjectId()}
		if object := GetLegacyObject(map[string]interface{}{"parent": service.GetParent()}, "parent"); object != nil {
			parent.Name = object.GetName()
		}
		return parent
	}
	if device := GetLegacyObject(service.AdditionalProperties, "device"); device != nil {
		return &ServiceParent{ObjectType: ServiceParentDevice, ID: device.GetId(), Name: device.GetName()}
	}
	if vm := GetLegacyObject(service.AdditionalProperties, "virtual_machine"); vm != nil {
		return &ServiceParent{ObjectType: ServiceParentVirtualMachine, ID: vm.GetId(), Name: vm.GetName()}
	}
	return nil
}
