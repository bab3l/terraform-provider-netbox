// Package resources provides Terraform resource implementations for NetBox objects.
package resources

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/choices"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	"github.com/bab3l/terraform-provider-netbox/internal/planmodifiers"
	nbschema "github.com/bab3l/terraform-provider-netbox/internal/schema"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/bab3l/terraform-provider-netbox/internal/validators"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// Ensure provider defined types fully satisfy framework interfaces.
var (
	_ resource.Resource                = &EventRuleResource{}
	_ resource.ResourceWithConfigure   = &EventRuleResource{}
	_ resource.ResourceWithImportState = &EventRuleResource{}
	_ resource.ResourceWithIdentity    = &EventRuleResource{}
	_ resource.ResourceWithModifyPlan  = &EventRuleResource{}
)

// NewEventRuleResource returns a new resource implementing the event rule resource.
func NewEventRuleResource() resource.Resource {
	return &EventRuleResource{}
}

// EventRuleResource defines the resource implementation.
type EventRuleResource struct {
	ownedResource
}

// EventRuleResourceModel describes the resource data model.
type EventRuleResourceModel struct {
	ID               types.String `tfsdk:"id"`
	Name             types.String `tfsdk:"name"`
	ObjectTypes      types.Set    `tfsdk:"object_types"`
	EventTypes       types.Set    `tfsdk:"event_types"`
	Enabled          types.Bool   `tfsdk:"enabled"`
	Conditions       types.String `tfsdk:"conditions"`
	ActionType       types.String `tfsdk:"action_type"`
	ActionObjectType types.String `tfsdk:"action_object_type"`
	ActionObjectID   types.String `tfsdk:"action_object_id"`
	Description      types.String `tfsdk:"description"`
	Tags             types.Set    `tfsdk:"tags"`
	CustomFields     types.Set    `tfsdk:"custom_fields"`
	OwnerModel
}

// Metadata returns the resource type name.
func (r *EventRuleResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_event_rule"
}

// Schema defines the schema for the resource.
func (r *EventRuleResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages an event rule in NetBox. Event rules define actions to be executed automatically when certain events occur on specific object types.",

		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The unique numeric ID of the event rule.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"name": nbschema.NameAttribute("event rule", 150),
			"object_types": schema.SetAttribute{
				MarkdownDescription: "The object types that this event rule applies to (e.g., `dcim.device`, `ipam.ipaddress`).",
				Required:            true,
				ElementType:         types.StringType,
			},
			"event_types": schema.SetAttribute{
				MarkdownDescription: "The types of events which will trigger this rule. Valid values: " + choices.List(netbox.AllowedEventRuleEventTypesValueEnumValues) + ".",
				Required:            true,
				ElementType:         types.StringType,
			},
			"enabled": schema.BoolAttribute{
				MarkdownDescription: "Whether the event rule is enabled. Defaults to `true`.",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
			},
			"conditions": schema.StringAttribute{
				MarkdownDescription: "A JSON object defining conditions which determine whether the event will be generated. Leave empty for no conditions.",
				Optional:            true,
				Validators:          []validator.String{validators.JSONObject()},
				PlanModifiers:       []planmodifier.String{planmodifiers.IgnoreJSONFormatting()},
			},
			"action_type": schema.StringAttribute{
				MarkdownDescription: "The type of action to execute. Valid values: " + choices.List(netbox.AllowedEventRuleActionTypeValueEnumValues) + ".",
				Required:            true,
				Validators: []validator.String{
					choices.OneOf(netbox.AllowedEventRuleActionTypeValueEnumValues),
				},
			},
			"action_object_type": schema.StringAttribute{
				MarkdownDescription: "The content type of the action object (e.g., `extras.webhook`, `extras.script`, `extras.notificationgroup`).",
				Required:            true,
			},
			"action_object_id": schema.StringAttribute{
				MarkdownDescription: "The ID of the action object (webhook, script, or notification group). NetBox 4.5 and later require it. On earlier releases, removing it from the configuration replaces the event rule.",
				Optional:            true,
				PlanModifiers: []planmodifier.String{
					// The provider never sends a null action_object_id, and NetBox
					// keeps the current one when an update leaves it out. A new
					// event rule is the only way to end up without one.
					stringplanmodifier.RequiresReplaceIf(
						func(_ context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
							resp.RequiresReplace = !req.StateValue.IsNull() && req.PlanValue.IsNull()
						},
						"Replaces the event rule when the action object is removed.",
						"Replaces the event rule when the action object is removed.",
					),
				},
			},
		},
	}

	// Add description attribute
	maps.Copy(resp.Schema.Attributes, nbschema.DescriptionOnlyAttributes("event rule"))

	// Add tags and custom fields
	resp.Schema.Attributes["tags"] = nbschema.TagsSlugAttribute()
	resp.Schema.Attributes["owner"] = ownerAttribute()
	resp.Schema.Attributes["custom_fields"] = nbschema.CustomFieldsAttribute()
}

