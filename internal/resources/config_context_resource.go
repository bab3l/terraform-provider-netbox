package resources

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxlookup"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	"github.com/bab3l/terraform-provider-netbox/internal/planmodifiers"
	nbschema "github.com/bab3l/terraform-provider-netbox/internal/schema"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

var (
	_ resource.Resource                = &ConfigContextResource{}
	_ resource.ResourceWithImportState = &ConfigContextResource{}
	_ resource.ResourceWithModifyPlan  = &ConfigContextResource{}
)

var configContextProfile = profileReference{
	managedAttribute{name: "profile", newlyRead: true}, netboxversion.ConfigContextProfiles, netboxlookup.LookupConfigContextProfile,
}

func NewConfigContextResource() resource.Resource {
	return &ConfigContextResource{}
}

// ConfigContextResource defines the config context resource implementation.
type ConfigContextResource struct {
	ownedResource
}

// ConfigContextResourceModel describes the config context resource data model.
type ConfigContextResourceModel struct {
	ID            types.String `tfsdk:"id"`
	Name          types.String `tfsdk:"name"`
	Description   types.String `tfsdk:"description"`
	Weight        types.Int64  `tfsdk:"weight"`
	IsActive      types.Bool   `tfsdk:"is_active"`
	Profile       types.String `tfsdk:"profile"`
	Data          types.String `tfsdk:"data"`
	Regions       types.Set    `tfsdk:"regions"`
	SiteGroups    types.Set    `tfsdk:"site_groups"`
	Sites         types.Set    `tfsdk:"sites"`
	Locations     types.Set    `tfsdk:"locations"`
	DeviceTypes   types.Set    `tfsdk:"device_types"`
	Roles         types.Set    `tfsdk:"roles"`
	Platforms     types.Set    `tfsdk:"platforms"`
	ClusterTypes  types.Set    `tfsdk:"cluster_types"`
	ClusterGroups types.Set    `tfsdk:"cluster_groups"`
	Clusters      types.Set    `tfsdk:"clusters"`
	TenantGroups  types.Set    `tfsdk:"tenant_groups"`
	Tenants       types.Set    `tfsdk:"tenants"`
	Tags          types.Set    `tfsdk:"tags"`
	OwnerModel
}

// normalizeJSON normalizes a JSON string by unmarshaling and remarshaling it
// to ensure consistent formatting regardless of input whitespace.
func normalizeJSON(jsonStr string) string {
	if jsonStr == "" {
		return ""
	}
	var data interface{}
	if err := json.Unmarshal([]byte(jsonStr), &data); err != nil {
		return jsonStr // Return as-is if invalid
	}
	normalized, err := json.Marshal(data)
	if err != nil {
		return jsonStr // Return as-is if can't marshal
	}
	return string(normalized)
}

func (r *ConfigContextResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_config_context"
}

