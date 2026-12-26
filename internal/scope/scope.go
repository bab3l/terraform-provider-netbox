// Package scope handles the scope of prefixes and clusters.
//
// NetBox 4.2 replaced their site field with a scope: scope_type names the kind
// of object (region, site group, site or location) and scope_id the object.
// NetBox ignores a site sent to these endpoints and no longer returns one.
//
// Resources expose scope_type and scope_id, and keep site as a deprecated alias
// for a scope that is a site. A resource uses this package by:
//
//   - embedding Model in its model and adding ResourceAttributes to its schema
//   - calling ModifyPlan from its own ModifyPlan
//   - calling ApplyScope to fill in a request and ReadScope to read a response
//
// Data sources use Of.
package scope

import (
	"context"
	"fmt"
	"regexp"
	"strconv"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxlookup"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const (
	attrSite = "site"
	attrType = "scope_type"
	attrID   = "scope_id"

	// typeSite is the scope type that the site alias stands for.
	typeSite = "dcim.site"
)

// Types are the object types NetBox accepts as the scope of a prefix or cluster.
var Types = []string{"dcim.region", "dcim.sitegroup", typeSite, "dcim.location"}

// SiteDeprecation is the deprecation message of every attribute that exposes
// the site of a scope.
const SiteDeprecation = "NetBox 4.2 replaced site with scope_type and scope_id. Use scope_type and scope_id instead; this attribute will be removed in version 0.3 of the provider."

// Model holds the scope attributes of a resource. Embed it in the resource's model.
type Model struct {
	Site      types.String `tfsdk:"site"`
	ScopeType types.String `tfsdk:"scope_type"`
	ScopeID   types.String `tfsdk:"scope_id"`
}

// ResourceAttributes returns the schema of Model's attributes. object is the
// resource's name in descriptions, e.g. "prefix".
func ResourceAttributes(object string) map[string]schema.Attribute {
	return map[string]schema.Attribute{
		attrSite: schema.StringAttribute{
			MarkdownDescription: fmt.Sprintf("ID, name or slug of the site this %s is assigned to. **Deprecated:** use `scope_type = \"dcim.site\"` with `scope_id` instead; `site` will be removed in version 0.3. Conflicts with `scope_type` and `scope_id`. When the scope is not a site, this is null.", object),
			DeprecationMessage:  SiteDeprecation,
			Optional:            true,
			Computed:            true,
			Validators: []validator.String{
				stringvalidator.ConflictsWith(path.MatchRoot(attrType), path.MatchRoot(attrID)),
			},
		},
		attrType: schema.StringAttribute{
			MarkdownDescription: fmt.Sprintf("The type of object this %s is scoped to: `dcim.region`, `dcim.sitegroup`, `dcim.site` or `dcim.location`. Must be used together with `scope_id`. Requires NetBox 4.2 or later.", object),
			Optional:            true,
			Computed:            true,
			Validators: []validator.String{
				stringvalidator.OneOf(Types...),
				stringvalidator.AlsoRequires(path.MatchRoot(attrID)),
			},
		},
		attrID: schema.StringAttribute{
			MarkdownDescription: fmt.Sprintf("The numeric ID of the region, site group, site or location this %s is scoped to. Must be used together with `scope_type`. Requires NetBox 4.2 or later.", object),
			Optional:            true,
			Computed:            true,
			Validators: []validator.String{
				stringvalidator.RegexMatches(regexp.MustCompile(`^[1-9][0-9]*$`), "must be a numeric ID"),
				stringvalidator.AlsoRequires(path.MatchRoot(attrType)),
			},
		},
	}
}

// ModifyPlan plans the scope attributes that the configuration leaves out, so
// that both forms describe the same scope and removing both clears it.
func ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return // destroy
	}
	var config, prior, plan Model
	resp.Diagnostics.Append(config.get(ctx, req.Config.GetAttribute)...)
	resp.Diagnostics.Append(plan.get(ctx, req.Plan.GetAttribute)...)
	if !req.State.Raw.IsNull() {
		resp.Diagnostics.Append(prior.get(ctx, req.State.GetAttribute)...)
	}
	if resp.Diagnostics.HasError() {
		return
	}

	planned := planModel(config, prior, plan)
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root(attrSite), planned.Site)...)
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root(attrType), planned.ScopeType)...)
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root(attrID), planned.ScopeID)...)
}

func (m *Model) get(ctx context.Context, getAttribute func(context.Context, path.Path, interface{}) diag.Diagnostics) diag.Diagnostics {
	diags := getAttribute(ctx, path.Root(attrSite), &m.Site)
	diags.Append(getAttribute(ctx, path.Root(attrType), &m.ScopeType)...)
	diags.Append(getAttribute(ctx, path.Root(attrID), &m.ScopeID)...)
	return diags
}

