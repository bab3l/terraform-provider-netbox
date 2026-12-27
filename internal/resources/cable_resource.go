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
	"github.com/hashicorp/terraform-plugin-framework-validators/float64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// Ensure provider defined types fully satisfy framework interfaces.
var _ resource.Resource = &CableResource{}
var _ resource.ResourceWithImportState = &CableResource{}
var _ resource.ResourceWithIdentity = &CableResource{}

func NewCableResource() resource.Resource {
	return &CableResource{}
}

// CableResource defines the resource implementation.
type CableResource struct {
	ownedResource
}

// CableResourceModel describes the resource data model.
type CableResourceModel struct {
	ID            types.String  `tfsdk:"id"`
	ATerminations types.List    `tfsdk:"a_terminations"`
	BTerminations types.List    `tfsdk:"b_terminations"`
	Type          types.String  `tfsdk:"type"`
	Status        types.String  `tfsdk:"status"`
	Tenant        types.String  `tfsdk:"tenant"`
	Bundle        types.String  `tfsdk:"bundle"`
	Label         types.String  `tfsdk:"label"`
	Color         types.String  `tfsdk:"color"`
	Length        types.Float64 `tfsdk:"length"`
	LengthUnit    types.String  `tfsdk:"length_unit"`
	Description   types.String  `tfsdk:"description"`
	Comments      types.String  `tfsdk:"comments"`
	Tags          types.Set     `tfsdk:"tags"`
	CustomFields  types.Set     `tfsdk:"custom_fields"`
	OwnerModel
}

// TerminationModel represents a cable termination point.
type TerminationModel struct {
	ObjectType types.String `tfsdk:"object_type"`
	ObjectID   types.Int64  `tfsdk:"object_id"`
}

func (r *CableResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cable"
}

func (r *CableResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	terminationNestedObject := schema.NestedAttributeObject{
		Attributes: map[string]schema.Attribute{
			"object_type": schema.StringAttribute{
				MarkdownDescription: "Content type of the termination object. Common values: `dcim.interface`, `dcim.frontport`, `dcim.rearport`, `dcim.powerport`, `dcim.poweroutlet`, `dcim.consoleport`, `dcim.consoleserverport`, `circuits.circuittermination`.",
				Required:            true,
			},
			"object_id": schema.Int64Attribute{
				MarkdownDescription: "ID of the termination object.",
				Required:            true,
			},
		},
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a cable connection between two endpoints in Netbox. Cables represent physical connections between interfaces, ports, or circuit terminations.",
		Attributes: map[string]schema.Attribute{
			"id": nbschema.IDAttribute("cable"),
			"a_terminations": schema.ListNestedAttribute{
				MarkdownDescription: "A-side termination points for this cable. Each termination specifies an object type and ID.",
				Required:            true,
				NestedObject:        terminationNestedObject,
			},
			"b_terminations": schema.ListNestedAttribute{
				MarkdownDescription: "B-side termination points for this cable. Each termination specifies an object type and ID.",
				Required:            true,
				NestedObject:        terminationNestedObject,
			},
			"type": schema.StringAttribute{
				MarkdownDescription: "Type of cable. Valid values: " + choices.List(netbox.AllowedCableTypeValueEnumValues) + ".",
				Optional:            true,
				Validators: []validator.String{
					choices.OneOf(netbox.AllowedCableTypeValueEnumValues, ""),
				},
			},
			"status": schema.StringAttribute{
				MarkdownDescription: "Connection status. Valid values: " + choices.List(netbox.AllowedCableStatusValueEnumValues) + ". Defaults to `connected`.",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("connected"),
				Validators: []validator.String{
					choices.OneOf(netbox.AllowedCableStatusValueEnumValues),
				},
			},
			"bundle": cableBundle.reference("ID or name of the cable bundle this cable belongs to."),
			"tenant": nbschema.ReferenceAttributeWithDiffSuppress("tenant", "ID of the tenant that owns this cable."),
			"label": schema.StringAttribute{
				MarkdownDescription: "Physical label attached to the cable.",
				Optional:            true,
				Validators: []validator.String{
					stringvalidator.LengthAtMost(100),
				},
			},
			"color": nbschema.ColorAttribute("cable"),
			"length": schema.Float64Attribute{
				MarkdownDescription: "Length of the cable.",
				Optional:            true,
				Validators: []validator.Float64{
					float64validator.AtLeast(0),
				},
			},
			"length_unit": schema.StringAttribute{
				MarkdownDescription: "Unit for cable length. Valid values: " + choices.List(netbox.AllowedCableLengthUnitValueEnumValues) + ".",
				Optional:            true,
				Validators: []validator.String{
					choices.OneOf(netbox.AllowedCableLengthUnitValueEnumValues, ""),
				},
			},
		},
	}

	// Add description and comments attributes
	maps.Copy(resp.Schema.Attributes, nbschema.CommonDescriptiveAttributes("cable"))

	// Add metadata attributes (slug list tags, custom_fields)
	resp.Schema.Attributes["tags"] = nbschema.TagsSlugAttribute()
	resp.Schema.Attributes["owner"] = ownerAttribute()
	resp.Schema.Attributes["custom_fields"] = nbschema.CustomFieldsAttribute()
}