func (r *ConfigContextResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a config context in Netbox. Config contexts allow you to define arbitrary JSON data that is automatically merged and applied to devices and virtual machines based on assignment criteria.",
		Attributes: map[string]schema.Attribute{
			"id":          nbschema.IDAttribute("config context"),
			"name":        nbschema.NameAttribute("config context", 100),
			"description": nbschema.DescriptionAttribute("config context"),
			"weight": schema.Int64Attribute{
				MarkdownDescription: "Weight determines the order in which config contexts are merged. Contexts with a higher weight override those with a lower weight. Defaults to `1000`.",
				Optional:            true,
				Computed:            true,
				Default:             int64default.StaticInt64(1000),
				Validators: []validator.Int64{
					int64validator.Between(0, 32767),
				},
			},
			"is_active": schema.BoolAttribute{
				MarkdownDescription: "Whether this config context is active. Defaults to `true`.",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
			},
			"profile": configContextProfile.attribute("The config context profile (`netbox_config_context_profile`), by ID or name. NetBox checks `data` against its JSON schema."),
			"data": schema.StringAttribute{
				MarkdownDescription: "JSON-formatted configuration data. This data will be merged into the configuration context for matching devices/VMs.",
				Required:            true,
				PlanModifiers:       []planmodifier.String{planmodifiers.IgnoreJSONFormatting()},
			},
			"regions": schema.SetAttribute{
				MarkdownDescription: "Set of region IDs to assign this config context to.",
				Optional:            true,
				ElementType:         types.Int64Type,
			},
			"site_groups": schema.SetAttribute{
				MarkdownDescription: "Set of site group IDs to assign this config context to.",
				Optional:            true,
				ElementType:         types.Int64Type,
			},
			"sites": schema.SetAttribute{
				MarkdownDescription: "Set of site IDs to assign this config context to.",
				Optional:            true,
				ElementType:         types.Int64Type,
			},
			"locations": schema.SetAttribute{
				MarkdownDescription: "Set of location IDs to assign this config context to.",
				Optional:            true,
				ElementType:         types.Int64Type,
			},
			"device_types": schema.SetAttribute{
				MarkdownDescription: "Set of device type IDs to assign this config context to.",
				Optional:            true,
				ElementType:         types.Int64Type,
			},
			"roles": schema.SetAttribute{
				MarkdownDescription: "Set of device role IDs to assign this config context to.",
				Optional:            true,
				ElementType:         types.Int64Type,
			},
			"platforms": schema.SetAttribute{
				MarkdownDescription: "Set of platform IDs to assign this config context to.",
				Optional:            true,
				ElementType:         types.Int64Type,
			},
			"cluster_types": schema.SetAttribute{
				MarkdownDescription: "Set of cluster type IDs to assign this config context to.",
				Optional:            true,
				ElementType:         types.Int64Type,
			},
			"cluster_groups": schema.SetAttribute{
				MarkdownDescription: "Set of cluster group IDs to assign this config context to.",
				Optional:            true,
				ElementType:         types.Int64Type,
			},
			"clusters": schema.SetAttribute{
				MarkdownDescription: "Set of cluster IDs to assign this config context to.",
				Optional:            true,
				ElementType:         types.Int64Type,
			},
			"tenant_groups": schema.SetAttribute{
				MarkdownDescription: "Set of tenant group IDs to assign this config context to.",
				Optional:            true,
				ElementType:         types.Int64Type,
			},
			"tenants": schema.SetAttribute{
				MarkdownDescription: "Set of tenant IDs to assign this config context to.",
				Optional:            true,
				ElementType:         types.Int64Type,
			},
			"owner": ownerAttribute(),
			"tags": schema.SetAttribute{
				MarkdownDescription: "Set of tag slugs to assign this config context to. Devices/VMs with any of these tags will receive this config context.",
				Optional:            true,
				ElementType:         types.StringType,
			},
		},
	}
}

func (r *ConfigContextResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	client, ok := req.ProviderData.(*netbox.APIClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Resource Configure Type",
			fmt.Sprintf("Expected *netbox.APIClient, got: %T. Please report this issue to the provider developers.", req.ProviderData),
		)
		return
	}
	r.client = client
}

// ModifyPlan refuses attributes that the NetBox release doesn't have.
func (r *ConfigContextResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	r.requireOwner(ctx, req, resp)
	configContextProfile.requireRelease(ctx, r.client, req, resp)
}