func (r *EventRuleResource) IdentitySchema(ctx context.Context, req resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = nbschema.ImportIdentityWithCustomFieldsSchema()
}

// Configure adds the provider configured client to the resource.
func (r *EventRuleResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// ModifyPlan reports a missing action_object_id at plan time where NetBox
// requires one. It leaves an unchanged event rule alone: a rule created without
// an action object before NetBox was upgraded to 4.5 still plans no changes.
func (r *EventRuleResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	r.requireOwner(ctx, req, resp)
	if req.Plan.Raw.IsNull() || req.Plan.Raw.Equal(req.State.Raw) {
		return
	}
	attribute := path.Root("action_object_id")
	var actionObjectID types.String
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, attribute, &actionObjectID)...)
	if resp.Diagnostics.HasError() || !actionObjectID.IsNull() {
		return
	}
	// With an unknown version, let NetBox decide: an earlier release accepts it.
	server, known := netboxversion.Of(r.client)
	if !known || !netboxversion.Supports(r.client, netboxversion.RequiredEventRuleAction) {
		return
	}
	resp.Diagnostics.AddAttributeError(
		attribute,
		"Missing action_object_id",
		fmt.Sprintf("NetBox %s and later require action_object_id, the ID of the webhook, script or notification group that the event rule runs. "+
			"The NetBox server runs %s. Set action_object_id, or remove the event rule if it is no longer needed.",
			netboxversion.RequiredEventRuleAction.Since(), server),
	)
}