var cableBundle = newLaterAttribute("bundle", netboxversion.CableBundles)

var _ resource.ResourceWithModifyPlan = &CableResource{}

// ModifyPlan refuses attributes that the NetBox release doesn't have.
func (r *CableResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	r.requireOwner(ctx, req, resp)
	cableBundle.requireRelease(ctx, r.client, req, resp)
}

func (r *CableResource) IdentitySchema(ctx context.Context, req resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = nbschema.ImportIdentityWithCustomFieldsSchema()
}

func (r *CableResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *CableResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data CableResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Debug(ctx, "Creating cable resource")

	// Build the request
	cableRequest := netbox.NewWritableCableRequest()

	// Set A terminations
	aTerminations, diags := r.parseTerminations(ctx, data.ATerminations)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	cableRequest.ATerminations = aTerminations

	// Set B terminations
	bTerminations, diags := r.parseTerminations(ctx, data.BTerminations)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	cableRequest.BTerminations = bTerminations

	// Set optional fields
	if !data.Type.IsNull() && !data.Type.IsUnknown() && data.Type.ValueString() != "" {
		cableType := netbox.CableTypeValue(data.Type.ValueString())
		cableRequest.Type = *netbox.NewNullableCableTypeValue(&cableType)
	}

	if !data.Status.IsNull() && !data.Status.IsUnknown() {
		status := netbox.CableStatusValue(data.Status.ValueString())
		cableRequest.Status = &status
	}

	if !data.Tenant.IsNull() && !data.Tenant.IsUnknown() {
		tenant, tenantDiags := netboxlookup.LookupTenant(ctx, r.client, data.Tenant.ValueString())
		resp.Diagnostics.Append(tenantDiags...)
		if resp.Diagnostics.HasError() {
			return
		}
		cableRequest.Tenant = *netbox.NewNullableInt64(tenant)
	}

	if !data.Label.IsNull() && !data.Label.IsUnknown() {
		label := data.Label.ValueString()
		cableRequest.Label = &label
	}

	if !data.Color.IsNull() && !data.Color.IsUnknown() {
		color := data.Color.ValueString()
		cableRequest.Color = &color
	}

	if !data.Length.IsNull() && !data.Length.IsUnknown() {
		length := data.Length.ValueFloat64()
		cableRequest.Length = *netbox.NewNullableFloat64(&length)
	}

	if !data.LengthUnit.IsNull() && !data.LengthUnit.IsUnknown() && data.LengthUnit.ValueString() != "" {
		lengthUnit := netbox.CableLengthUnitValue(data.LengthUnit.ValueString())
		cableRequest.LengthUnit = *netbox.NewNullableCableLengthUnitValue(&lengthUnit)
	}

	setReference(ctx, r.client, &cableRequest.Bundle, data.Bundle, types.StringNull(), netboxlookup.LookupCableBundle, &resp.Diagnostics)

	// Set common fields (description, comments, tags, custom_fields)
	utils.ApplyDescription(cableRequest, data.Description)
	utils.ApplyComments(cableRequest, data.Comments)
	utils.ApplyTagsFromSlugs(ctx, r.client, cableRequest, data.Tags, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	utils.ApplyCustomFields(ctx, cableRequest, data.CustomFields, &resp.Diagnostics)
	data.setOwner(ctx, r.client, &cableRequest.Owner, types.StringNull(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Create the cable
	result, httpResp, err := r.client.DcimAPI.DcimCablesCreate(ctx).WritableCableRequest(*cableRequest).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating cable",
			utils.FormatAPIError("create cable", err, httpResp),
		)
		return
	}

	// Map response to state
	resp.Diagnostics.Append(r.mapResponseToState(ctx, result, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Trace(ctx, "Created cable resource", map[string]interface{}{"id": data.ID.ValueString()})
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(data.ID.ValueString()), data.CustomFields, &resp.Diagnostics)
	cableBundle.recordApplied(ctx, req.Config, resp.Private, &resp.Diagnostics)
	data.ownerApplied(ctx, result.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *CableResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data CableResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid ID", fmt.Sprintf("Could not parse cable ID: %s", err))
		return
	}

	tflog.Debug(ctx, "Reading cable resource", map[string]interface{}{"id": id})
	result, httpResp, err := r.client.DcimAPI.DcimCablesRetrieve(ctx, id).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, func() {
			tflog.Debug(ctx, "Cable not found, removing from state", map[string]interface{}{"id": id})
			utils.RemoveMissingResource(ctx, req, resp)
		}) {
			return
		}
		resp.Diagnostics.AddError(
			"Error reading cable",
			utils.FormatAPIError("read cable", err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "read cable", httpResp, http.StatusOK) {
		return
	}

	prior := data.Bundle
	resp.Diagnostics.Append(r.mapResponseToState(ctx, result, &data)...)
	cableBundle.recordRead(ctx, prior, data.Bundle, resp.Private, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(data.ID.ValueString()), data.CustomFields, &resp.Diagnostics)
	data.ownerRead(ctx, result.Owner, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *CableResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var state, data CableResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid ID", fmt.Sprintf("Could not parse cable ID: %s", err))
		return
	}
	tflog.Debug(ctx, "Updating cable resource", map[string]interface{}{"id": id})

	// Build the request
	cableRequest := netbox.NewWritableCableRequest()

	// Set A terminations
	aTerminations, diags := r.parseTerminations(ctx, data.ATerminations)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	cableRequest.ATerminations = aTerminations

	// Set B terminations
	bTerminations, diags := r.parseTerminations(ctx, data.BTerminations)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	cableRequest.BTerminations = bTerminations

	// Set optional fields
	if !data.Type.IsNull() && !data.Type.IsUnknown() && data.Type.ValueString() != "" {
		cableType := netbox.CableTypeValue(data.Type.ValueString())
		cableRequest.Type = *netbox.NewNullableCableTypeValue(&cableType)
	} else if data.Type.IsNull() || (!data.Type.IsUnknown() && data.Type.ValueString() == "") {
		// Send empty string to clear
		empty := netbox.CableTypeValue("")
		cableRequest.Type = *netbox.NewNullableCableTypeValue(&empty)
	}

	if !data.Status.IsNull() && !data.Status.IsUnknown() {
		status := netbox.CableStatusValue(data.Status.ValueString())
		cableRequest.Status = &status
	} else if data.Status.IsNull() {
		// Default to connected if removed
		status := netbox.CABLESTATUSVALUE_CONNECTED
		cableRequest.Status = &status
	}

	if !data.Tenant.IsNull() && !data.Tenant.IsUnknown() {
		tenant, tenantDiags := netboxlookup.LookupTenant(ctx, r.client, data.Tenant.ValueString())
		resp.Diagnostics.Append(tenantDiags...)
		if resp.Diagnostics.HasError() {
			return
		}
		cableRequest.Tenant = *netbox.NewNullableInt64(tenant)
	} else if data.Tenant.IsNull() {
		cableRequest.SetTenantNil()
	}

	if !data.Label.IsNull() && !data.Label.IsUnknown() {
		label := data.Label.ValueString()
		cableRequest.Label = &label
	} else if data.Label.IsNull() {
		cableRequest.SetLabel("")
	}

	if !data.Color.IsNull() && !data.Color.IsUnknown() {
		color := data.Color.ValueString()
		cableRequest.Color = &color
	} else if data.Color.IsNull() {
		// Send empty string to clear
		empty := ""
		cableRequest.Color = &empty
	}

	if !data.Length.IsNull() && !data.Length.IsUnknown() {
		length := data.Length.ValueFloat64()
		cableRequest.Length = *netbox.NewNullableFloat64(&length)
	} else {
		cableRequest.Length = *netbox.NewNullableFloat64(nil)
	}

	if !data.LengthUnit.IsNull() && !data.LengthUnit.IsUnknown() && data.LengthUnit.ValueString() != "" {
		lengthUnit := netbox.CableLengthUnitValue(data.LengthUnit.ValueString())
		cableRequest.LengthUnit = *netbox.NewNullableCableLengthUnitValue(&lengthUnit)
	} else {
		cableRequest.LengthUnit = *netbox.NewNullableCableLengthUnitValue(nil)
	}

	setReference(ctx, r.client, &cableRequest.Bundle, data.Bundle, state.Bundle, netboxlookup.LookupCableBundle, &resp.Diagnostics)

	// Set common fields (description, comments, tags, custom_fields) with merge-aware custom fields
	utils.ApplyDescription(cableRequest, data.Description)
	utils.ApplyComments(cableRequest, data.Comments)
	if !data.Tags.IsNull() && !data.Tags.IsUnknown() {
		utils.ApplyTagsFromSlugs(ctx, r.client, cableRequest, data.Tags, &resp.Diagnostics)
	} else if !state.Tags.IsNull() && !state.Tags.IsUnknown() {
		utils.ApplyTagsFromSlugs(ctx, r.client, cableRequest, state.Tags, &resp.Diagnostics)
	}
	if resp.Diagnostics.HasError() {
		return
	}
	utils.ApplyCustomFieldsWithMerge(ctx, cableRequest, data.CustomFields, state.CustomFields, &resp.Diagnostics)
	data.setOwner(ctx, r.client, &cableRequest.Owner, state.Owner, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Update the cable
	// PUT would reset bundle (NetBox 4.7); see partialUpdate.
	patch := netbox.PatchedWritableCableRequest{AdditionalProperties: partialUpdate(cableRequest, &resp.Diagnostics)}
	if resp.Diagnostics.HasError() {
		return
	}
	result, httpResp, err := r.client.DcimAPI.DcimCablesPartialUpdate(ctx, id).PatchedWritableCableRequest(patch).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating cable",
			utils.FormatAPIError("update cable", err, httpResp),
		)
		return
	}

	// Map response to state
	resp.Diagnostics.Append(r.mapResponseToState(ctx, result, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Trace(ctx, "Updated cable resource", map[string]interface{}{"id": data.ID.ValueString()})
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(data.ID.ValueString()), data.CustomFields, &resp.Diagnostics)
	cableBundle.recordApplied(ctx, req.Config, resp.Private, &resp.Diagnostics)
	data.ownerApplied(ctx, result.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *CableResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data CableResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid ID", fmt.Sprintf("Could not parse cable ID: %s", err))
		return
	}
	tflog.Debug(ctx, "Deleting cable resource", map[string]interface{}{"id": id})
	httpResp, err := r.client.DcimAPI.DcimCablesDestroy(ctx, id).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, func() {
			tflog.Debug(ctx, "Cable already deleted", map[string]interface{}{"id": id})
		}) {
			return
		}
		resp.Diagnostics.AddError(
			"Error deleting cable",
			utils.FormatAPIError("delete cable", err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "delete cable", httpResp, http.StatusNoContent) {
		return
	}
	tflog.Trace(ctx, "Deleted cable resource", map[string]interface{}{"id": id})
}

func (r *CableResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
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
			resp.Diagnostics.AddError(
				"Invalid cable ID",
				fmt.Sprintf("Cable ID must be a number, got: %s", parsed.ID),
			)
			return
		}

		cable, httpResp, err := r.client.DcimAPI.DcimCablesRetrieve(ctx, id).Execute()
		defer utils.CloseResponseBody(httpResp)
		if err != nil {
			resp.Diagnostics.AddError(
				"Error importing cable",
				utils.FormatAPIError("read cable", err, httpResp),
			)
			return
		}

		var data CableResourceModel
		data.Tags = utils.PopulateTagsSlugFromAPI(ctx, cable.HasTags(), cable.GetTags(), data.Tags)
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

		resp.Diagnostics.Append(r.mapResponseToState(ctx, cable, &data)...)
		data.Bundle = types.StringNull() // Read adds it, and records that Terraform didn't set it.
		if resp.Diagnostics.HasError() {
			return
		}
		if parsed.HasCustomFields {
			data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, data.CustomFields, cable.GetCustomFields(), &resp.Diagnostics)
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

	importObject(ctx, "cable", func(ctx context.Context, id int64) (*netbox.Cable, *http.Response, error) {
		return r.client.DcimAPI.DcimCablesRetrieve(ctx, id).Execute()
	}, req, resp)
}

// parseTerminations converts Terraform termination list to API format.
func (r *CableResource) parseTerminations(ctx context.Context, terminations types.List) ([]netbox.GenericObjectRequest, diag.Diagnostics) {
	var diags diag.Diagnostics
	if terminations.IsNull() || terminations.IsUnknown() {
		return nil, diags
	}
	var models []TerminationModel
	diags.Append(terminations.ElementsAs(ctx, &models, false)...)
	if diags.HasError() {
		return nil, diags
	}
	result := make([]netbox.GenericObjectRequest, len(models))
	for i, m := range models {
		result[i] = *netbox.NewGenericObjectRequest(
			m.ObjectType.ValueString(),
			m.ObjectID.ValueInt64(),
		)
	}
	return result, diags
}

// mapResponseToState maps API response to Terraform state.
func (r *CableResource) mapResponseToState(ctx context.Context, result *netbox.Cable, data *CableResourceModel) diag.Diagnostics {
	var diags diag.Diagnostics
	data.ID = types.StringValue(fmt.Sprintf("%d", result.GetId()))

	// Map A terminations
	if result.HasATerminations() {
		aTerms, d := r.mapTerminationsToState(ctx, result.GetATerminations())
		diags.Append(d...)
		data.ATerminations = aTerms
	}

	// Map B terminations
	if result.HasBTerminations() {
		bTerms, d := r.mapTerminationsToState(ctx, result.GetBTerminations())
		diags.Append(d...)
		data.BTerminations = bTerms
	}

	// Type
	if result.HasType() && result.GetType() != "" {
		data.Type = types.StringValue(string(result.GetType()))
	} else {
		data.Type = types.StringNull()
	}

	// Status
	if result.HasStatus() {
		status := result.GetStatus()
		data.Status = types.StringValue(string(status.GetValue()))
	} else {
		data.Status = types.StringNull()
	}

	// Tenant - preserve user's input format
	if result.HasTenant() && result.GetTenant().Id != 0 {
		tenant := result.GetTenant()
		data.Tenant = utils.UpdateReferenceAttribute(data.Tenant, tenant.GetName(), tenant.GetSlug(), tenant.GetId())
	} else {
		data.Tenant = types.StringNull()
	}

	// Bundle
	bundle := result.Bundle.Get()
	data.Bundle = utils.UpdateOptionalReferenceAttribute(data.Bundle, bundle != nil, bundle.GetName(), "", bundle.GetId())

	// Label
	if result.HasLabel() && result.GetLabel() != "" {
		data.Label = types.StringValue(result.GetLabel())
	} else {
		data.Label = types.StringNull()
	}

	// Color
	if result.HasColor() && result.GetColor() != "" {
		data.Color = types.StringValue(result.GetColor())
	} else {
		data.Color = types.StringNull()
	}

	// Length
	if result.HasLength() && result.GetLength() != 0 {
		data.Length = types.Float64Value(result.GetLength())
	} else {
		data.Length = types.Float64Null()
	}

	// Length unit
	if result.HasLengthUnit() {
		lengthUnit := result.GetLengthUnit()
		if lengthUnit.GetValue() != "" {
			data.LengthUnit = types.StringValue(string(lengthUnit.GetValue()))
		} else {
			data.LengthUnit = types.StringNull()
		}
	} else {
		data.LengthUnit = types.StringNull()
	}

	// Description
	if result.HasDescription() && result.GetDescription() != "" {
		data.Description = types.StringValue(result.GetDescription())
	} else {
		data.Description = types.StringNull()
	}

	// Comments
	if result.HasComments() && result.GetComments() != "" {
		data.Comments = types.StringValue(result.GetComments())
	} else {
		data.Comments = types.StringNull()
	}

	// Tags (slug list)
	data.Tags = utils.PopulateTagsSlugFilteredToOwned(ctx, result.HasTags(), result.GetTags(), data.Tags)

	// Custom fields
	if result.HasCustomFields() && len(result.GetCustomFields()) > 0 {
		var existingModels []utils.CustomFieldModel
		if !data.CustomFields.IsNull() {
			diags.Append(data.CustomFields.ElementsAs(ctx, &existingModels, false)...)
		}
		customFields := utils.MapToCustomFieldModels(result.GetCustomFields(), existingModels)
		customFieldsValue, d := types.SetValueFrom(ctx, utils.GetCustomFieldsAttributeType().ElemType, customFields)
		diags.Append(d...)
		data.CustomFields = customFieldsValue
	} else {
		data.CustomFields = types.SetNull(utils.GetCustomFieldsAttributeType().ElemType)
	}
	return diags
}

// mapTerminationsToState converts API terminations to Terraform state.
func (r *CableResource) mapTerminationsToState(ctx context.Context, terminations []netbox.GenericObject) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	if len(terminations) == 0 {
		return types.ListNull(getTerminationObjectType()), diags
	}
	models := make([]TerminationModel, len(terminations))
	for i, t := range terminations {
		models[i] = TerminationModel{
			ObjectType: types.StringValue(t.GetObjectType()),
			ObjectID:   types.Int64Value(t.GetObjectId()),
		}
	}
	result, d := types.ListValueFrom(ctx, getTerminationObjectType(), models)
	diags.Append(d...)
	return result, diags
}

// getTerminationObjectType returns the Terraform object type for terminations.
func getTerminationObjectType() attr.Type {
	return types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"object_type": types.StringType,
			"object_id":   types.Int64Type,
		},
	}
}