func (r *ConfigContextResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data ConfigContextResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Parse the JSON data
	var jsonData interface{}
	if err := json.Unmarshal([]byte(data.Data.ValueString()), &jsonData); err != nil {
		resp.Diagnostics.AddError("Invalid JSON Data", fmt.Sprintf("Could not parse JSON data: %s", err))
		return
	}

	// Create the API request
	request := netbox.NewConfigContextRequest(data.Name.ValueString(), jsonData)

	// Set optional fields
	utils.ApplyDescription(request, data.Description)
	if !data.Weight.IsNull() && !data.Weight.IsUnknown() {
		weight, err := utils.SafeInt32FromValue(data.Weight)
		if err != nil {
			resp.Diagnostics.AddError("Invalid value", fmt.Sprintf("Weight value overflow: %s", err))
			return
		}
		request.Weight = &weight
	}
	if !data.IsActive.IsNull() && !data.IsActive.IsUnknown() {
		isActive := data.IsActive.ValueBool()
		request.IsActive = &isActive
	}

	configContextProfile.write(ctx, r.client, &request.Profile, data.Profile, types.StringNull(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Set assignment criteria
	if !data.Regions.IsNull() && !data.Regions.IsUnknown() {
		request.Regions = setToInt64Slice(ctx, data.Regions)
	}

	if !data.SiteGroups.IsNull() && !data.SiteGroups.IsUnknown() {
		request.SiteGroups = setToInt64Slice(ctx, data.SiteGroups)
	}

	if !data.Sites.IsNull() && !data.Sites.IsUnknown() {
		request.Sites = setToInt64Slice(ctx, data.Sites)
	}

	if !data.Locations.IsNull() && !data.Locations.IsUnknown() {
		request.Locations = setToInt64Slice(ctx, data.Locations)
	}

	if !data.DeviceTypes.IsNull() && !data.DeviceTypes.IsUnknown() {
		request.DeviceTypes = setToInt64Slice(ctx, data.DeviceTypes)
	}

	if !data.Roles.IsNull() && !data.Roles.IsUnknown() {
		request.Roles = setToInt64Slice(ctx, data.Roles)
	}

	if !data.Platforms.IsNull() && !data.Platforms.IsUnknown() {
		request.Platforms = setToInt64Slice(ctx, data.Platforms)
	}

	if !data.ClusterTypes.IsNull() && !data.ClusterTypes.IsUnknown() {
		request.ClusterTypes = setToInt64Slice(ctx, data.ClusterTypes)
	}

	if !data.ClusterGroups.IsNull() && !data.ClusterGroups.IsUnknown() {
		request.ClusterGroups = setToInt64Slice(ctx, data.ClusterGroups)
	}

	if !data.Clusters.IsNull() && !data.Clusters.IsUnknown() {
		request.Clusters = setToInt64Slice(ctx, data.Clusters)
	}

	if !data.TenantGroups.IsNull() && !data.TenantGroups.IsUnknown() {
		request.TenantGroups = setToInt64Slice(ctx, data.TenantGroups)
	}

	if !data.Tenants.IsNull() && !data.Tenants.IsUnknown() {
		request.Tenants = setToInt64Slice(ctx, data.Tenants)
	}

	if !data.Tags.IsNull() && !data.Tags.IsUnknown() {
		request.Tags = utils.SetToStringSlice(ctx, data.Tags)
	}

	data.setOwner(ctx, r.client, &request.Owner, types.StringNull(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Creating config context", map[string]interface{}{
		"name": data.Name.ValueString(),
	})

	result, httpResp, err := r.client.ExtrasAPI.ExtrasConfigContextsCreate(ctx).
		ConfigContextRequest(*request).Execute()
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating config context",
			utils.FormatAPIError("create config context", err, httpResp),
		)
		return
	}

	// Map response to state
	mapConfigContextResponseToModel(ctx, result, &data)
	tflog.Trace(ctx, "Created config context", map[string]interface{}{
		"id":   data.ID.ValueString(),
		"name": data.Name.ValueString(),
	})
	configContextProfile.recordApplied(ctx, req.Config, resp.Private, &resp.Diagnostics)
	data.ownerApplied(ctx, result.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *ConfigContextResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data ConfigContextResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Store state tags for filter-to-owned pattern
	stateTags := data.Tags

	id, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid ID", fmt.Sprintf("Could not parse ID %s: %s", data.ID.ValueString(), err))
		return
	}
	tflog.Debug(ctx, "Reading config context", map[string]interface{}{
		"id": id,
	})

	result, httpResp, err := r.client.ExtrasAPI.ExtrasConfigContextsRetrieve(ctx, id).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, func() {
			tflog.Warn(ctx, "Config context not found, removing from state", map[string]interface{}{
				"id": id,
			})
			utils.RemoveMissingResource(ctx, req, resp)
		}) {
			return
		}
		resp.Diagnostics.AddError(
			"Error reading config context",
			utils.FormatAPIError("read config context", err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "read config context", httpResp, http.StatusOK) {
		return
	}

	// Map response to state
	priorProfile := data.Profile
	mapConfigContextResponseToModel(ctx, result, &data)
	configContextProfile.recordRead(ctx, priorProfile, data.Profile, resp.Private, &resp.Diagnostics)

	// Populate tags filtered to owned fields only (preserves null/empty distinction)
	// ConfigContext exposes tags as []string (slugs) via go-netbox, not nested tag objects.
	// The helpers expect []netbox.NestedTag, so we map the slug slice directly here.
	if utils.IsSet(stateTags) {
		// Tags are in state (owned) - populate from API
		if len(result.Tags) > 0 {
			data.Tags = utils.TagsSlugToSet(ctx, result.Tags)
		} else {
			data.Tags = types.SetValueMust(types.StringType, []attr.Value{})
		}
	} else {
		// Tags not in state (not owned) - preserve null
		data.Tags = types.SetNull(types.StringType)
	}

	data.ownerRead(ctx, result.Owner, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *ConfigContextResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var state, plan ConfigContextResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Store plan tags for filter-to-owned pattern
	planTags := plan.Tags

	id, err := utils.ParseID(plan.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid ID", fmt.Sprintf("Could not parse ID %s: %s", plan.ID.ValueString(), err))
		return
	}

	// Parse the JSON data
	var jsonData interface{}
	if err := json.Unmarshal([]byte(plan.Data.ValueString()), &jsonData); err != nil {
		resp.Diagnostics.AddError("Invalid JSON Data", fmt.Sprintf("Could not parse JSON data: %s", err))
		return
	}

	// Create the API request
	request := netbox.NewConfigContextRequest(plan.Name.ValueString(), jsonData)

	// Set optional fields
	utils.ApplyDescription(request, plan.Description)

	if !plan.Weight.IsNull() && !plan.Weight.IsUnknown() {
		weight, err := utils.SafeInt32FromValue(plan.Weight)
		if err != nil {
			resp.Diagnostics.AddError("Invalid value", fmt.Sprintf("Weight value overflow: %s", err))
			return
		}
		request.SetWeight(weight)
	}

	if !plan.IsActive.IsNull() && !plan.IsActive.IsUnknown() {
		isActive := plan.IsActive.ValueBool()
		request.SetIsActive(isActive)
	}

	configContextProfile.write(ctx, r.client, &request.Profile, plan.Profile, state.Profile, &resp.Diagnostics)

	// Set assignment criteria - for update, always set them (even if empty)
	request.Regions = setToInt64Slice(ctx, plan.Regions)
	request.SiteGroups = setToInt64Slice(ctx, plan.SiteGroups)
	request.Sites = setToInt64Slice(ctx, plan.Sites)
	request.Locations = setToInt64Slice(ctx, plan.Locations)
	request.DeviceTypes = setToInt64Slice(ctx, plan.DeviceTypes)
	request.Roles = setToInt64Slice(ctx, plan.Roles)
	request.Platforms = setToInt64Slice(ctx, plan.Platforms)
	request.ClusterTypes = setToInt64Slice(ctx, plan.ClusterTypes)
	request.ClusterGroups = setToInt64Slice(ctx, plan.ClusterGroups)
	request.Clusters = setToInt64Slice(ctx, plan.Clusters)
	request.TenantGroups = setToInt64Slice(ctx, plan.TenantGroups)
	request.Tenants = setToInt64Slice(ctx, plan.Tenants)

	// Apply tags with merge-aware handling (manual since ConfigContext uses []string not []NestedTag)
	if utils.IsSet(plan.Tags) {
		request.Tags = utils.SetToStringSlice(ctx, plan.Tags)
	}

	tflog.Debug(ctx, "Updating config context", map[string]interface{}{
		"id":   id,
		"name": plan.Name.ValueString(),
	})

	plan.setOwner(ctx, r.client, &request.Owner, state.Owner, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	// PUT would reset a profile that was assigned outside Terraform; see partialUpdate.
	patch := netbox.PatchedConfigContextRequest{AdditionalProperties: partialUpdate(request, &resp.Diagnostics)}
	if resp.Diagnostics.HasError() {
		return
	}
	result, httpResp, err := r.client.ExtrasAPI.ExtrasConfigContextsPartialUpdate(ctx, id).PatchedConfigContextRequest(patch).Execute()

	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating config context",
			utils.FormatAPIError("update config context", err, httpResp),
		)
		return
	}

	// Map response to plan model
	mapConfigContextResponseToModel(ctx, result, &plan)

	// Populate tags filtered to owned fields only
	// ConfigContext uses []string tags, so we handle manually instead of using PopulateTagsFromAPI
	if utils.IsSet(planTags) {
		// Tags are in plan (owned) - populate from API
		if len(result.Tags) > 0 {
			plan.Tags = utils.TagsSlugToSet(ctx, result.Tags)
		} else {
			plan.Tags = types.SetValueMust(types.StringType, []attr.Value{})
		}
	} else {
		// Tags not in plan (not owned) - preserve null
		plan.Tags = types.SetNull(types.StringType)
	}

	tflog.Trace(ctx, "Updated config context", map[string]interface{}{
		"id":   plan.ID.ValueString(),
		"name": plan.Name.ValueString(),
	})
	configContextProfile.recordApplied(ctx, req.Config, resp.Private, &resp.Diagnostics)
	plan.ownerApplied(ctx, result.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ConfigContextResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data ConfigContextResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid ID", fmt.Sprintf("Could not parse ID %s: %s", data.ID.ValueString(), err))
		return
	}
	tflog.Debug(ctx, "Deleting config context", map[string]interface{}{
		"id": id,
	})

	httpResp, err := r.client.ExtrasAPI.ExtrasConfigContextsDestroy(ctx, id).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		// If the resource was already deleted (404), consider it a success
		if utils.HandleNotFound(httpResp, func() {
			tflog.Debug(ctx, "Config context already deleted", map[string]interface{}{"id": id})
		}) {
			return
		}
		resp.Diagnostics.AddError(
			"Error deleting config context",
			utils.FormatAPIError("delete config context", err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "delete config context", httpResp, http.StatusNoContent) {
		return
	}
	tflog.Trace(ctx, "Deleted config context", map[string]interface{}{
		"id": id,
	})
}

func (r *ConfigContextResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	utils.ImportStatePassthroughIDWithValidation(ctx, req, resp, path.Root("id"), true)
	id, err := utils.ParseID(req.ID)
	if err != nil {
		return // reported above
	}
	configContext, httpResp, err := r.client.ExtrasAPI.ExtrasConfigContextsRetrieve(ctx, id).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if !utils.HandleNotFound(httpResp, nil) { // Read reports a missing object.
			resp.Diagnostics.AddError("Error importing config context", utils.FormatAPIError("read config context", err, httpResp))
		}
		return
	}
	// Read leaves out tags that aren't in the state.
	if len(configContext.Tags) > 0 {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("tags"), utils.TagsSlugToSet(ctx, configContext.Tags))...)
	}
}

