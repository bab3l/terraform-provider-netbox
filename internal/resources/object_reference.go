package resources

import (
	"context"
	"fmt"
	"strconv"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// objectReference describes a required reference to an object of one of several
// types, held in a pair of attributes (type and ID), together with the
// deprecated attributes that each referred to a single type before NetBox
// introduced the pair. Users configure either the pair or one alias; the
// attributes they leave out are computed.
type objectReference struct {
	typeAttribute string
	idAttribute   string
	// capability is what the server needs to accept the pair.
	capability netboxversion.Capability
	aliases    []referenceAlias
}

// referenceAlias is a deprecated attribute that refers to one type of object.
type referenceAlias struct {
	attribute  string
	objectType string
	// nameField is the object's name in API responses. The alias also accepts
	// it, besides the ID and slug.
	nameField string
	lookup    func(ctx context.Context, client *netbox.APIClient, value string) (*int64, diag.Diagnostics)
}

// objectReferenceValues holds an objectReference's attribute values. Aliases
// are in the order of objectReference.aliases.
type objectReferenceValues struct {
	objectType types.String
	id         types.Int64
	aliases    []types.String
}

// attributeGetter is implemented by tfsdk.Config, tfsdk.Plan and tfsdk.State.
type attributeGetter interface {
	GetAttribute(ctx context.Context, p path.Path, target interface{}) diag.Diagnostics
}

func (o objectReference) valuesFrom(ctx context.Context, data attributeGetter, diags *diag.Diagnostics) objectReferenceValues {
	values := objectReferenceValues{aliases: make([]types.String, len(o.aliases))}
	diags.Append(data.GetAttribute(ctx, path.Root(o.typeAttribute), &values.objectType)...)
	diags.Append(data.GetAttribute(ctx, path.Root(o.idAttribute), &values.id)...)
	for i, alias := range o.aliases {
		diags.Append(data.GetAttribute(ctx, path.Root(alias.attribute), &values.aliases[i])...)
	}
	return values
}

// configValidators requires either the attribute pair or exactly one alias.
func (o objectReference) configValidators() []resource.ConfigValidator {
	oneOf := []path.Expression{path.MatchRoot(o.typeAttribute)}
	for _, alias := range o.aliases {
		oneOf = append(oneOf, path.MatchRoot(alias.attribute))
	}
	return []resource.ConfigValidator{
		resourcevalidator.ExactlyOneOf(oneOf...),
		resourcevalidator.RequiredTogether(path.MatchRoot(o.typeAttribute), path.MatchRoot(o.idAttribute)),
	}
}

// modifyPlan fills in the attributes the configuration leaves out, as far as
// they follow from the ones it sets. It only replaces unknown values: Terraform
// keeps the prior state's values when nothing changes, which is what makes
// upgrading the provider and switching between the two forms plan no changes.
func (o objectReference) modifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	config := o.valuesFrom(ctx, req.Config, &resp.Diagnostics)
	planned := o.valuesFrom(ctx, req.Plan, &resp.Diagnostics)
	state := objectReferenceValues{}
	if !req.State.Raw.IsNull() {
		state = o.valuesFrom(ctx, req.State, &resp.Diagnostics)
	}
	if resp.Diagnostics.HasError() {
		return
	}

	computed := o.derive(config, state)
	if planned.objectType.IsUnknown() {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root(o.typeAttribute), computed.objectType)...)
	}
	if planned.id.IsUnknown() {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root(o.idAttribute), computed.id)...)
	}
	for i, alias := range o.aliases {
		if planned.aliases[i].IsUnknown() {
			resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root(alias.attribute), computed.aliases[i])...)
		}
	}
}

