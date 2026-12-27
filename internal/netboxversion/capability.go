package netboxversion

import (
	"fmt"

	"github.com/bab3l/go-netbox"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
)

// Capability is something NetBox can do from a certain release on.
type Capability struct {
	// feature names the capability in error messages, as a plural noun.
	feature string
	since   Version
}

// Since returns the first NetBox release that has the capability.
func (c Capability) Since() Version { return c.since }

func (c Capability) String() string { return c.feature }

// The capabilities the provider depends on. See docs/ROADMAP.md, "NetBox
// changes that affect the provider".
var (
	// Scopes: NetBox 4.2 replaced site on prefixes and clusters with
	// scope_type and scope_id, which also accept a region, site group or
	// location. Wireless LANs got the same two fields.
	Scopes = Capability{"scopes on prefixes, clusters and wireless LANs", Version{4, 2}}

	// CircuitTerminationTargets: NetBox 4.2 replaced site and provider_network
	// on circuit terminations with termination_type and termination_id.
	CircuitTerminationTargets = Capability{"generic circuit termination targets", Version{4, 2}}

	// CircuitGroupMembers: NetBox 4.2 replaced circuit on circuit group
	// assignments with member_type and member_id, which also accept a virtual
	// circuit.
	CircuitGroupMembers = Capability{"generic circuit group members", Version{4, 2}}

	// MACAddressObjects: NetBox 4.2 made MAC addresses objects of their own
	// (/api/dcim/mac-addresses/). Interfaces and VM interfaces got
	// primary_mac_address, and their mac_address became read-only.
	MACAddressObjects = Capability{"MAC address objects", Version{4, 2}}

	// VirtualCircuits: NetBox 4.2 added virtual circuits, their types and their
	// terminations (/api/circuits/virtual-circuits/ and others).
	VirtualCircuits = Capability{"virtual circuits", Version{4, 2}}

	// VLANTranslation: NetBox 4.2 added VLAN translation policies and rules, and
	// vlan_translation_policy on interfaces and VM interfaces.
	VLANTranslation = Capability{"VLAN translation policies", Version{4, 2}}

	// VLANTranslationComments: NetBox 4.5 added comments to VLAN translation
	// policies in the API.
	VLANTranslationComments = Capability{"comments on VLAN translation policies", Version{4, 5}}

	// VLANTranslationMetadata: NetBox 4.7.1 added tags and custom_fields to VLAN
	// translation policies and rules in the API.
	VLANTranslationMetadata = Capability{"tags and custom fields on VLAN translation policies and rules", Version{4, 7}}

	// ServiceParentObject: NetBox 4.3 replaced device and virtual_machine on
	// services with parent_object_type and parent_object_id, which also accept
	// an FHRP group.
	ServiceParentObject = Capability{"generic service parents", Version{4, 3}}

	// ContactGroups: NetBox 4.3 replaced group on contacts with groups, a list.
	ContactGroups = Capability{"multiple contact groups", Version{4, 3}}

	// ModuleTypeProfiles: NetBox 4.3 added module type profiles, and profile and
	// attributes on module types.
	ModuleTypeProfiles = Capability{"module type profiles", Version{4, 3}}

	// RackOuterHeight: NetBox 4.3 added outer_height to racks and rack types.
	RackOuterHeight = Capability{"outer heights of racks and rack types", Version{4, 3}}

	// ConfigContextProfiles: NetBox 4.4 added config context profiles, and
	// profile on config contexts.
	ConfigContextProfiles = Capability{"config context profiles", Version{4, 4}}

	// ConfigContextProfileTags: the REST API of NetBox 4.4 accepts tags for
	// config context profiles without saving them, and returns tags that were
	// set in the UI as slugs. NetBox 4.5 treats them like other tags.
	ConfigContextProfileTags = Capability{"tags on config context profiles", Version{4, 5}}

	// DecimalCustomFieldLimits: NetBox 4.4 changed validation_minimum and
	// validation_maximum on custom fields from integers to decimals.
	DecimalCustomFieldLimits = Capability{"decimal custom field limits", Version{4, 4}}

	// PortMappings: NetBox 4.5 replaced rear_port and rear_port_position on
	// front ports and front port templates with rear_ports, a list of position
	// mappings.
	PortMappings = Capability{"front port position mappings", Version{4, 5}}

	// Cooling: NetBox 4.7 added cooling sources, feeds, intakes and outflows, the
	// templates of the last two, and cooling attributes on devices, racks and
	// their types.
	Cooling = Capability{"cooling objects and attributes", Version{4, 7}}

	// RequiredEventRuleAction: NetBox 4.5 rejects an event rule without
	// action_object_id ("This field cannot be null."). Earlier releases accept
	// one, although such a rule has nothing to run.
	RequiredEventRuleAction = Capability{"event rules that always have an action object", Version{4, 5}}

	// Owners: NetBox 4.5 added owners and owner groups, and an owner field on
	// most objects.
	Owners = Capability{"owners and owner groups", Version{4, 5}}

	// ServicePortMappings: NetBox 4.7 replaced protocol and ports on services and
	// service templates with port_mappings, which can hold several protocols.
	ServicePortMappings = Capability{"services with several protocols", Version{4, 7}}

	// V2Tokens: NetBox 4.5 added v2 API tokens (nbt_<key>.<secret>), sent with
	// the Bearer scheme.
	V2Tokens = Capability{"v2 API tokens", Version{4, 5}}

	// RackGroups: NetBox 4.6 added rack groups, and group on racks.
	RackGroups = Capability{"rack groups", Version{4, 6}}

	// CableBundles: NetBox 4.6 added cable bundles, and bundle on cables.
	CableBundles = Capability{"cable bundles", Version{4, 6}}

	// VirtualMachineTypes: NetBox 4.6 added virtual machine types, and
	// virtual_machine_type on virtual machines.
	VirtualMachineTypes = Capability{"virtual machine types", Version{4, 6}}

	// ModuleBayTypes: NetBox 4.7 added module bay types, and module_bay_types
	// on module bays, module bay templates and module types.
	ModuleBayTypes = Capability{"module bay types", Version{4, 7}}
)

// Supports reports whether the server behind client has the capability. It
// returns true when the version is unknown; see the package documentation.
func Supports(client *netbox.APIClient, c Capability) bool {
	v, known := Of(client)
	return !known || v.AtLeast(c.since)
}

// Require reports whether the server behind client has the capability, and adds
// the standard "Requires NetBox X.Y or later" error for attr when it does not.
// Call it only when attr is set in the configuration.
func Require(client *netbox.APIClient, c Capability, attr path.Path, diags *diag.Diagnostics) bool {
	if Supports(client, c) {
		return true
	}
	v, _ := Of(client)
	diags.Append(RequiresDiagnostic(c, v, attr))
	return false
}

// RequiresDiagnostic returns the standard error for an attribute that needs a
// capability the server's release does not have.
func RequiresDiagnostic(c Capability, server Version, attr path.Path) diag.Diagnostic {
	return diag.NewAttributeErrorDiagnostic(
		attr,
		fmt.Sprintf("Requires NetBox %s or later", c.since),
		fmt.Sprintf("%s needs %s, which NetBox %s introduced. The NetBox server runs %s.", attr, c.feature, c.since, server),
	)
}