// Helper function to convert types.Set of Int64 to []int64.
func setToInt64Slice(ctx context.Context, set types.Set) []int64 {
	if set.IsNull() || set.IsUnknown() {
		return []int64{}
	}
	var int64Values []int64
	set.ElementsAs(ctx, &int64Values, false)
	return int64Values
}

// Helper function to map API response to model.
func mapConfigContextResponseToModel(ctx context.Context, result *netbox.ConfigContext, data *ConfigContextResourceModel) {
	data.ID = types.StringValue(fmt.Sprintf("%d", result.GetId()))
	data.Name = types.StringValue(result.GetName())

	// Optional fields
	if result.HasDescription() && result.GetDescription() != "" {
		data.Description = types.StringValue(result.GetDescription())
	} else {
		data.Description = types.StringNull()
	}

	if result.HasWeight() {
		data.Weight = types.Int64Value(int64(result.GetWeight()))
	} else {
		data.Weight = types.Int64Value(1000) // Default
	}

	if result.HasIsActive() {
		data.IsActive = types.BoolValue(result.GetIsActive())
	} else {
		data.IsActive = types.BoolValue(true) // Default
	}

	if profile := result.Profile.Get(); profile != nil {
		data.Profile = utils.UpdateReferenceAttribute(data.Profile, profile.GetName(), "", profile.GetId())
	} else {
		data.Profile = types.StringNull()
	}

	// Data field - serialize JSON back to string
	// We need to normalize the JSON to match what the API returns (compact format)
	// to avoid drift when user provides formatted JSON
	if result.Data != nil {
		jsonBytes, err := json.Marshal(result.GetData())
		if err == nil {
			// Check if the user's current value, when normalized, matches the API value
			currentNormalized := normalizeJSON(data.Data.ValueString())
			apiNormalized := string(jsonBytes)

			// If they're semantically equal, preserve user's original formatting
			if currentNormalized == apiNormalized {
				// Keep the user's original value (with their formatting)
				// data.Data stays as-is
			} else {
				// Values differ, use the API's version
				data.Data = types.StringValue(apiNormalized)
			}
		}
	}

	// Assignment criteria - convert from response objects to ID sets
	data.Regions = regionsToSet(ctx, result.Regions)
	data.SiteGroups = siteGroupsToSet(ctx, result.SiteGroups)
	data.Sites = sitesToSet(ctx, result.Sites)
	data.Locations = locationsToSet(ctx, result.Locations)
	data.DeviceTypes = deviceTypesToSet(ctx, result.DeviceTypes)
	data.Roles = rolesToSet(ctx, result.Roles)
	data.Platforms = platformsToSet(ctx, result.Platforms)
	data.ClusterTypes = clusterTypesToSet(ctx, result.ClusterTypes)
	data.ClusterGroups = clusterGroupsToSet(ctx, result.ClusterGroups)
	data.Clusters = clustersToSet(ctx, result.Clusters)
	data.TenantGroups = tenantGroupsToSet(ctx, result.TenantGroups)
	data.Tenants = tenantsToSet(ctx, result.Tenants)

	// Note: Tags are populated using filter-to-owned pattern in Read() and Update()
}