// derive returns the configured values with the omitted ones filled in, or
// unknown where they can't be told before apply.
func (o objectReference) derive(config, state objectReferenceValues) objectReferenceValues {
	result := objectReferenceValues{
		objectType: config.objectType,
		id:         config.id,
		aliases:    append([]types.String(nil), config.aliases...),
	}

	configured := -1
	count := 0
	for i, value := range config.aliases {
		if !value.IsNull() {
			configured = i
			count++
		}
	}
	usesPair := !config.objectType.IsNull() || !config.id.IsNull()

	switch {
	case usesPair && count == 0:
		for i, alias := range o.aliases {
			switch {
			case config.objectType.IsUnknown():
				result.aliases[i] = types.StringUnknown()
			case config.objectType.ValueString() != alias.objectType:
				result.aliases[i] = types.StringNull()
			case config.id.IsUnknown():
				result.aliases[i] = types.StringUnknown()
			default:
				result.aliases[i] = types.StringValue(strconv.FormatInt(config.id.ValueInt64(), 10))
			}
		}

	case !usesPair && count == 1:
		// The value may still be unknown, but validation rejects a configuration
		// where it turns out to be null.
		alias, value := o.aliases[configured], config.aliases[configured]
		result.objectType = types.StringValue(alias.objectType)
		result.id = types.Int64Unknown()
		// A name or slug may refer to another object by the time of the apply, so
		// only an ID confirms that the object stays the same.
		if id, err := utils.ParseID(value.ValueString()); err == nil &&
			state.objectType.ValueString() == alias.objectType && !state.id.IsNull() && state.id.ValueInt64() == id {
			result.id = state.id
		}

	default:
		// Several attributes are set, at least one of them to an unknown value
		// (validation rejects anything else): which one counts isn't known yet.
		if result.objectType.IsNull() {
			result.objectType = types.StringUnknown()
		}
		if result.id.IsNull() {
			result.id = types.Int64Unknown()
		}
		for i := range result.aliases {
			if result.aliases[i].IsNull() {
				result.aliases[i] = types.StringUnknown()
			}
		}
	}
	return result
}

// resolve returns the type and ID to send to NetBox for the planned values.
func (o objectReference) resolve(ctx context.Context, client *netbox.APIClient, planned objectReferenceValues, diags *diag.Diagnostics) (string, int64) {
	if utils.IsSet(planned.objectType) && utils.IsSet(planned.id) {
		if !netboxversion.Require(client, o.capability, path.Root(o.typeAttribute), diags) {
			return "", 0
		}
		return planned.objectType.ValueString(), planned.id.ValueInt64()
	}
	for i, alias := range o.aliases {
		if !utils.IsSet(planned.aliases[i]) {
			continue
		}
		if !netboxversion.Require(client, o.capability, path.Root(alias.attribute), diags) {
			return "", 0
		}
		id, lookupDiags := alias.lookup(ctx, client, planned.aliases[i].ValueString())
		diags.Append(lookupDiags...)
		if diags.HasError() {
			return "", 0
		}
		return alias.objectType, *id
	}
	diags.AddAttributeError(
		path.Root(o.typeAttribute),
		"Missing object reference",
		fmt.Sprintf("%s and %s must be specified.", o.typeAttribute, o.idAttribute),
	)
	return "", 0
}

// fromAPI returns the values for a response that refers to the object with the
// given type and ID; object is its nested representation. An alias keeps the
// form it has in current (ID, name or slug) while that still names the object,
// and is null when the object is of another type.
func (o objectReference) fromAPI(objectType string, id int64, object interface{}, current []types.String) objectReferenceValues {
	result := objectReferenceValues{aliases: make([]types.String, len(o.aliases))}
	if objectType == "" || id == 0 {
		return result
	}
	result.objectType = types.StringValue(objectType)
	result.id = types.Int64Value(id)
	nested := utils.NewLegacyObject(object)
	for i, alias := range o.aliases {
		if alias.objectType != objectType {
			continue
		}
		value := types.StringNull()
		if i < len(current) && !current[i].IsUnknown() {
			value = current[i]
		}
		result.aliases[i] = utils.UpdateReferenceAttribute(value, nested.GetString(alias.nameField), nested.GetSlug(), id)
	}
	return result
}
