package resources

import (
	"context"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxlookup"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// A contact's groups can be written as groups or, for a single group, as the
// deprecated alias group. The one that isn't configured mirrors the other:
// group is the only element of groups, or null if there isn't exactly one.

var (
	_ resource.ResourceWithConfigValidators = &ContactResource{}
	_ resource.ResourceWithModifyPlan       = &ContactResource{}
)

// ConfigValidators rejects a configuration with both forms.
func (r *ContactResource) ConfigValidators(_ context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.Conflicting(path.MatchRoot("groups"), path.MatchRoot("group")),
	}
}

// ModifyPlan plans the form that isn't configured from the one that is.
func (r *ContactResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	r.requireOwner(ctx, req, resp)
	if req.Plan.Raw.IsNull() {
		return // destroy
	}
	var config, plan ContactResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	planContactGroups(&config, &plan)
	if !hasUnknownElement(plan.Groups) && !r.checkContactGroupCount(plan.Groups, &resp.Diagnostics) {
		return
	}

	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("group"), plan.Group)...)
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("groups"), plan.Groups)...)
}

// planContactGroups fills in the form that isn't configured. The framework has
// marked it unknown if the plan changes anything; otherwise it holds the state's
// value, which is null in a state written before the provider had groups. A null
// stays, so that such a state plans no change.
func planContactGroups(config, plan *ContactResourceModel) {
	switch {
	case config.Group.IsNull() && config.Groups.IsNull():
		plan.Group, plan.Groups = types.StringNull(), types.SetNull(types.StringType)
	case !config.Group.IsNull() && !config.Groups.IsNull():
		// Values still unknown decide which form is used.
	case config.Groups.IsNull():
		switch {
		case plan.Groups.IsNull():
		case plan.Group.IsUnknown():
			plan.Groups = types.SetUnknown(types.StringType)
		default:
			plan.Groups = types.SetValueMust(types.StringType, []attr.Value{plan.Group})
		}
	case !plan.Group.IsNull():
		if hasUnknownElement(plan.Groups) {
			plan.Group = types.StringUnknown()
		} else {
			plan.Group = onlyContactGroup(plan.Groups)
		}
	}
}

// hasUnknownElement reports whether a set or any of its elements is unknown.
func hasUnknownElement(set types.Set) bool {
	if set.IsUnknown() {
		return true
	}
	for _, element := range set.Elements() {
		if element.IsUnknown() {
			return true
		}
	}
	return false
}

// onlyContactGroup returns the value of the group alias for groups.
func onlyContactGroup(groups types.Set) types.String {
	if elements := groups.Elements(); len(elements) == 1 {
		return elements[0].(types.String)
	}
	return types.StringNull()
}

// checkContactGroupCount adds an error if NetBox can't store that many groups.
func (r *ContactResource) checkContactGroupCount(groups types.Set, diags *diag.Diagnostics) bool {
	return len(groups.Elements()) <= 1 ||
		netboxversion.Require(r.client, netboxversion.ContactGroups, path.Root("groups"), diags)
}

// setContactGroups writes the planned groups to a request.
func (r *ContactResource) setContactGroups(ctx context.Context, apiReq *netbox.ContactRequest, plan *ContactResourceModel, diags *diag.Diagnostics) {
	var values []string
	if utils.IsSet(plan.Groups) {
		if !r.checkContactGroupCount(plan.Groups, diags) {
			return
		}
		diags.Append(plan.Groups.ElementsAs(ctx, &values, false)...)
	} else if utils.IsSet(plan.Group) {
		values = []string{plan.Group.ValueString()}
	}

	ids := make([]int64, 0, len(values))
	for _, value := range values {
		id, lookupDiags := netboxlookup.LookupContactGroup(ctx, r.client, value)
		diags.Append(lookupDiags...)
		if lookupDiags.HasError() {
			continue
		}
		ids = append(ids, *id)
	}
	if diags.HasError() {
		return
	}

	switch {
	case netboxversion.Supports(r.client, netboxversion.ContactGroups):
		apiReq.SetGroups(ids)
	case len(ids) == 1:
		utils.SetLegacyField(&apiReq.AdditionalProperties, "group", ids[0])
	default:
		utils.SetLegacyField(&apiReq.AdditionalProperties, "group", nil)
	}
}

// mapContactGroups maps a response's groups to both forms. Each group keeps the
// ID, slug or name it was written as; one that wasn't written is its ID.
func mapContactGroups(contact *netbox.Contact, data *ContactResourceModel) {
	var written []attr.Value
	if utils.IsSet(data.Groups) {
		written = data.Groups.Elements()
	} else if utils.IsSet(data.Group) {
		written = []attr.Value{data.Group}
	}

	seen := map[string]bool{}
	elements := []attr.Value{}
	add := func(value types.String) {
		if !seen[value.ValueString()] {
			seen[value.ValueString()] = true
			elements = append(elements, value)
		}
	}
	for _, group := range utils.ContactGroupsFromAPI(contact) {
		found := false
		for _, element := range written {
			value, ok := element.(types.String)
			if ok && utils.IsSet(value) && utils.UpdateReferenceAttribute(value, group.Name, group.Slug, group.ID).Equal(value) {
				add(value)
				found = true
			}
		}
		if !found {
			add(utils.UpdateReferenceAttribute(types.StringNull(), group.Name, group.Slug, group.ID))
		}
	}

	if len(elements) == 0 && (data.Groups.IsNull() || data.Groups.IsUnknown() || len(data.Groups.Elements()) > 0) {
		data.Groups = types.SetNull(types.StringType)
	} else {
		data.Groups = types.SetValueMust(types.StringType, elements)
	}
	data.Group = onlyContactGroup(data.Groups)
}