// Helper functions to convert API response arrays to types.Set.
func regionsToSet(ctx context.Context, regions []netbox.BriefRegion) types.Set {
	if len(regions) == 0 {
		return types.SetNull(types.Int64Type)
	}
	values := make([]int64, len(regions))
	for i, r := range regions {
		values[i] = r.GetId()
	}
	set, _ := types.SetValueFrom(ctx, types.Int64Type, values)
	return set
}

func siteGroupsToSet(ctx context.Context, siteGroups []netbox.BriefSiteGroup) types.Set {
	if len(siteGroups) == 0 {
		return types.SetNull(types.Int64Type)
	}
	values := make([]int64, len(siteGroups))
	for i, sg := range siteGroups {
		values[i] = sg.GetId()
	}
	set, _ := types.SetValueFrom(ctx, types.Int64Type, values)
	return set
}

func sitesToSet(ctx context.Context, sites []netbox.BriefSite) types.Set {
	if len(sites) == 0 {
		return types.SetNull(types.Int64Type)
	}
	values := make([]int64, len(sites))
	for i, s := range sites {
		values[i] = s.GetId()
	}
	set, _ := types.SetValueFrom(ctx, types.Int64Type, values)
	return set
}

func locationsToSet(ctx context.Context, locations []netbox.BriefLocation) types.Set {
	if len(locations) == 0 {
		return types.SetNull(types.Int64Type)
	}
	values := make([]int64, len(locations))
	for i, l := range locations {
		values[i] = l.GetId()
	}
	set, _ := types.SetValueFrom(ctx, types.Int64Type, values)
	return set
}

