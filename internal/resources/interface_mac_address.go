package resources

import (
	"context"
	"fmt"

	"github.com/bab3l/go-netbox"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// MAC addresses of interfaces and VM interfaces.
//
// NetBox 4.2 made MAC addresses objects of their own. An interface's
// mac_address only shows the address of its primary MAC address object. Both
// attributes are read-only here: a MAC address must be assigned to the interface
// before it can be the interface's primary one, so it can only refer to the
// interface, not the other way around. netbox_mac_address and
// netbox_interface_primary_mac_address / netbox_vm_interface_primary_mac_address
// manage them.
//
// NetBox 4.7 accepts mac_address on interfaces again, as a shortcut, and there
// "mac_address": null clears the primary MAC address. Interface requests must
// therefore leave out both fields.

const (
	macAddressObjectTypeInterface   = "dcim.interface"
	macAddressObjectTypeVMInterface = "virtualization.vminterface"
)

// addInterfaceMACAddressAttributes adds the read-only attributes that show the
// primary MAC address of a netbox_interface or netbox_vm_interface.
func addInterfaceMACAddressAttributes(attributes map[string]schema.Attribute, resourceType string) {
	// No UseStateForUnknown: other resources change these values, possibly in
	// the same apply.
	attributes["mac_address"] = schema.StringAttribute{
		MarkdownDescription: fmt.Sprintf("The address of the interface's primary MAC address. Read-only since provider 0.2: use `netbox_mac_address` and `%s_primary_mac_address` to set it.", resourceType),
		Computed:            true,
	}
	attributes["primary_mac_address"] = schema.StringAttribute{
		MarkdownDescription: fmt.Sprintf("ID of the interface's primary MAC address (a `netbox_mac_address`). Use `%s_primary_mac_address` to set it.", resourceType),
		Computed:            true,
	}
}

// interfaceMACAddressState maps an interface's MAC address fields to state.
func interfaceMACAddressState(macAddress *string, primary *netbox.BriefMACAddress) (address, primaryID types.String) {
	address, primaryID = types.StringNull(), types.StringNull()
	if macAddress != nil && *macAddress != "" {
		address = types.StringValue(*macAddress)
	}
	if primary != nil {
		primaryID = types.StringValue(fmt.Sprintf("%d", primary.GetId()))
	}
	return address, primaryID
}

// validateMACAddressNotConfigured explains how to rewrite a configuration from
// provider 0.1, where mac_address could be set. The framework adds its own,
// generic error for read-only attributes.
func validateMACAddressNotConfigured(ctx context.Context, config tfsdk.Config, resourceType, objectType string, diags *diag.Diagnostics) {
	var mac types.String
	diags.Append(config.GetAttribute(ctx, path.Root("mac_address"), &mac)...)
	if diags.HasError() || mac.IsNull() {
		return
	}
	value := "<the MAC address>"
	if !mac.IsUnknown() {
		value = fmt.Sprintf("%q", mac.ValueString())
	}
	diags.AddAttributeError(path.Root("mac_address"),
		fmt.Sprintf("mac_address can no longer be set on %s", resourceType),
		fmt.Sprintf(`NetBox 4.2 made MAC addresses separate objects, so mac_address is read-only from provider 0.2 on. Remove it from this resource and add these two (replace "example" with this resource's name):

resource "netbox_mac_address" "example" {
  mac_address          = %[1]s
  assigned_object_type = %[2]q
  assigned_object_id   = %[3]s.example.id
}

resource "%[3]s_primary_mac_address" "example" {
  interface           = %[3]s.example.id
  primary_mac_address = netbox_mac_address.example.id
}

If NetBox had this MAC address before its upgrade to 4.2, the upgrade already created the object. Import it instead of creating a second one, as described in the provider's guide "MAC addresses in provider 0.2".`,
			value, objectType, resourceType))
}
