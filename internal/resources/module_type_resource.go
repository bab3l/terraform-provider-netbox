// Package resources provides Terraform resource implementations for NetBox objects.

package resources

import (
	"context"
	"fmt"
	"maps"
	"net/http"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/choices"
	lookup "github.com/bab3l/terraform-provider-netbox/internal/netboxlookup"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	nbschema "github.com/bab3l/terraform-provider-netbox/internal/schema"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework-validators/float64validator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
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
var (
	_ resource.Resource                = &ModuleTypeResource{}
	_ resource.ResourceWithConfigure   = &ModuleTypeResource{}
	_ resource.ResourceWithImportState = &ModuleTypeResource{}
	_ resource.ResourceWithIdentity    = &ModuleTypeResource{}
	_ resource.ResourceWithModifyPlan  = &ModuleTypeResource{}
)

var moduleTypeBayTypes = newLaterAttribute("module_bay_types", netboxversion.ModuleBayTypes)

// NewModuleTypeResource returns a new resource implementing the module type resource.
func NewModuleTypeResource() resource.Resource {
	return &ModuleTypeResource{}
}

// ModuleTypeResource defines the resource implementation.
type ModuleTypeResource struct {
	ownedResource
}

// ModuleTypeResourceModel describes the resource data model.
type ModuleTypeResourceModel struct {
	ID             types.String  `tfsdk:"id"`
	Manufacturer   types.String  `tfsdk:"manufacturer"`
	Model          types.String  `tfsdk:"model"`
	PartNumber     types.String  `tfsdk:"part_number"`
	ModuleBayTypes types.Set     `tfsdk:"module_bay_types"`
	Airflow        types.String  `tfsdk:"airflow"`
	CoolingMethod  types.String  `tfsdk:"cooling_method"`
	Profile        types.String  `tfsdk:"profile"`
	Attributes     types.String  `tfsdk:"attributes"`
	Weight         types.Float64 `tfsdk:"weight"`
	WeightUnit     types.String  `tfsdk:"weight_unit"`
	Description    types.String  `tfsdk:"description"`
	Comments       types.String  `tfsdk:"comments"`
	Tags           types.Set     `tfsdk:"tags"`
	CustomFields   types.Set     `tfsdk:"custom_fields"`
	OwnerModel
}

// Metadata returns the resource type name.
func (r *ModuleTypeResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_module_type"
}

// Schema defines the schema for the resource.
func (r *ModuleTypeResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a module type in NetBox. Module types define hardware module specifications (model, manufacturer, etc.) that can be instantiated as modules within devices.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The unique numeric ID of the module type.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"manufacturer": nbschema.RequiredReferenceAttributeWithDiffSuppress("manufacturer", "The manufacturer of the module type (ID or slug)."),
			"model": schema.StringAttribute{
				MarkdownDescription: "The model name/number of the module type.",
				Required:            true,
			},
			"module_bay_types": moduleTypeBayTypes.idSet("IDs of the module bay types (`netbox_module_bay_type`) this module type fits in. A module bay that has module bay types too only accepts it when they have one in common."),
			"part_number": schema.StringAttribute{
				MarkdownDescription: "Discrete part number (optional).",
				Optional:            true,
			},
			"profile":    moduleTypeProfile.attribute("The module type profile (`netbox_module_type_profile`), by ID or name, that defines the `attributes` of this module type."),
			"attributes": moduleTypeAttributesAttribute(),
			"airflow": schema.StringAttribute{
				MarkdownDescription: "Airflow direction. Valid values: " + choices.ExtensibleList(netbox.AllowedModuleTypeAirflowValueEnumValues) + ".",
				Optional:            true,
			},
			"cooling_method": coolingMethodAttribute("How modules of this type are cooled."),
			"weight": schema.Float64Attribute{
				MarkdownDescription: "Weight of the module.",
				Optional:            true,
				Validators:          []validator.Float64{float64validator.AtLeast(0)},
			},
			"weight_unit": schema.StringAttribute{
				MarkdownDescription: "Unit for weight measurement. Valid values: " + choices.List(netbox.AllowedModuleTypeWeightUnitValueEnumValues) + ".",
				Optional:            true,
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "A description of the module type.",
				Optional:            true,
			},
		},
	}

	// Add common descriptive attributes (description, comments)
	maps.Copy(resp.Schema.Attributes, nbschema.CommonDescriptiveAttributes("module type"))

	// Add tags and custom fields
	resp.Schema.Attributes["tags"] = nbschema.TagsSlugAttribute()
	resp.Schema.Attributes["owner"] = ownerAttribute()
	resp.Schema.Attributes["custom_fields"] = nbschema.CustomFieldsAttribute()
}