func deviceTypesToSet(ctx context.Context, deviceTypes []netbox.BriefDeviceType) types.Set {
	if len(deviceTypes) == 0 {
		return types.SetNull(types.Int64Type)
	}
	values := make([]int64, len(deviceTypes))
	for i, dt := range deviceTypes {
		values[i] = dt.GetId()
	}
	set, _ := types.SetValueFrom(ctx, types.Int64Type, values)
	return set
}

func rolesToSet(ctx context.Context, roles []netbox.BriefDeviceRole) types.Set {
	if len(roles) == 0 {
		return types.SetNull(types.Int64Type)
	}
	values := make([]int64, len(roles))
	for i, r := range roles {
		values[i] = r.GetId()
	}
	set, _ := types.SetValueFrom(ctx, types.Int64Type, values)
	return set
}

func platformsToSet(ctx context.Context, platforms []netbox.BriefPlatform) types.Set {
	if len(platforms) == 0 {
		return types.SetNull(types.Int64Type)
	}
	values := make([]int64, len(platforms))
	for i, p := range platforms {
		values[i] = p.GetId()
	}
	set, _ := types.SetValueFrom(ctx, types.Int64Type, values)
	return set
}

func clusterTypesToSet(ctx context.Context, clusterTypes []netbox.BriefClusterType) types.Set {
	if len(clusterTypes) == 0 {
		return types.SetNull(types.Int64Type)
	}
	values := make([]int64, len(clusterTypes))
	for i, ct := range clusterTypes {
		values[i] = ct.GetId()
	}
	set, _ := types.SetValueFrom(ctx, types.Int64Type, values)
	return set
}