// planModel returns the planned scope attributes. prior is the state, or all
// null when the resource is being created; plan is what the framework planned.
func planModel(config, prior, plan Model) Model {
	switch {
	case !config.Site.IsNull():
		planned := Model{Site: config.Site}
		switch {
		case config.Site.IsUnknown():
			// It may turn out to be null, so not even the type is known.
			planned.ScopeType, planned.ScopeID = types.StringUnknown(), types.StringUnknown()
		case !config.Site.Equal(prior.Site):
			planned.ScopeType, planned.ScopeID = types.StringValue(typeSite), types.StringUnknown()
		case prior.ScopeType.IsNull():
			// State written by provider 0.1 and not refreshed since. The
			// framework kept the nulls if nothing else changes, which avoids an
			// update just to fill them in, and planned unknown otherwise.
			planned.ScopeType, planned.ScopeID = plan.ScopeType, plan.ScopeID
		default:
			planned.ScopeType, planned.ScopeID = prior.ScopeType, prior.ScopeID
		}
		return planned

	case !config.ScopeType.IsNull() || !config.ScopeID.IsNull():
		planned := Model{ScopeType: config.ScopeType, ScopeID: config.ScopeID}
		switch {
		case config.ScopeType.IsUnknown():
			planned.Site = types.StringUnknown()
		case config.ScopeType.ValueString() != typeSite:
			planned.Site = types.StringNull()
		case config.ScopeType.Equal(prior.ScopeType) && config.ScopeID.Equal(prior.ScopeID):
			// Keeps the way the site was written, so that switching from site to
			// scope_type and scope_id plans no change.
			planned.Site = prior.Site
		default:
			planned.Site = config.ScopeID // may be unknown
		}
		return planned

	default:
		return Model{Site: types.StringNull(), ScopeType: types.StringNull(), ScopeID: types.StringNull()}
	}
}

// request is a write request of an object that has a scope.
type request interface {
	SetScopeType(string)
	SetScopeTypeNil()
	SetScopeId(int64)
	SetScopeIdNil()
}

// ApplyScope writes the planned scope to a request. Without a scope it sends null,
// which clears it.
func (m *Model) ApplyScope(ctx context.Context, client *netbox.APIClient, req request, diags *diag.Diagnostics) {
	hasType, hasID := utils.IsSet(m.ScopeType), utils.IsSet(m.ScopeID)
	switch {
	case hasType && hasID:
		if !netboxversion.Require(client, netboxversion.Scopes, path.Root(attrType), diags) {
			return
		}
		id, err := utils.ParseID(m.ScopeID.ValueString())
		if err != nil {
			diags.AddAttributeError(path.Root(attrID), "Invalid Scope ID", fmt.Sprintf("scope_id must be a number, got: %s", m.ScopeID.ValueString()))
			return
		}
		req.SetScopeType(m.ScopeType.ValueString())
		req.SetScopeId(id)

	case utils.IsSet(m.Site):
		// ModifyPlan leaves scope_id unknown when the site has to be looked up.
		if !netboxversion.Require(client, netboxversion.Scopes, path.Root(attrSite), diags) {
			return
		}
		id, lookupDiags := netboxlookup.LookupSite(ctx, client, m.Site.ValueString())
		diags.Append(lookupDiags...)
		if lookupDiags.HasError() || id == nil {
			return
		}
		req.SetScopeType(typeSite)
		req.SetScopeId(*id)

	case hasType || hasID:
		diags.AddAttributeError(path.Root(attrType), "Incomplete Scope", "scope_type and scope_id must be set together.")

	default:
		req.SetScopeTypeNil()
		req.SetScopeIdNil()
	}
}

// ReadScope updates the attributes from a response. It keeps the way the site is
// written if that still names the site, and otherwise uses its ID.
func (m *Model) ReadScope(object Object) {
	s := Of(object)
	m.ScopeType, m.ScopeID = s.Type, s.ID
	if !s.isSite() {
		m.Site = types.StringNull()
		return
	}
	current := m.Site
	if current.IsUnknown() {
		current = types.StringNull()
	}
	m.Site = utils.UpdateReferenceAttribute(current, s.object.GetName(), s.object.GetSlug(), s.id)
}

// Object is a NetBox response object that has a scope.
type Object interface {
	GetScopeType() string
	GetScopeIdOk() (*int64, bool)
	GetScope() interface{}
}

// Scope is the scope of a NetBox object. Type and ID are null if it has none.
type Scope struct {
	Type, ID types.String

	id     int64
	object *utils.LegacyObject
}

// Of returns the scope of a prefix or cluster.
func Of(object Object) Scope {
	scopeType := object.GetScopeType()
	id, _ := object.GetScopeIdOk()
	if scopeType == "" || id == nil {
		return Scope{Type: types.StringNull(), ID: types.StringNull()}
	}
	related := utils.GetLegacyObject(map[string]interface{}{"scope": object.GetScope()}, "scope")
	if related == nil {
		related = &utils.LegacyObject{}
	}
	return Scope{
		Type:   types.StringValue(scopeType),
		ID:     types.StringValue(strconv.FormatInt(*id, 10)),
		id:     *id,
		object: related,
	}
}

func (s Scope) isSite() bool { return s.Type.ValueString() == typeSite }

// SiteName returns the name of the site the object is scoped to, or null if its
// scope is not a site.
func (s Scope) SiteName() types.String {
	if !s.isSite() {
		return types.StringNull()
	}
	return types.StringValue(s.object.GetName())
}

// SiteID is SiteName for the site's ID.
func (s Scope) SiteID() types.Int64 {
	if !s.isSite() {
		return types.Int64Null()
	}
	return types.Int64Value(s.id)
}
