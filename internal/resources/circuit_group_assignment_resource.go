// Package resources contains Terraform resource implementations for the Netbox provider.

package resources

import (
	"context"
	"fmt"
	"maps"
	"net/http"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/choices"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxlookup"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	nbschema "github.com/bab3l/terraform-provider-netbox/internal/schema"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// Ensure provider defined types fully satisfy framework interfaces.
var _ resource.Resource = &CircuitGroupAssignmentResource{}
var _ resource.ResourceWithImportState = &CircuitGroupAssignmentResource{}

func NewCircuitGroupAssignmentResource() resource.Resource {
	return &CircuitGroupAssignmentResource{}
}

var (
	_ resource.ResourceWithConfigValidators = &CircuitGroupAssignmentResource{}
	_ resource.ResourceWithModifyPlan       = &CircuitGroupAssignmentResource{}
)

// circuitGroupMember is what a circuit group assignment adds to the group.
// NetBox 4.2 replaced circuit with member_type and member_id.
var circuitGroupMember = objectReference{
	typeAttribute: "member_type",
	idAttribute:   "member_id",
	capability:    netboxversion.CircuitGroupMembers,
	aliases: []referenceAlias{
		{attribute: "circuit_id", objectType: "circuits.circuit", nameField: "cid", lookup: netboxlookup.LookupCircuit},
	},
}

// CircuitGroupAssignmentResource defines the resource implementation.
type CircuitGroupAssignmentResource struct {
	client *netbox.APIClient
}

// CircuitGroupAssignmentResourceModel describes the resource data model.
type CircuitGroupAssignmentResourceModel struct {
	ID           types.String `tfsdk:"id"`
	Group        types.String `tfsdk:"group_id"`
	Circuit      types.String `tfsdk:"circuit_id"`
	MemberType   types.String `tfsdk:"member_type"`
	MemberID     types.Int64  `tfsdk:"member_id"`
	Priority     types.String `tfsdk:"priority"`
	Tags         types.Set    `tfsdk:"tags"`
	CustomFields types.Set    `tfsdk:"custom_fields"`
}

func (r *CircuitGroupAssignmentResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_circuit_group_assignment"
}

func (r *CircuitGroupAssignmentResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a circuit group assignment in Netbox. A circuit group assignment links a circuit or virtual circuit to a circuit group with an optional priority.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The unique identifier of the circuit group assignment.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"group_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The ID of the circuit group to assign the member to.",
			},
			"member_type": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "The type of object to assign to the group. Valid values: `circuits.circuit`, `circuits.virtualcircuit`. Must be used together with `member_id`. Requires NetBox 4.2 or later.",
				Validators: []validator.String{
					stringvalidator.OneOf("circuits.circuit", "circuits.virtualcircuit"),
				},
			},
			"member_id": schema.Int64Attribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "The ID of the circuit or virtual circuit to assign to the group. Must be used together with `member_type`. Requires NetBox 4.2 or later.",
			},
			"circuit_id": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "The ID or CID of the circuit to assign to the group. **Deprecated:** use `member_type = \"circuits.circuit\"` and `member_id` instead. Conflicts with `member_type`.",
				DeprecationMessage:  "Use member_type = \"circuits.circuit\" and member_id instead. circuit_id will be removed in version 0.3 of the provider.",
			},
			"priority": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "The priority of this member within the group. Valid values are: " + choices.List(netbox.AllowedCircuitGroupAssignmentPriorityValueEnumValues) + ".",
				Validators: []validator.String{
					choices.OneOf(netbox.AllowedCircuitGroupAssignmentPriorityValueEnumValues, ""),
				},
			},
		},
	}

	// Add common metadata attributes (tags, custom_fields)
	maps.Copy(resp.Schema.Attributes, nbschema.CommonMetadataAttributes())
}

// ConfigValidators requires exactly one way of naming the member.
func (r *CircuitGroupAssignmentResource) ConfigValidators(ctx context.Context) []resource.ConfigValidator {
	return circuitGroupMember.configValidators()
}

// ModifyPlan plans the member attributes that the configuration leaves out.
func (r *CircuitGroupAssignmentResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	circuitGroupMember.modifyPlan(ctx, req, resp)
}

func (r *CircuitGroupAssignmentResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *CircuitGroupAssignmentResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data CircuitGroupAssignmentResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Look up group by ID or slug
	circuitGroup, groupDiags := netboxlookup.LookupCircuitGroup(ctx, r.client, data.Group.ValueString())
	resp.Diagnostics.Append(groupDiags...)
	if resp.Diagnostics.HasError() {
		return
	}

	memberType, memberID := r.resolveMember(ctx, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Debug(ctx, "Creating circuit group assignment", map[string]interface{}{
		"group_id":    circuitGroup.GetSlug(),
		"member_type": memberType,
		"member_id":   memberID,
	})

	// Build the API request
	assignmentRequest := netbox.NewWritableCircuitGroupAssignmentRequest(circuitGroup.GetId(), memberType, memberID)

	// Set priority if provided
	if !data.Priority.IsNull() && !data.Priority.IsUnknown() && data.Priority.ValueString() != "" {
		priority := netbox.CircuitGroupAssignmentPriorityValue(data.Priority.ValueString())
		assignmentRequest.Priority = *netbox.NewNullableCircuitGroupAssignmentPriorityValue(&priority)
	}

	// Handle tags
	utils.ApplyTags(ctx, assignmentRequest, data.Tags, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Call the API to create the circuit group assignment
	assignment, httpResp, err := r.client.CircuitsAPI.CircuitsCircuitGroupAssignmentsCreate(ctx).
		WritableCircuitGroupAssignmentRequest(*assignmentRequest).
		Execute()
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating circuit group assignment",
			utils.FormatAPIError("create circuit group assignment", err, httpResp),
		)
		return
	}

	// Map response to state
	r.mapResponseToState(ctx, assignment, &data, &resp.Diagnostics)
	tflog.Debug(ctx, "Created circuit group assignment", map[string]interface{}{
		"id": assignment.GetId(),
	})
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *CircuitGroupAssignmentResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data CircuitGroupAssignmentResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Parse the ID
	id, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Invalid ID format",
			fmt.Sprintf("Could not parse circuit group assignment ID '%s': %s", data.ID.ValueString(), err),
		)
		return
	}
	tflog.Debug(ctx, "Reading circuit group assignment", map[string]interface{}{
		"id": id,
	})

	// Call the API to read the circuit group assignment
	assignment, httpResp, err := r.client.CircuitsAPI.CircuitsCircuitGroupAssignmentsRetrieve(ctx, id).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		// Check if resource was deleted outside of Terraform
		if utils.HandleNotFound(httpResp, func() {
			tflog.Debug(ctx, "Circuit group assignment not found, removing from state", map[string]interface{}{
				"id": id,
			})
			resp.State.RemoveResource(ctx)
		}) {
			return
		}
		resp.Diagnostics.AddError(
			"Error reading circuit group assignment",
			utils.FormatAPIError("read circuit group assignment", err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "read circuit group assignment", httpResp, http.StatusOK) {
		return
	}

	// Map response to state
	r.mapResponseToState(ctx, assignment, &data, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *CircuitGroupAssignmentResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var state, data CircuitGroupAssignmentResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Parse the ID
	id, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Invalid ID format",
			fmt.Sprintf("Could not parse circuit group assignment ID '%s': %s", data.ID.ValueString(), err),
		)
		return
	}

	// Look up group by ID or slug
	circuitGroup, groupDiags := netboxlookup.LookupCircuitGroup(ctx, r.client, data.Group.ValueString())
	resp.Diagnostics.Append(groupDiags...)
	if resp.Diagnostics.HasError() {
		return
	}

	memberType, memberID := r.resolveMember(ctx, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Debug(ctx, "Updating circuit group assignment", map[string]interface{}{
		"id":          id,
		"group_id":    circuitGroup.GetSlug(),
		"member_type": memberType,
		"member_id":   memberID,
	})

	// Build the API request
	assignmentRequest := netbox.NewWritableCircuitGroupAssignmentRequest(circuitGroup.GetId(), memberType, memberID)

	// Set priority - use empty string to clear
	if !data.Priority.IsNull() && !data.Priority.IsUnknown() && data.Priority.ValueString() != "" {
		priority := netbox.CircuitGroupAssignmentPriorityValue(data.Priority.ValueString())
		assignmentRequest.Priority = *netbox.NewNullableCircuitGroupAssignmentPriorityValue(&priority)
	} else {
		emptyPriority := netbox.CircuitGroupAssignmentPriorityValue("")
		assignmentRequest.Priority = *netbox.NewNullableCircuitGroupAssignmentPriorityValue(&emptyPriority)
	}

	// Handle tags - merge-aware
	if !data.Tags.IsNull() && !data.Tags.IsUnknown() {
		utils.ApplyTags(ctx, assignmentRequest, data.Tags, &resp.Diagnostics)
	} else if !state.Tags.IsNull() && !state.Tags.IsUnknown() {
		utils.ApplyTags(ctx, assignmentRequest, state.Tags, &resp.Diagnostics)
	}
	if resp.Diagnostics.HasError() {
		return
	}

	// Call the API to update the circuit group assignment
	assignment, httpResp, err := r.client.CircuitsAPI.CircuitsCircuitGroupAssignmentsUpdate(ctx, id).
		WritableCircuitGroupAssignmentRequest(*assignmentRequest).
		Execute()
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating circuit group assignment",
			utils.FormatAPIError("update circuit group assignment", err, httpResp),
		)
		return
	}

	// Map response to state
	r.mapResponseToState(ctx, assignment, &data, &resp.Diagnostics)
	tflog.Debug(ctx, "Updated circuit group assignment", map[string]interface{}{
		"id": id,
	})
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *CircuitGroupAssignmentResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data CircuitGroupAssignmentResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Parse the ID
	id, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Invalid ID format",
			fmt.Sprintf("Could not parse circuit group assignment ID '%s': %s", data.ID.ValueString(), err),
		)
		return
	}
	tflog.Debug(ctx, "Deleting circuit group assignment", map[string]interface{}{
		"id": id,
	})

	// Call the API to delete the circuit group assignment
	httpResp, err := r.client.CircuitsAPI.CircuitsCircuitGroupAssignmentsDestroy(ctx, id).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		// Ignore 404 errors (resource already deleted)
		if utils.HandleNotFound(httpResp, func() {
			tflog.Debug(ctx, "Circuit group assignment already deleted", map[string]interface{}{
				"id": id,
			})
		}) {
			return
		}
		resp.Diagnostics.AddError(
			"Error deleting circuit group assignment",
			utils.FormatAPIError("delete circuit group assignment", err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "delete circuit group assignment", httpResp, http.StatusNoContent) {
		return
	}
	tflog.Debug(ctx, "Deleted circuit group assignment", map[string]interface{}{
		"id": id,
	})
}

func (r *CircuitGroupAssignmentResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id, err := utils.ParseID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError(
			"Invalid ID format",
			fmt.Sprintf("Could not parse circuit group assignment ID '%s': %s", req.ID, err),
		)
		return
	}
	tflog.Debug(ctx, "Importing circuit group assignment", map[string]interface{}{
		"id": id,
	})

	// Call the API to read the circuit group assignment
	assignment, httpResp, err := r.client.CircuitsAPI.CircuitsCircuitGroupAssignmentsRetrieve(ctx, id).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error importing circuit group assignment",
			utils.FormatAPIError("import circuit group assignment", err, httpResp),
		)
		return
	}

	// Create a new model and map the response
	var data CircuitGroupAssignmentResourceModel
	r.mapResponseToState(ctx, assignment, &data, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// resolveMember returns the type and ID of the planned member.
func (r *CircuitGroupAssignmentResource) resolveMember(ctx context.Context, data *CircuitGroupAssignmentResourceModel, diags *diag.Diagnostics) (string, int64) {
	return circuitGroupMember.resolve(ctx, r.client, objectReferenceValues{
		objectType: data.MemberType,
		id:         data.MemberID,
		aliases:    []types.String{data.Circuit},
	}, diags)
}

// mapResponseToState maps a CircuitGroupAssignment API response to the Terraform state model.
func (r *CircuitGroupAssignmentResource) mapResponseToState(ctx context.Context, assignment *netbox.CircuitGroupAssignment, data *CircuitGroupAssignmentResourceModel, diags *diag.Diagnostics) {
	data.ID = types.StringValue(fmt.Sprintf("%d", assignment.GetId()))

	// Group (required field) - preserve user's input format
	// The nested group carries no slug, but the group may be configured by slug:
	// when the configured value isn't the group's name or ID, look it up and keep
	// it if it still resolves to this group.
	group := assignment.GetGroup()
	groupSlug := ""
	if current := data.Group.ValueString(); utils.IsSet(data.Group) && current != group.GetName() && current != fmt.Sprintf("%d", group.GetId()) {
		if found, lookupDiags := netboxlookup.LookupCircuitGroup(ctx, r.client, current); !lookupDiags.HasError() && found.GetId() == group.GetId() {
			groupSlug = found.GetSlug()
		}
	}
	data.Group = utils.UpdateReferenceAttribute(data.Group, group.GetName(), groupSlug, group.GetId())

	// Member (required) - preserve user's input format of circuit_id
	member := circuitGroupMember.fromAPI(assignment.GetMemberType(), assignment.GetMemberId(), assignment.GetMember(), []types.String{data.Circuit})
	data.MemberType = member.objectType
	data.MemberID = member.id
	data.Circuit = member.aliases[0]

	// Priority
	if assignment.HasPriority() && assignment.Priority != nil {
		priority := assignment.GetPriority()
		if priority.Value != nil && string(*priority.Value) != "" {
			data.Priority = types.StringValue(string(*priority.Value))
		} else {
			data.Priority = types.StringNull()
		}
	} else {
		data.Priority = types.StringNull()
	}

	// Populate tags using unified helper
	data.Tags = utils.PopulateTagsFromAPI(ctx, assignment.HasTags(), assignment.GetTags(), data.Tags, diags)
	if diags.HasError() {
		return
	}

	// Custom fields - circuit group assignments don't have custom fields in the response
	data.CustomFields = types.SetNull(utils.GetCustomFieldsAttributeType().ElemType)
}