func clusterGroupsToSet(ctx context.Context, clusterGroups []netbox.BriefClusterGroup) types.Set {
	if len(clusterGroups) == 0 {
		return types.SetNull(types.Int64Type)
	}
	values := make([]int64, len(clusterGroups))
	for i, cg := range clusterGroups {
		values[i] = cg.GetId()
	}
	set, _ := types.SetValueFrom(ctx, types.Int64Type, values)
	return set
}

func clustersToSet(ctx context.Context, clusters []netbox.BriefCluster) types.Set {
	if len(clusters) == 0 {
		return types.SetNull(types.Int64Type)
	}
	values := make([]int64, len(clusters))
	for i, c := range clusters {
		values[i] = c.GetId()
	}
	set, _ := types.SetValueFrom(ctx, types.Int64Type, values)
	return set
}

func tenantGroupsToSet(ctx context.Context, tenantGroups []netbox.BriefTenantGroup) types.Set {
	if len(tenantGroups) == 0 {
		return types.SetNull(types.Int64Type)
	}
	values := make([]int64, len(tenantGroups))
	for i, tg := range tenantGroups {
		values[i] = tg.GetId()
	}
	set, _ := types.SetValueFrom(ctx, types.Int64Type, values)
	return set
}

func tenantsToSet(ctx context.Context, tenants []netbox.BriefTenant) types.Set {
	if len(tenants) == 0 {
		return types.SetNull(types.Int64Type)
	}
	values := make([]int64, len(tenants))
	for i, t := range tenants {
		values[i] = t.GetId()
	}
	set, _ := types.SetValueFrom(ctx, types.Int64Type, values)
	return set
}