// ModifyPlan refuses attributes that the NetBox release doesn't have.
func (r *ModuleTypeResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	r.requireOwner(ctx, req, resp)
	moduleTypeBayTypes.requireRelease(ctx, r.client, req, resp)
	coolingMethodManaged.requireRelease(ctx, r.client, req, resp)
	planModuleTypeProfile(ctx, r.client, req, resp)
}

func (r *ModuleTypeResource) IdentitySchema(ctx context.Context, req resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = nbschema.ImportIdentityWithCustomFieldsSchema()
}

func (r *ModuleTypeResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// Create creates the resource.
func (r *ModuleTypeResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data ModuleTypeResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Lookup manufacturer
	manufacturer, diags := lookup.LookupManufacturer(ctx, r.client, data.Manufacturer.ValueString())
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Build request
	apiReq := netbox.NewWritableModuleTypeRequest(*manufacturer, data.Model.ValueString())

	// Set optional fields
	if !data.PartNumber.IsNull() && !data.PartNumber.IsUnknown() {
		apiReq.SetPartNumber(data.PartNumber.ValueString())
	}

	if !data.Airflow.IsNull() && !data.Airflow.IsUnknown() {
		airflow := netbox.ModuleTypeAirflowValue(data.Airflow.ValueString())
		apiReq.SetAirflow(airflow)
	}

	if !data.Weight.IsNull() && !data.Weight.IsUnknown() {
		apiReq.SetWeight(data.Weight.ValueFloat64())
	}

	if !data.WeightUnit.IsNull() && !data.WeightUnit.IsUnknown() {
		weightUnit := netbox.ModuleTypeWeightUnitValue(data.WeightUnit.ValueString())
		apiReq.SetWeightUnit(weightUnit)
	}

	setIDs(ctx, &apiReq.ModuleBayTypes, data.ModuleBayTypes, types.SetNull(types.Int64Type), &resp.Diagnostics)
	writeModuleTypeProfile(ctx, r.client, apiReq, &data, &ModuleTypeResourceModel{}, &resp.Diagnostics)
	if sendLater(data.CoolingMethod, types.StringNull()) {
		apiReq.CoolingMethod = *netbox.NewNullableModuleTypeCoolingMethodValue(coolingChoice[netbox.ModuleTypeCoolingMethodValue](data.CoolingMethod))
	}

	// Apply common fields (description, comments, tags, custom_fields)
	utils.ApplyDescription(apiReq, data.Description)
	utils.ApplyComments(apiReq, data.Comments)
	utils.ApplyTagsFromSlugs(ctx, r.client, apiReq, data.Tags, &resp.Diagnostics)
	utils.ApplyCustomFields(ctx, apiReq, data.CustomFields, &resp.Diagnostics)
	data.setOwner(ctx, r.client, &apiReq.Owner, types.StringNull(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Creating module type", map[string]interface{}{
		"manufacturer": data.Manufacturer.ValueString(),
		"model":        data.Model.ValueString(),
	})

	response, httpResp, err := r.client.DcimAPI.DcimModuleTypesCreate(ctx).WritableModuleTypeRequest(*apiReq).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating module type",
			utils.FormatAPIError(fmt.Sprintf("create module type %s", data.Model.ValueString()), err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "create module type", httpResp, http.StatusCreated) {
		return
	}

	// Map response to model
	r.mapResponseToModel(ctx, response, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(data.ID.ValueString()), data.CustomFields, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Trace(ctx, "Created module type", map[string]interface{}{
		"id":    data.ID.ValueString(),
		"model": data.Model.ValueString(),
	})
	moduleTypeBayTypes.recordApplied(ctx, req.Config, resp.Private, &resp.Diagnostics)
	coolingMethodManaged.recordApplied(ctx, req.Config, resp.Private, &resp.Diagnostics)
	moduleTypeProfile.recordApplied(ctx, req.Config, resp.Private, &resp.Diagnostics)
	moduleTypeAttributes.recordApplied(ctx, req.Config, resp.Private, &resp.Diagnostics)
	data.ownerApplied(ctx, response.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Read refreshes the resource state.
func (r *ModuleTypeResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data ModuleTypeResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	typeID, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Invalid Module Type ID",
			fmt.Sprintf("Module Type ID must be a number, got: %s", data.ID.ValueString()),
		)
		return
	}
	tflog.Debug(ctx, "Reading module type", map[string]interface{}{
		"id": typeID,
	})
	response, httpResp, err := r.client.DcimAPI.DcimModuleTypesRetrieve(ctx, typeID).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, func() { utils.RemoveMissingResource(ctx, req, resp) }) {
			return
		}
		resp.Diagnostics.AddError(
			"Error reading module type",
			utils.FormatAPIError(fmt.Sprintf("read module type ID %d", typeID), err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "read module type", httpResp, http.StatusOK) {
		return
	}

	// Map response to model
	prior := data.ModuleBayTypes
	priorCoolingMethod := data.CoolingMethod
	priorProfile, priorAttributes := data.Profile, data.Attributes
	r.mapResponseToModel(ctx, response, &data, &resp.Diagnostics)
	moduleTypeBayTypes.recordRead(ctx, prior, data.ModuleBayTypes, resp.Private, &resp.Diagnostics)
	coolingMethodManaged.recordRead(ctx, priorCoolingMethod, data.CoolingMethod, resp.Private, &resp.Diagnostics)
	moduleTypeProfile.recordRead(ctx, priorProfile, data.Profile, resp.Private, &resp.Diagnostics)
	moduleTypeAttributes.recordRead(ctx, priorAttributes, data.Attributes, resp.Private, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(data.ID.ValueString()), data.CustomFields, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	data.ownerRead(ctx, response.Owner, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update updates the resource.
func (r *ModuleTypeResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var state, data ModuleTypeResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	typeID, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Invalid Module Type ID",
			fmt.Sprintf("Module Type ID must be a number, got: %s", data.ID.ValueString()),
		)
		return
	}

	// Lookup manufacturer
	manufacturer, diags := lookup.LookupManufacturer(ctx, r.client, data.Manufacturer.ValueString())
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Build request
	apiReq := netbox.NewWritableModuleTypeRequest(*manufacturer, data.Model.ValueString())

	// Set optional fields
	if !data.PartNumber.IsNull() && !data.PartNumber.IsUnknown() {
		apiReq.SetPartNumber(data.PartNumber.ValueString())
	} else if data.PartNumber.IsNull() {
		// Clear when removed from config
		apiReq.SetPartNumber("")
	}

	if !data.Airflow.IsNull() && !data.Airflow.IsUnknown() {
		airflow := netbox.ModuleTypeAirflowValue(data.Airflow.ValueString())
		apiReq.SetAirflow(airflow)
	} else if data.Airflow.IsNull() {
		empty := netbox.ModuleTypeAirflowValue("")
		apiReq.SetAirflow(empty)
	}

	if !data.Weight.IsNull() && !data.Weight.IsUnknown() {
		apiReq.SetWeight(data.Weight.ValueFloat64())
	} else if data.Weight.IsNull() {
		apiReq.SetWeightNil()
	}

	if !data.WeightUnit.IsNull() && !data.WeightUnit.IsUnknown() {
		weightUnit := netbox.ModuleTypeWeightUnitValue(data.WeightUnit.ValueString())
		apiReq.SetWeightUnit(weightUnit)
	} else if data.WeightUnit.IsNull() {
		empty := netbox.ModuleTypeWeightUnitValue("")
		apiReq.SetWeightUnit(empty)
	}

	setIDs(ctx, &apiReq.ModuleBayTypes, data.ModuleBayTypes, state.ModuleBayTypes, &resp.Diagnostics)
	writeModuleTypeProfile(ctx, r.client, apiReq, &data, &state, &resp.Diagnostics)
	if sendLater(data.CoolingMethod, state.CoolingMethod) {
		apiReq.CoolingMethod = *netbox.NewNullableModuleTypeCoolingMethodValue(coolingChoice[netbox.ModuleTypeCoolingMethodValue](data.CoolingMethod))
	}

	// Set common fields with merge-aware custom fields (description, comments, tags, custom_fields)
	utils.ApplyDescription(apiReq, data.Description)
	utils.ApplyComments(apiReq, data.Comments)
	utils.ApplyTagsFromSlugs(ctx, r.client, apiReq, data.Tags, &resp.Diagnostics)
	// Apply custom fields with merge logic to preserve unmanaged fields
	utils.ApplyCustomFieldsWithMerge(ctx, apiReq, data.CustomFields, state.CustomFields, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Debug(ctx, "Updating module type", map[string]interface{}{
		"id": typeID,
	})
	undoReset := resetModuleTypeAttributes(ctx, r.client, typeID, &data, &state, &resp.Diagnostics)
	data.setOwner(ctx, r.client, &apiReq.Owner, state.Owner, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	response, httpResp, err := r.client.DcimAPI.DcimModuleTypesUpdate(ctx, typeID).WritableModuleTypeRequest(*apiReq).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating module type",
			utils.FormatAPIError(fmt.Sprintf("update module type ID %d", typeID), err, httpResp),
		)
		undoReset()
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "update module type", httpResp, http.StatusOK) {
		return
	}

	// Map response to model
	r.mapResponseToModel(ctx, response, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(data.ID.ValueString()), data.CustomFields, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	moduleTypeBayTypes.recordApplied(ctx, req.Config, resp.Private, &resp.Diagnostics)
	coolingMethodManaged.recordApplied(ctx, req.Config, resp.Private, &resp.Diagnostics)
	moduleTypeProfile.recordApplied(ctx, req.Config, resp.Private, &resp.Diagnostics)
	moduleTypeAttributes.recordApplied(ctx, req.Config, resp.Private, &resp.Diagnostics)
	data.ownerApplied(ctx, response.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Delete deletes the resource.
func (r *ModuleTypeResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data ModuleTypeResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	typeID, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Invalid Module Type ID",
			fmt.Sprintf("Module Type ID must be a number, got: %s", data.ID.ValueString()),
		)
		return
	}
	tflog.Debug(ctx, "Deleting module type", map[string]interface{}{
		"id": typeID,
	})
	httpResp, err := r.client.DcimAPI.DcimModuleTypesDestroy(ctx, typeID).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, nil) {
			return
		}
		resp.Diagnostics.AddError(
			"Error deleting module type",
			utils.FormatAPIError(fmt.Sprintf("delete module type ID %d", typeID), err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "delete module type", httpResp, http.StatusNoContent) {
		return
	}
}

// ImportState imports an existing resource.
func (r *ModuleTypeResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if parsed, ok := utils.ParseImportIdentityCustomFields(ctx, req.Identity, &resp.Diagnostics); ok {
		if resp.Diagnostics.HasError() {
			return
		}
		if parsed.ID == "" {
			resp.Diagnostics.AddError("Invalid import identity", "Identity id must be provided")
			return
		}

		typeID, err := utils.ParseID(parsed.ID)
		if err != nil {
			resp.Diagnostics.AddError("Invalid Import ID", fmt.Sprintf("Module Type ID must be a number, got: %s", parsed.ID))
			return
		}
		response, httpResp, err := r.client.DcimAPI.DcimModuleTypesRetrieve(ctx, typeID).Execute()
		defer utils.CloseResponseBody(httpResp)
		if err != nil {
			resp.Diagnostics.AddError("Error importing module type", utils.FormatAPIError(fmt.Sprintf("import module type ID %d", typeID), err, httpResp))
			return
		}
		if !utils.ValidateStatusCode(&resp.Diagnostics, "import module type", httpResp, http.StatusOK) {
			return
		}

		var data ModuleTypeResourceModel
		data.Tags = utils.PopulateTagsSlugFromAPI(ctx, response.HasTags(), response.GetTags(), data.Tags)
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

		r.mapResponseToModel(ctx, response, &data, &resp.Diagnostics)
		data.ModuleBayTypes = types.SetNull(types.Int64Type)                   // Read adds it, and records that Terraform didn't set it.
		data.Profile, data.Attributes = types.StringNull(), types.StringNull() // Read adds them, and records that Terraform didn't set them.
		data.CoolingMethod = types.StringNull()
		if parsed.HasCustomFields {
			data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, data.CustomFields, response.GetCustomFields(), &resp.Diagnostics)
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

	importObject(ctx, "module type", func(ctx context.Context, id int64) (*netbox.ModuleType, *http.Response, error) {
		return r.client.DcimAPI.DcimModuleTypesRetrieve(ctx, id).Execute()
	}, req, resp)
}

// mapResponseToModel maps the API response to the Terraform model.s.
func (r *ModuleTypeResource) mapResponseToModel(ctx context.Context, moduleType *netbox.ModuleType, data *ModuleTypeResourceModel, diags *diag.Diagnostics) {
	data.ID = types.StringValue(fmt.Sprintf("%d", moduleType.GetId()))
	data.Model = types.StringValue(moduleType.GetModel())

	// Map manufacturer - preserve user's input format
	if mfr := moduleType.GetManufacturer(); mfr.Id != 0 {
		data.Manufacturer = utils.UpdateReferenceAttribute(data.Manufacturer, mfr.GetName(), mfr.GetSlug(), mfr.GetId())
	}

	// Map part_number
	if partNum, ok := moduleType.GetPartNumberOk(); ok && partNum != nil && *partNum != "" {
		data.PartNumber = types.StringValue(*partNum)
	} else {
		data.PartNumber = types.StringNull()
	}

	// Map airflow
	if moduleType.Airflow.IsSet() && moduleType.Airflow.Get() != nil && string(moduleType.Airflow.Get().GetValue()) != "" {
		data.Airflow = types.StringValue(string(moduleType.Airflow.Get().GetValue()))
	} else {
		data.Airflow = types.StringNull()
	}

	data.CoolingMethod = coolingChoiceFromAPI(moduleType.CoolingMethod.Get().GetValue())

	// Map weight
	if moduleType.Weight.IsSet() && moduleType.Weight.Get() != nil {
		data.Weight = types.Float64Value(*moduleType.Weight.Get())
	} else {
		data.Weight = types.Float64Null()
	}

	// Map weight_unit
	if moduleType.WeightUnit.IsSet() && moduleType.WeightUnit.Get() != nil && string(moduleType.WeightUnit.Get().GetValue()) != "" {
		data.WeightUnit = types.StringValue(string(moduleType.WeightUnit.Get().GetValue()))
	} else {
		data.WeightUnit = types.StringNull()
	}

	// Map description
	if desc, ok := moduleType.GetDescriptionOk(); ok && desc != nil && *desc != "" {
		data.Description = types.StringValue(*desc)
	} else {
		data.Description = types.StringNull()
	}

	// Map comments
	if comments, ok := moduleType.GetCommentsOk(); ok && comments != nil && *comments != "" {
		data.Comments = types.StringValue(*comments)
	} else {
		data.Comments = types.StringNull()
	}

	data.ModuleBayTypes = idsFromAPI(moduleType.GetModuleBayTypes(), data.ModuleBayTypes)
	readModuleTypeProfile(moduleType, data, diags)

	// Populate tags - filter to only those managed in config
	data.Tags = utils.PopulateTagsSlugFilteredToOwned(ctx, moduleType.HasTags(), moduleType.GetTags(), data.Tags)

	// Handle custom fields - use filtered-to-owned for partial management
	if moduleType.HasCustomFields() {
		data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, data.CustomFields, moduleType.GetCustomFields(), diags)
	}
}