// Create creates the resource.
func (r *EventRuleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data EventRuleResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Creating event rule", map[string]interface{}{
		"name": data.Name.ValueString(),
	})

	// Extract object types
	var objectTypes []string
	resp.Diagnostics.Append(data.ObjectTypes.ElementsAs(ctx, &objectTypes, false)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Extract event types
	var eventTypeStrings []string
	resp.Diagnostics.Append(data.EventTypes.ElementsAs(ctx, &eventTypeStrings, false)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Convert event type strings to the proper type
	eventTypes := make([]netbox.EventRuleEventTypesValue, len(eventTypeStrings))
	for i, et := range eventTypeStrings {
		eventTypes[i] = netbox.EventRuleEventTypesValue(et)
	}

	// Build the request
	request := netbox.NewWritableEventRuleRequest(
		objectTypes,
		data.Name.ValueString(),
		eventTypes,
		netbox.EventRuleActionTypeValue(data.ActionType.ValueString()),
	)
	request.SetActionObjectType(data.ActionObjectType.ValueString())

	// Set optional fields
	if !data.Enabled.IsNull() && !data.Enabled.IsUnknown() {
		enabled := data.Enabled.ValueBool()
		request.Enabled = &enabled
	}

	setEventRuleConditions(request, data.Conditions, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	if utils.IsSet(data.ActionObjectID) {
		actionObjectID, err := utils.ParseID(data.ActionObjectID.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Invalid Action Object ID", fmt.Sprintf("Action Object ID must be a number, got: %s", data.ActionObjectID.ValueString()))
			return
		}
		request.ActionObjectId = *netbox.NewNullableInt64(&actionObjectID)
	}

	// Apply description
	utils.ApplyDescription(request, data.Description)

	// Store plan values for filter-to-owned pattern
	planTags := data.Tags
	planCustomFields := data.CustomFields

	// Apply tags and custom fields
	utils.ApplyTagsFromSlugs(ctx, r.client, request, data.Tags, &resp.Diagnostics)
	utils.ApplyCustomFields(ctx, request, data.CustomFields, &resp.Diagnostics)
	data.setOwner(ctx, r.client, &request.Owner, types.StringNull(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Create the event rule
	result, httpResp, err := r.client.ExtrasAPI.ExtrasEventRulesCreate(ctx).
		WritableEventRuleRequest(*request).Execute()
	if err != nil {
		resp.Diagnostics.AddError("Error Creating Event Rule",
			utils.FormatAPIError("create event rule", err, httpResp))
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "create event rule", httpResp, http.StatusCreated) {
		return
	}

	// Map the response to state
	r.mapToState(ctx, result, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Apply filter-to-owned pattern for tags
	data.Tags = utils.PopulateTagsSlugFilteredToOwned(ctx, result.HasTags(), result.GetTags(), planTags)
	data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, planCustomFields, result.GetCustomFields(), &resp.Diagnostics)
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(data.ID.ValueString()), data.CustomFields, &resp.Diagnostics)
	tflog.Debug(ctx, "Created event rule", map[string]interface{}{
		"id": data.ID.ValueString(),
	})
	data.ownerApplied(ctx, result.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Read refreshes the Terraform state with the latest data.
func (r *EventRuleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data EventRuleResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Preserve original tags/custom_fields from state for potential restoration
	originalTags := data.Tags
	originalCustomFields := data.CustomFields

	id, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid ID", fmt.Sprintf("ID must be a number, got: %s", data.ID.ValueString()))
		return
	}
	result, httpResp, err := r.client.ExtrasAPI.ExtrasEventRulesRetrieve(ctx, id).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, func() {
			tflog.Debug(ctx, "Event rule not found, removing from state", map[string]interface{}{"id": id})
			utils.RemoveMissingResource(ctx, req, resp)
		}) {
			return
		}
		resp.Diagnostics.AddError("Error Reading Event Rule",
			utils.FormatAPIError(fmt.Sprintf("read event rule ID %d", id), err, httpResp))
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "read event rule", httpResp, http.StatusOK) {
		return
	}
	r.mapToState(ctx, result, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Apply filter-to-owned pattern for tags
	data.Tags = utils.PopulateTagsSlugFilteredToOwned(ctx, result.HasTags(), result.GetTags(), originalTags)
	data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, originalCustomFields, result.GetCustomFields(), &resp.Diagnostics)

	// If custom_fields was null or empty before (not managed or explicitly cleared),
	// restore that state after mapping.
	// This prevents Terraform from trying to manage fields that aren't in the configuration.
	if originalCustomFields.IsNull() || (utils.IsSet(originalCustomFields) && len(originalCustomFields.Elements()) == 0) {
		tflog.Debug(ctx, "Custom fields unmanaged/cleared, preserving original state during Read", map[string]interface{}{
			"was_null":  originalCustomFields.IsNull(),
			"was_empty": !originalCustomFields.IsNull() && len(originalCustomFields.Elements()) == 0,
		})
		data.CustomFields = originalCustomFields
	}
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(data.ID.ValueString()), data.CustomFields, &resp.Diagnostics)

	data.ownerRead(ctx, result.Owner, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update updates the resource.
func (r *EventRuleResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	// Read BOTH state and plan for merge-aware custom fields
	var state, plan EventRuleResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := utils.ParseID(plan.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid ID", fmt.Sprintf("ID must be a number, got: %s", plan.ID.ValueString()))
		return
	}
	tflog.Debug(ctx, "Updating event rule", map[string]interface{}{
		"id":   id,
		"name": plan.Name.ValueString(),
	})

	// Extract object types
	var objectTypes []string
	resp.Diagnostics.Append(plan.ObjectTypes.ElementsAs(ctx, &objectTypes, false)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Extract event types
	var eventTypeStrings []string
	resp.Diagnostics.Append(plan.EventTypes.ElementsAs(ctx, &eventTypeStrings, false)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Convert event type strings to the proper type
	eventTypes := make([]netbox.EventRuleEventTypesValue, len(eventTypeStrings))
	for i, et := range eventTypeStrings {
		eventTypes[i] = netbox.EventRuleEventTypesValue(et)
	}

	// Build the request
	request := netbox.NewWritableEventRuleRequest(
		objectTypes,
		plan.Name.ValueString(),
		eventTypes,
		netbox.EventRuleActionTypeValue(plan.ActionType.ValueString()),
	)
	request.SetActionObjectType(plan.ActionObjectType.ValueString())

	// Set optional fields (same as Create)
	if !plan.Enabled.IsNull() && !plan.Enabled.IsUnknown() {
		enabled := plan.Enabled.ValueBool()
		request.Enabled = &enabled
	}

	setEventRuleConditions(request, plan.Conditions, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	if utils.IsSet(plan.ActionObjectID) {
		actionObjectID, err := utils.ParseID(plan.ActionObjectID.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Invalid Action Object ID", fmt.Sprintf("Action Object ID must be a number, got: %s", plan.ActionObjectID.ValueString()))
			return
		}
		request.ActionObjectId = *netbox.NewNullableInt64(&actionObjectID)
	}

	// Apply description
	utils.ApplyDescription(request, plan.Description)

	// Apply tags - merge-aware: use plan if provided, else use state
	if utils.IsSet(plan.Tags) {
		utils.ApplyTagsFromSlugs(ctx, r.client, request, plan.Tags, &resp.Diagnostics)
	} else if utils.IsSet(state.Tags) {
		utils.ApplyTagsFromSlugs(ctx, r.client, request, state.Tags, &resp.Diagnostics)
	}
	utils.ApplyCustomFieldsWithMerge(ctx, request, plan.CustomFields, state.CustomFields, &resp.Diagnostics)
	plan.setOwner(ctx, r.client, &request.Owner, state.Owner, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Store plan tags/customfields for filter-to-owned population
	planTags := plan.Tags
	planCustomFields := plan.CustomFields

	// Update the event rule
	result, httpResp, err := r.client.ExtrasAPI.ExtrasEventRulesUpdate(ctx, id).
		WritableEventRuleRequest(*request).Execute()
	if err != nil {
		resp.Diagnostics.AddError("Error Updating Event Rule",
			utils.FormatAPIError(fmt.Sprintf("update event rule ID %d", id), err, httpResp))
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "update event rule", httpResp, http.StatusOK) {
		return
	}

	// Map the response to state
	plan.Tags = planTags
	plan.CustomFields = planCustomFields
	r.mapToState(ctx, result, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Apply filter-to-owned pattern for tags
	plan.Tags = utils.PopulateTagsSlugFilteredToOwned(ctx, result.HasTags(), result.GetTags(), planTags)
	plan.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, planCustomFields, result.GetCustomFields(), &resp.Diagnostics)
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(plan.ID.ValueString()), plan.CustomFields, &resp.Diagnostics)

	plan.ownerApplied(ctx, result.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete deletes the resource.
func (r *EventRuleResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data EventRuleResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid ID", fmt.Sprintf("ID must be a number, got: %s", data.ID.ValueString()))
		return
	}

	tflog.Debug(ctx, "Deleting event rule", map[string]interface{}{"id": id})

	httpResp, err := r.client.ExtrasAPI.ExtrasEventRulesDestroy(ctx, id).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError("Error Deleting Event Rule",
			utils.FormatAPIError(fmt.Sprintf("delete event rule ID %d", id), err, httpResp))
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "delete event rule", httpResp, http.StatusNoContent) {
		return
	}
}

// ImportState imports the resource state.
func (r *EventRuleResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if parsed, ok := utils.ParseImportIdentityCustomFields(ctx, req.Identity, &resp.Diagnostics); ok {
		if resp.Diagnostics.HasError() {
			return
		}
		if parsed.ID == "" {
			resp.Diagnostics.AddError("Invalid import identity", "Identity id must be provided")
			return
		}

		id, err := utils.ParseID(parsed.ID)
		if err != nil {
			resp.Diagnostics.AddError("Invalid ID", fmt.Sprintf("ID must be a number, got: %s", parsed.ID))
			return
		}
		result, httpResp, err := r.client.ExtrasAPI.ExtrasEventRulesRetrieve(ctx, id).Execute()
		defer utils.CloseResponseBody(httpResp)
		if err != nil {
			resp.Diagnostics.AddError("Error importing event rule",
				utils.FormatAPIError(fmt.Sprintf("read event rule ID %d", id), err, httpResp))
			return
		}
		if !utils.ValidateStatusCode(&resp.Diagnostics, "import event rule", httpResp, http.StatusOK) {
			return
		}

		var data EventRuleResourceModel
		if parsed.HasCustomFields {
			if len(parsed.CustomFields) == 0 {
				data.CustomFields = types.SetValueMust(utils.GetCustomFieldsAttributeType().ElemType, []attr.Value{})
			} else {
				ownedSet, setDiags := types.SetValueFrom(ctx, utils.GetCustomFieldsAttributeType().ElemType, parsed.CustomFields)
				resp.Diagnostics.Append(setDiags...)
				if resp.Diagnostics.HasError() {
					return
				}
				data.CustomFields = ownedSet
			}
		} else {
			data.CustomFields = types.SetNull(utils.GetCustomFieldsAttributeType().ElemType)
		}

		r.mapToState(ctx, result, &data, &resp.Diagnostics)
		if resp.Diagnostics.HasError() {
			return
		}
		data.Tags = utils.PopulateTagsSlugFromAPI(ctx, result.HasTags(), result.GetTags(), data.Tags)
		if parsed.HasCustomFields {
			data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, data.CustomFields, result.GetCustomFields(), &resp.Diagnostics)
		} else {
			data.CustomFields = types.SetNull(utils.GetCustomFieldsAttributeType().ElemType)
		}
		if resp.Diagnostics.HasError() {
			return
		}

		if resp.Identity != nil {
			listValue, listDiags := types.ListValueFrom(ctx, types.StringType, parsed.CustomFieldItems)
			resp.Diagnostics.Append(listDiags...)
			if resp.Diagnostics.HasError() {
				return
			}
			resp.Diagnostics.Append(resp.Identity.Set(ctx, &utils.ImportIdentityCustomFieldsModel{
				ID:           types.StringValue(parsed.ID),
				CustomFields: listValue,
			})...)
		}

		resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
		return
	}

	importObject(ctx, "event rule", func(ctx context.Context, id int64) (*netbox.EventRule, *http.Response, error) {
		return r.client.ExtrasAPI.ExtrasEventRulesRetrieve(ctx, id).Execute()
	}, req, resp)
}

// setEventRuleConditions sends the conditions as a JSON object, or an explicit
// null when there are none, because NetBox keeps the current ones otherwise.
func setEventRuleConditions(request *netbox.WritableEventRuleRequest, conditions types.String, diags *diag.Diagnostics) {
	if conditions.IsUnknown() {
		return
	}
	if conditions.ValueString() == "" {
		// go-netbox leaves out a nil Conditions.
		utils.SetLegacyField(&request.AdditionalProperties, "conditions", nil)
		return
	}
	var object map[string]any
	if err := json.Unmarshal([]byte(conditions.ValueString()), &object); err != nil {
		diags.AddAttributeError(path.Root("conditions"), "Invalid conditions", fmt.Sprintf("conditions must be a JSON object: %s", err))
		return
	}
	request.Conditions = object
}

// mapToState maps the API response to the Terraform state.
func (r *EventRuleResource) mapToState(ctx context.Context, result *netbox.EventRule, data *EventRuleResourceModel, diags *diag.Diagnostics) {
	data.ID = types.StringValue(fmt.Sprintf("%d", result.GetId()))
	data.Name = types.StringValue(result.GetName())

	// Map object types
	objectTypesValue, objDiags := types.SetValueFrom(ctx, types.StringType, result.GetObjectTypes())
	diags.Append(objDiags...)
	data.ObjectTypes = objectTypesValue

	// Map event types
	eventTypesRaw := result.GetEventTypes()
	eventTypeStrings := make([]string, len(eventTypesRaw))
	for i, et := range eventTypesRaw {
		eventTypeStrings[i] = string(et)
	}
	eventTypesValue, etDiags := types.SetValueFrom(ctx, types.StringType, eventTypeStrings)
	diags.Append(etDiags...)
	data.EventTypes = eventTypesValue

	// Map enabled
	if result.HasEnabled() {
		data.Enabled = types.BoolValue(result.GetEnabled())
	} else {
		data.Enabled = types.BoolValue(true)
	}

	// Map conditions
	conditions := utils.ConditionsFromAPI(result.GetConditions())
	if conditions != nil || data.Conditions.ValueString() != "" || data.Conditions.IsUnknown() {
		value, err := utils.JSONFromAPI(conditions, data.Conditions)
		if err != nil {
			diags.AddError("Failed to serialize conditions", fmt.Sprintf("Unable to serialize conditions to JSON: %s", err))
			return
		}
		data.Conditions = value
	} // else both have no conditions: keep null or "" as configured

	// Map action type - always present (not optional)
	actionType := result.GetActionType()
	data.ActionType = types.StringValue(string(actionType.GetValue()))

	// Map action object type
	data.ActionObjectType = types.StringValue(result.GetActionObjectType())

	// Map action object ID
	if result.HasActionObjectId() {
		actionObjID, ok := result.GetActionObjectIdOk()
		if ok && actionObjID != nil {
			data.ActionObjectID = utils.WholeNumberFromAPI(*actionObjID, data.ActionObjectID)
		} else {
			data.ActionObjectID = types.StringNull()
		}
	} else {
		data.ActionObjectID = types.StringNull()
	}

	// Map description
	if result.HasDescription() && result.GetDescription() != "" {
		data.Description = types.StringValue(result.GetDescription())
	} else {
		data.Description = types.StringNull()
	}

	// Tags and custom fields are handled in Create/Read/Update methods using filter-to-owned pattern.
}
