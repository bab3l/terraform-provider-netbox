// Package resources contains Terraform resource implementations for the Netbox provider.

package resources

import (
	"context"
	"fmt"
	"maps"
	"math"
	"net/http"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/choices"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxlookup"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	nbschema "github.com/bab3l/terraform-provider-netbox/internal/schema"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/bab3l/terraform-provider-netbox/internal/validators"
	"github.com/hashicorp/terraform-plugin-framework-validators/helpers/validatordiag"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// Ensure provider defined types fully satisfy framework interfaces.
var (
	_ resource.Resource                = &RackResource{}
	_ resource.ResourceWithImportState = &RackResource{}
	_ resource.ResourceWithIdentity    = &RackResource{}
)

func NewRackResource() resource.Resource {
	return &RackResource{}
}

// RackResource defines the resource implementation.
type RackResource struct {
	ownedResource
}

var (
	rackFormFactorManaged = managedAttribute{name: "form_factor", inheritedFrom: "rack_type"}
	rackDescUnitsManaged  = managedAttribute{name: "desc_units", inheritedFrom: "rack_type", reset: types.BoolValue(false)}
	// Without a plan modifier: NetBox requires the unit while there is a weight.
	rackWeightUnitManaged = managedAttribute{name: "weight_unit"}

	rackManaged = []managedAttribute{rackFormFactorManaged, rackDescUnitsManaged, rackWeightUnitManaged, rackGroup.managedAttribute,
		rackCoolingCapabilityManaged.managedAttribute, rackCoolingCapacityManaged.managedAttribute, rackOuterHeightManaged.managedAttribute}
)

// RackResourceModel describes the resource data model.
type RackResourceModel struct {
	ID                types.String  `tfsdk:"id"`
	Name              types.String  `tfsdk:"name"`
	FacilityID        types.String  `tfsdk:"facility_id"`
	Site              types.String  `tfsdk:"site"`
	Location          types.String  `tfsdk:"location"`
	Tenant            types.String  `tfsdk:"tenant"`
	Status            types.String  `tfsdk:"status"`
	Role              types.String  `tfsdk:"role"`
	Group             types.String  `tfsdk:"group"`
	Serial            types.String  `tfsdk:"serial"`
	AssetTag          types.String  `tfsdk:"asset_tag"`
	RackType          types.String  `tfsdk:"rack_type"`
	FormFactor        types.String  `tfsdk:"form_factor"`
	Width             types.String  `tfsdk:"width"`
	UHeight           types.String  `tfsdk:"u_height"`
	StartingUnit      types.String  `tfsdk:"starting_unit"`
	Weight            types.String  `tfsdk:"weight"`
	MaxWeight         types.String  `tfsdk:"max_weight"`
	WeightUnit        types.String  `tfsdk:"weight_unit"`
	DescUnits         types.Bool    `tfsdk:"desc_units"`
	OuterWidth        types.String  `tfsdk:"outer_width"`
	OuterHeight       types.Int64   `tfsdk:"outer_height"`
	OuterDepth        types.String  `tfsdk:"outer_depth"`
	OuterUnit         types.String  `tfsdk:"outer_unit"`
	MountingDepth     types.String  `tfsdk:"mounting_depth"`
	Airflow           types.String  `tfsdk:"airflow"`
	CoolingCapability types.String  `tfsdk:"cooling_capability"`
	CoolingCapacity   types.Float64 `tfsdk:"cooling_capacity"`
	Description       types.String  `tfsdk:"description"`
	Comments          types.String  `tfsdk:"comments"`
	Tags              types.Set     `tfsdk:"tags"`
	CustomFields      types.Set     `tfsdk:"custom_fields"`
	OwnerModel
}

func (r *RackResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_rack"
}

func (r *RackResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a rack in Netbox. Racks represent physical equipment enclosures used to organize network infrastructure within a site or location.",
		Attributes: map[string]schema.Attribute{
			"id":        nbschema.IDAttribute("rack"),
			"name":      nbschema.NameAttribute("rack", 100),
			"site":      nbschema.RequiredReferenceAttributeWithDiffSuppress("site", "ID or slug of the site where this rack is located. Required."),
			"location":  nbschema.ReferenceAttributeWithDiffSuppress("location", "ID or slug of the location within the site (e.g., building, floor, room)."),
			"group":     rackGroup.reference("ID, slug or name of the rack group this rack belongs to."),
			"tenant":    nbschema.ReferenceAttributeWithDiffSuppress("tenant", "ID or slug of the tenant that owns this rack."),
			"status":    nbschema.StatusAttribute("Operational status of the rack. Valid values: " + choices.ExtensibleList(netbox.AllowedRackStatusValueEnumValues) + ". Defaults to `active`."),
			"role":      nbschema.ReferenceAttributeWithDiffSuppress("rack role", "ID or slug of the functional role of the rack."),
			"serial":    nbschema.SerialAttribute(),
			"asset_tag": nbschema.AssetTagAttribute(),
			"facility_id": schema.StringAttribute{
				MarkdownDescription: "Local facility ID or descriptor for the rack.",
				Optional:            true,
				Validators: []validator.String{
					stringvalidator.LengthAtMost(50),
				},
			},
			"rack_type": nbschema.ReferenceAttributeWithDiffSuppress("rack type", "ID or model of the rack type (model/form factor definition)."),
			"form_factor": schema.StringAttribute{
				MarkdownDescription: "Physical form factor of the rack. Valid values: " + choices.List(netbox.AllowedRackFormFactorValueEnumValues) + ". " +
					"Removing the attribute clears the form factor if Terraform set it, and keeps one that came from the rack type or was set outside Terraform. " +
					"One that was imported, or last applied with provider version 0.2.0 or older, is also kept until Terraform has updated the rack with the attribute configured.",
				Optional:      true,
				Computed:      true,
				PlanModifiers: []planmodifier.String{rackFormFactorManaged.planModifier()},
				Validators: []validator.String{
					choices.OneOf(netbox.AllowedRackFormFactorValueEnumValues),
				},
			},
			"width": schema.StringAttribute{
				MarkdownDescription: "Rail-to-rail width of the rack in inches. Valid values: " + choices.List(netbox.AllowedRackWidthValueEnumValues) + ". Defaults to 19. Removing the attribute keeps the current value.",
				Optional:            true,
				Computed:            true,
				Validators: []validator.String{
					choices.OneOf(netbox.AllowedRackWidthValueEnumValues),
				},
			},
			"u_height": schema.StringAttribute{
				MarkdownDescription: "Height of the rack in rack units. Defaults to 42. Removing the attribute keeps the current value.",
				Optional:            true,
				Computed:            true,
				Validators:          []validator.String{validators.WholeNumber(0, math.MaxInt32)},
			},
			"starting_unit": schema.StringAttribute{
				MarkdownDescription: "Starting unit number for the rack (bottom). Defaults to 1. Removing the attribute keeps the current value.",
				Optional:            true,
				Computed:            true,
				Validators:          []validator.String{validators.WholeNumber(0, math.MaxInt32)},
			},
			"weight": schema.StringAttribute{
				MarkdownDescription: "Weight of the rack itself (numeric value).",
				Optional:            true,
				Validators:          []validator.String{validators.NonNegativeDecimal()},
			},
			"max_weight": schema.StringAttribute{
				MarkdownDescription: "Maximum weight capacity of the rack.",
				Optional:            true,
				Validators:          []validator.String{validators.WholeNumber(0, math.MaxInt32)},
			},
			"weight_unit": schema.StringAttribute{
				MarkdownDescription: "Unit of measurement for weight. Valid values: " + choices.List(netbox.AllowedRackWeightUnitValueEnumValues) + ".",
				Optional:            true,
				Computed:            true,
				Validators: []validator.String{
					choices.OneOf(netbox.AllowedRackWeightUnitValueEnumValues),
				},
			},
			"desc_units": schema.BoolAttribute{
				MarkdownDescription: "If true, rack units are numbered in descending order (top to bottom). Defaults to false. " +
					"Removing the attribute resets it if Terraform set it, and keeps a value that came from the rack type or was set outside Terraform. " +
					"One that was imported, or last applied with provider version 0.2.0 or older, is also kept until Terraform has updated the rack with the attribute configured.",
				Optional:      true,
				Computed:      true,
				PlanModifiers: []planmodifier.Bool{rackDescUnitsManaged.planModifier()},
			},
			"outer_width": schema.StringAttribute{
				MarkdownDescription: "Outer width of the rack.",
				Optional:            true,
				Validators:          []validator.String{validators.WholeNumber(0, math.MaxInt32)},
			},
			"outer_depth": schema.StringAttribute{
				MarkdownDescription: "Outer depth of the rack.",
				Optional:            true,
				Validators:          []validator.String{validators.WholeNumber(0, math.MaxInt32)},
			},
			"outer_unit": schema.StringAttribute{
				MarkdownDescription: "Unit of measurement for outer dimensions. Valid values: " + choices.List(netbox.AllowedRackOuterUnitValueEnumValues) + ".",
				Optional:            true,
				Computed:            true,
				Validators: []validator.String{
					choices.OneOf(netbox.AllowedRackOuterUnitValueEnumValues),
				},
			},
			"mounting_depth": schema.StringAttribute{
				MarkdownDescription: "Maximum depth of equipment that can be installed (in mm).",
				Optional:            true,
				Validators:          []validator.String{validators.WholeNumber(0, math.MaxInt32)},
			},
			"airflow": schema.StringAttribute{
				MarkdownDescription: "Direction of airflow through the rack. Valid values: " + choices.ExtensibleList(netbox.AllowedRackAirflowValueEnumValues) + ".",
				Optional:            true,
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
		},
	}

	// Add description and comments attributes
	maps.Copy(resp.Schema.Attributes, nbschema.CommonDescriptiveAttributes("rack"))

	// Add tags and custom fields attributes
	resp.Schema.Attributes["outer_height"] = outerHeightAttribute(rackOuterHeightManaged,
		"Outer height of the rack, in `outer_unit`. A rack with a `rack_type` always has the value of the rack type, and an apply with another one here fails.")
	resp.Schema.Attributes["cooling_capability"] = coolingCapabilityAttribute(rackCoolingCapabilityManaged,
		"How devices in the rack can be cooled. A rack with a `rack_type` always has the value of the rack type, and an apply with another one here fails.")
	resp.Schema.Attributes["cooling_capacity"] = rackCoolingCapacityAttribute(rackCoolingCapacityManaged,
		"Cooling capacity of the rack in kilowatts, with at most two decimals. A rack with a `rack_type` always has the value of the rack type, and an apply with another one here fails.")
	resp.Schema.Attributes["tags"] = nbschema.TagsSlugAttribute()
	resp.Schema.Attributes["owner"] = ownerAttribute()
	resp.Schema.Attributes["custom_fields"] = nbschema.CustomFieldsAttribute()
}

var rackGroup = newLaterAttribute("group", netboxversion.RackGroups)

var _ resource.ResourceWithModifyPlan = &RackResource{}

// ModifyPlan refuses attributes that the NetBox release doesn't have.
func (r *RackResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	r.requireOwner(ctx, req, resp)
	rackGroup.requireRelease(ctx, r.client, req, resp)
	rackCoolingCapabilityManaged.requireRelease(ctx, r.client, req, resp)
	rackCoolingCapacityManaged.requireRelease(ctx, r.client, req, resp)
	rackOuterHeightManaged.requireRelease(ctx, r.client, req, resp)
}

func (r *RackResource) IdentitySchema(ctx context.Context, req resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = nbschema.ImportIdentityWithCustomFieldsSchema()
}

func (r *RackResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// rackWidth returns the width for a request, or nil if it is null or unknown, or
// invalid, which is reported.
func rackWidth(value types.String, diags *diag.Diagnostics) *netbox.RackWidthValue {
	width := int32Attribute("width", value, diags)
	if width == nil {
		return nil
	}
	allowed, err := netbox.NewRackWidthValueFromValue(*width)
	if err != nil {
		diags.Append(validatordiag.InvalidAttributeValueDiagnostic(path.Root("width"),
			"must be one of "+choices.List(netbox.AllowedRackWidthValueEnumValues), value.ValueString()))
		return nil
	}
	return allowed
}

// buildRackRequest creates a WritableRackRequest from the model.
func (r *RackResource) buildRackRequest(ctx context.Context, data *RackResourceModel, resp *resource.CreateResponse) *netbox.WritableRackRequest {
	// Lookup required site
	siteRef, diags := netboxlookup.LookupSite(ctx, r.client, data.Site.ValueString())
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return nil
	}

	// Create the request
	rackRequest := netbox.WritableRackRequest{
		Name: data.Name.ValueString(),
		Site: *siteRef,
	}

	// Handle location relationship
	if !data.Location.IsNull() {
		locationRef, diags := netboxlookup.LookupLocation(ctx, r.client, data.Location.ValueString())
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return nil
		}
		rackRequest.Location = *netbox.NewNullableInt64(locationRef)
	}

	// Handle tenant relationship
	if !data.Tenant.IsNull() {
		tenantRef, diags := netboxlookup.LookupTenant(ctx, r.client, data.Tenant.ValueString())
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return nil
		}
		rackRequest.Tenant = *netbox.NewNullableInt64(tenantRef)
	}

	// Handle role relationship
	if !data.Role.IsNull() {
		roleRef, diags := netboxlookup.LookupRackRole(ctx, r.client, data.Role.ValueString())
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return nil
		}
		rackRequest.Role = *netbox.NewNullableInt64(roleRef)
	}

	setReference(ctx, r.client, &rackRequest.Group, data.Group, types.StringNull(), netboxlookup.LookupRackGroup, &resp.Diagnostics)
	writeRackCooling(&rackRequest, data, &RackResourceModel{})
	writeOuterHeight(&rackRequest.OuterHeight, data.OuterHeight, types.Int64Null())

	// Handle rack_type relationship
	if !data.RackType.IsNull() {
		rackTypeRef, diags := netboxlookup.LookupRackType(ctx, r.client, data.RackType.ValueString())
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return nil
		}
		rackRequest.RackType = *netbox.NewNullableInt64(rackTypeRef)
	}

	// Set status (default to "active" if not specified - required by API)
	if !data.Status.IsNull() && !data.Status.IsUnknown() {
		statusValue := netbox.RackStatusValue(data.Status.ValueString())
		rackRequest.Status = &statusValue
	} else {
		statusValue := netbox.RackStatusValue("active")
		rackRequest.Status = &statusValue
	}

	// Set form_factor
	if !data.FormFactor.IsNull() {
		formFactorValue := netbox.RackFormFactorValue(data.FormFactor.ValueString())
		rackRequest.FormFactor = *netbox.NewNullableRackFormFactorValue(&formFactorValue)
	}

	// Set width (integer value: 10, 19, 21, 23)
	rackRequest.Width = rackWidth(data.Width, &resp.Diagnostics)

	// Set u_height
	rackRequest.UHeight = int32Attribute("u_height", data.UHeight, &resp.Diagnostics)

	// Set starting_unit
	rackRequest.StartingUnit = int32Attribute("starting_unit", data.StartingUnit, &resp.Diagnostics)

	// Set weight
	if weight := decimalAttribute("weight", data.Weight, &resp.Diagnostics); weight != nil {
		rackRequest.Weight = *netbox.NewNullableFloat64(weight)
	}

	// Set max_weight
	if maxWeight := int32Attribute("max_weight", data.MaxWeight, &resp.Diagnostics); maxWeight != nil {
		rackRequest.MaxWeight = *netbox.NewNullableInt32(maxWeight)
	}

	// Set weight_unit
	if !data.WeightUnit.IsNull() {
		weightUnitValue := netbox.RackWeightUnitValue(data.WeightUnit.ValueString())
		rackRequest.WeightUnit = *netbox.NewNullableRackWeightUnitValue(&weightUnitValue)
	}

	// Set desc_units
	if !data.DescUnits.IsNull() {
		descUnits := data.DescUnits.ValueBool()
		rackRequest.DescUnits = &descUnits
	}

	// Set outer_width
	if outerWidth := int32Attribute("outer_width", data.OuterWidth, &resp.Diagnostics); outerWidth != nil {
		rackRequest.OuterWidth = *netbox.NewNullableInt32(outerWidth)
	}

	// Set outer_depth
	if outerDepth := int32Attribute("outer_depth", data.OuterDepth, &resp.Diagnostics); outerDepth != nil {
		rackRequest.OuterDepth = *netbox.NewNullableInt32(outerDepth)
	}

	// Set outer_unit
	if !data.OuterUnit.IsNull() {
		outerUnitValue := netbox.RackOuterUnitValue(data.OuterUnit.ValueString())
		rackRequest.OuterUnit = *netbox.NewNullableRackOuterUnitValue(&outerUnitValue)
	}

	// Set mounting_depth
	if mountingDepth := int32Attribute("mounting_depth", data.MountingDepth, &resp.Diagnostics); mountingDepth != nil {
		rackRequest.MountingDepth = *netbox.NewNullableInt32(mountingDepth)
	}

	// Set airflow
	if !data.Airflow.IsNull() {
		airflowValue := netbox.RackAirflowValue(data.Airflow.ValueString())
		rackRequest.Airflow = *netbox.NewNullableRackAirflowValue(&airflowValue)
	}

	// Set serial
	if !data.Serial.IsNull() {
		serial := data.Serial.ValueString()
		rackRequest.Serial = &serial
	}

	// Set asset_tag
	if !data.AssetTag.IsNull() {
		assetTag := data.AssetTag.ValueString()
		rackRequest.AssetTag = *netbox.NewNullableString(&assetTag)
	}

	// Apply description and comments
	utils.ApplyDescription(&rackRequest, data.Description)
	utils.ApplyComments(&rackRequest, data.Comments)

	// Set facility_id
	if !data.FacilityID.IsNull() && !data.FacilityID.IsUnknown() {
		rackRequest.SetFacilityId(data.FacilityID.ValueString())
	}

	// Apply tags and custom fields
	utils.ApplyTagsFromSlugs(ctx, r.client, &rackRequest, data.Tags, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return nil
	}
	utils.ApplyCustomFields(ctx, &rackRequest, data.CustomFields, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return nil
	}
	return &rackRequest
}

func (r *RackResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data RackResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Debug(ctx, "Creating rack", map[string]interface{}{
		"name": data.Name.ValueString(),
		"site": data.Site.ValueString(),
	})

	rackRequest := r.buildRackRequest(ctx, &data, resp)
	if rackRequest == nil {
		return
	}

	data.setOwner(ctx, r.client, &rackRequest.Owner, types.StringNull(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	// Create the rack via API
	rack, httpResp, err := r.client.DcimAPI.DcimRacksCreate(ctx).WritableRackRequest(*rackRequest).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		handler := utils.CreateErrorHandler{
			ResourceType: "netbox_rack",
			ResourceName: "this.rack",
			SlugValue:    data.Name.ValueString(),
			LookupFunc: func(lookupCtx context.Context, name string) (string, error) {
				list, _, lookupErr := r.client.DcimAPI.DcimRacksList(lookupCtx).Name([]string{name}).Execute()
				if lookupErr != nil {
					return "", lookupErr
				}
				if list != nil && len(list.Results) > 0 {
					return fmt.Sprintf("%d", list.Results[0].GetId()), nil
				}
				return "", nil
			},
		}
		handler.HandleCreateError(ctx, err, httpResp, &resp.Diagnostics)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "creating rack", httpResp, http.StatusCreated) {
		return
	}

	// Map response to state
	planned := data
	mapRackToState(ctx, rack, &data)
	tflog.Debug(ctx, "Created rack", map[string]interface{}{
		"id":   data.ID.ValueString(),
		"name": data.Name.ValueString(),
	})
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(data.ID.ValueString()), data.CustomFields, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	for _, attribute := range rackManaged {
		attribute.recordApplied(ctx, req.Config, resp.Private, &resp.Diagnostics)
	}
	data.ownerApplied(ctx, rack.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
	checkRackTypeValues(&planned, &data, &resp.Diagnostics)
}

func (r *RackResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data RackResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Debug(ctx, "Reading rack", map[string]interface{}{
		"id": data.ID.ValueString(),
	})

	// Parse ID
	rackID, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error parsing rack ID",
			fmt.Sprintf("Could not parse rack ID '%s': %s", data.ID.ValueString(), err.Error()),
		)
		return
	}
	rack, httpResp, err := r.client.DcimAPI.DcimRacksRetrieve(ctx, rackID).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, func() {
			tflog.Debug(ctx, "Rack not found, removing from state", map[string]interface{}{
				"id": data.ID.ValueString(),
			})
			utils.RemoveMissingResource(ctx, req, resp)
		}) {
			return
		}
		resp.Diagnostics.AddError(
			"Error reading rack",
			utils.FormatAPIError("read rack", err, httpResp),
		)
		return
	}

	// Map response to state
	prior := data
	mapRackToState(ctx, rack, &data)
	rackFormFactorManaged.recordRead(ctx, prior.FormFactor, data.FormFactor, resp.Private, &resp.Diagnostics)
	rackDescUnitsManaged.recordRead(ctx, prior.DescUnits, data.DescUnits, resp.Private, &resp.Diagnostics)
	rackGroup.recordRead(ctx, prior.Group, data.Group, resp.Private, &resp.Diagnostics)
	rackCoolingCapabilityManaged.recordRead(ctx, prior.CoolingCapability, data.CoolingCapability, resp.Private, &resp.Diagnostics)
	rackCoolingCapacityManaged.recordRead(ctx, prior.CoolingCapacity, data.CoolingCapacity, resp.Private, &resp.Diagnostics)
	rackOuterHeightManaged.recordRead(ctx, prior.OuterHeight, data.OuterHeight, resp.Private, &resp.Diagnostics)
	rackWeightUnitManaged.recordRead(ctx, prior.WeightUnit, data.WeightUnit, resp.Private, &resp.Diagnostics)

	// Map custom fields - only populate fields that are in plan (owned by this resource)
	if rack.HasCustomFields() {
		data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, data.CustomFields, rack.GetCustomFields(), &resp.Diagnostics)
	}
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(data.ID.ValueString()), data.CustomFields, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	data.ownerRead(ctx, rack.Owner, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// buildRackRequestForUpdate creates a WritableRackRequest for update operations.
func (r *RackResource) buildRackRequestForUpdate(ctx context.Context, data, state *RackResourceModel, weightUnitManaged bool, resp *resource.UpdateResponse) *netbox.WritableRackRequest {
	// Lookup required site
	siteRef, diags := netboxlookup.LookupSite(ctx, r.client, data.Site.ValueString())
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return nil
	}

	// Create the request
	rackRequest := netbox.WritableRackRequest{
		Name: data.Name.ValueString(),
		Site: *siteRef,
	}

	// Handle location relationship
	if !data.Location.IsNull() {
		locationRef, diags := netboxlookup.LookupLocation(ctx, r.client, data.Location.ValueString())
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return nil
		}
		rackRequest.Location = *netbox.NewNullableInt64(locationRef)
	} else if data.Location.IsNull() {
		// Explicitly set to nil when removed from config
		rackRequest.SetLocationNil()
	}

	// Handle tenant relationship
	if !data.Tenant.IsNull() {
		tenantRef, diags := netboxlookup.LookupTenant(ctx, r.client, data.Tenant.ValueString())
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return nil
		}
		rackRequest.Tenant = *netbox.NewNullableInt64(tenantRef)
	} else if data.Tenant.IsNull() {
		// Explicitly set to nil when removed from config
		rackRequest.SetTenantNil()
	}

	// Handle role relationship
	if !data.Role.IsNull() {
		roleRef, diags := netboxlookup.LookupRackRole(ctx, r.client, data.Role.ValueString())
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return nil
		}
		rackRequest.Role = *netbox.NewNullableInt64(roleRef)
	} else if data.Role.IsNull() {
		// Explicitly set to nil when removed from config
		rackRequest.SetRoleNil()
	}

	setReference(ctx, r.client, &rackRequest.Group, data.Group, state.Group, netboxlookup.LookupRackGroup, &resp.Diagnostics)
	writeRackCooling(&rackRequest, data, state)
	writeOuterHeight(&rackRequest.OuterHeight, data.OuterHeight, state.OuterHeight)

	// Handle rack_type relationship
	if !data.RackType.IsNull() {
		rackTypeRef, diags := netboxlookup.LookupRackType(ctx, r.client, data.RackType.ValueString())
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return nil
		}
		rackRequest.RackType = *netbox.NewNullableInt64(rackTypeRef)
	} else if data.RackType.IsNull() {
		// Explicitly set to nil when removed from config
		rackRequest.SetRackTypeNil()
	}

	// Set status (default to "active" if not specified - required by API)
	if !data.Status.IsNull() && !data.Status.IsUnknown() {
		statusValue := netbox.RackStatusValue(data.Status.ValueString())
		rackRequest.Status = &statusValue
	} else {
		statusValue := netbox.RackStatusValue("active")
		rackRequest.Status = &statusValue
	}

	// Attributes that aren't configured are unknown here. NetBox keeps the value of
	// a field that isn't in the request, or takes it from the rack type.
	cleared := map[string]interface{}{}

	// Set form_factor
	if data.FormFactor.IsNull() {
		cleared["form_factor"] = nil
	} else if !data.FormFactor.IsUnknown() {
		formFactorValue := netbox.RackFormFactorValue(data.FormFactor.ValueString())
		rackRequest.FormFactor = *netbox.NewNullableRackFormFactorValue(&formFactorValue)
	}

	// Set width (integer value: 10, 19, 21, 23)
	rackRequest.Width = rackWidth(data.Width, &resp.Diagnostics)

	// Set u_height
	rackRequest.UHeight = int32Attribute("u_height", data.UHeight, &resp.Diagnostics)

	// Set starting_unit
	rackRequest.StartingUnit = int32Attribute("starting_unit", data.StartingUnit, &resp.Diagnostics)

	// Set weight
	if weight := decimalAttribute("weight", data.Weight, &resp.Diagnostics); weight != nil {
		rackRequest.Weight = *netbox.NewNullableFloat64(weight)
	} else if data.Weight.IsNull() {
		rackRequest.SetWeightNil()
	}

	// Set max_weight
	if maxWeight := int32Attribute("max_weight", data.MaxWeight, &resp.Diagnostics); maxWeight != nil {
		rackRequest.MaxWeight = *netbox.NewNullableInt32(maxWeight)
	} else if data.MaxWeight.IsNull() {
		rackRequest.SetMaxWeightNil()
	}

	// Set weight_unit
	if data.WeightUnit.IsUnknown() {
		hasWeight := !data.Weight.IsNull() || !data.MaxWeight.IsNull()
		hadWeight := !state.Weight.IsNull() || !state.MaxWeight.IsNull()
		if !hasWeight && (hadWeight || weightUnitManaged) {
			cleared["weight_unit"] = nil // It goes with the last weight.
		}
	} else if !data.WeightUnit.IsNull() {
		weightUnitValue := netbox.RackWeightUnitValue(data.WeightUnit.ValueString())
		rackRequest.WeightUnit = *netbox.NewNullableRackWeightUnitValue(&weightUnitValue)
	}

	// Set desc_units
	if !data.DescUnits.IsNull() && !data.DescUnits.IsUnknown() {
		descUnits := data.DescUnits.ValueBool()
		rackRequest.DescUnits = &descUnits
	}

	// Set outer_width
	if outerWidth := int32Attribute("outer_width", data.OuterWidth, &resp.Diagnostics); outerWidth != nil {
		rackRequest.OuterWidth = *netbox.NewNullableInt32(outerWidth)
	} else if data.OuterWidth.IsNull() {
		rackRequest.SetOuterWidthNil()
	}

	// Set outer_depth
	if outerDepth := int32Attribute("outer_depth", data.OuterDepth, &resp.Diagnostics); outerDepth != nil {
		rackRequest.OuterDepth = *netbox.NewNullableInt32(outerDepth)
	} else if data.OuterDepth.IsNull() {
		rackRequest.SetOuterDepthNil()
	}

	// Set outer_unit
	if !data.OuterUnit.IsNull() && !data.OuterUnit.IsUnknown() {
		outerUnitValue := netbox.RackOuterUnitValue(data.OuterUnit.ValueString())
		rackRequest.OuterUnit = *netbox.NewNullableRackOuterUnitValue(&outerUnitValue)
	}

	// Set mounting_depth
	if mountingDepth := int32Attribute("mounting_depth", data.MountingDepth, &resp.Diagnostics); mountingDepth != nil {
		rackRequest.MountingDepth = *netbox.NewNullableInt32(mountingDepth)
	} else if data.MountingDepth.IsNull() {
		rackRequest.SetMountingDepthNil()
	}

	// Set airflow
	if !data.Airflow.IsNull() {
		airflowValue := netbox.RackAirflowValue(data.Airflow.ValueString())
		rackRequest.Airflow = *netbox.NewNullableRackAirflowValue(&airflowValue)
	} else {
		cleared["airflow"] = nil
	}
	rackRequest.AdditionalProperties = cleared

	// Set serial
	if !data.Serial.IsNull() {
		serial := data.Serial.ValueString()
		rackRequest.Serial = &serial
	} else {
		empty := ""
		rackRequest.Serial = &empty
	}

	// Set asset_tag
	if !data.AssetTag.IsNull() {
		assetTag := data.AssetTag.ValueString()
		rackRequest.AssetTag = *netbox.NewNullableString(&assetTag)
	} else {
		rackRequest.SetAssetTagNil()
	}

	// Set facility_id
	if !data.FacilityID.IsNull() && !data.FacilityID.IsUnknown() {
		rackRequest.SetFacilityId(data.FacilityID.ValueString())
	} else if data.FacilityID.IsNull() {
		rackRequest.SetFacilityIdNil()
	}
	if resp.Diagnostics.HasError() {
		return nil
	}
	return &rackRequest
}

func (r *RackResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data RackResourceModel
	var state RackResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Debug(ctx, "Updating rack", map[string]interface{}{
		"id":   state.ID.ValueString(),
		"name": data.Name.ValueString(),
	})

	// Parse ID
	rackID, err := utils.ParseID(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error parsing rack ID",
			fmt.Sprintf("Could not parse rack ID '%s': %s", state.ID.ValueString(), err.Error()),
		)
		return
	}
	weightUnitManaged := rackWeightUnitManaged.isManaged(ctx, req.Private, &resp.Diagnostics)
	rackRequest := r.buildRackRequestForUpdate(ctx, &data, &state, weightUnitManaged, resp)
	if rackRequest == nil {
		return
	}

	// Apply description and comments
	utils.ApplyDescription(rackRequest, data.Description)
	utils.ApplyComments(rackRequest, data.Comments)

	// Apply tags and custom fields
	utils.ApplyTagsFromSlugs(ctx, r.client, rackRequest, data.Tags, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	utils.ApplyCustomFieldsWithMerge(ctx, rackRequest, data.CustomFields, state.CustomFields, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	data.setOwner(ctx, r.client, &rackRequest.Owner, state.Owner, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	// Update the rack via API
	rack, httpResp, err := r.client.DcimAPI.DcimRacksUpdate(ctx, rackID).WritableRackRequest(*rackRequest).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating rack",
			utils.FormatAPIError(fmt.Sprintf("update rack ID %d", rackID), err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "updating rack", httpResp, http.StatusOK) {
		return
	}

	// Map response to state
	planned := data
	mapRackToState(ctx, rack, &data)
	tflog.Debug(ctx, "Updated rack", map[string]interface{}{
		"id":   data.ID.ValueString(),
		"name": data.Name.ValueString(),
	})
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(data.ID.ValueString()), data.CustomFields, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	for _, attribute := range rackManaged {
		attribute.recordApplied(ctx, req.Config, resp.Private, &resp.Diagnostics)
	}
	data.ownerApplied(ctx, rack.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
	checkRackTypeValues(&planned, &data, &resp.Diagnostics)
}

func (r *RackResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data RackResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Debug(ctx, "Deleting rack", map[string]interface{}{
		"id": data.ID.ValueString(),
	})

	// Parse ID
	rackID, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error parsing rack ID",
			fmt.Sprintf("Could not parse rack ID '%s': %s", data.ID.ValueString(), err.Error()),
		)
		return
	}
	httpResp, err := r.client.DcimAPI.DcimRacksDestroy(ctx, rackID).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, func() {
			tflog.Debug(ctx, "Rack already deleted", map[string]interface{}{
				"id": data.ID.ValueString(),
			})
		}) {
			return
		}
		resp.Diagnostics.AddError(
			"Error deleting rack",
			utils.FormatAPIError("delete rack", err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "deleting rack", httpResp, http.StatusNoContent) {
		return
	}
	tflog.Debug(ctx, "Deleted rack", map[string]interface{}{
		"id": data.ID.ValueString(),
	})
}

func (r *RackResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if parsed, ok := utils.ParseImportIdentityCustomFields(ctx, req.Identity, &resp.Diagnostics); ok {
		if resp.Diagnostics.HasError() {
			return
		}
		if parsed.ID == "" {
			resp.Diagnostics.AddError("Invalid import identity", "Identity id must be provided")
			return
		}

		rackID, err := utils.ParseID(parsed.ID)
		if err != nil {
			resp.Diagnostics.AddError("Invalid Import ID", fmt.Sprintf("Rack ID must be a number, got: %s", parsed.ID))
			return
		}

		rack, httpResp, err := r.client.DcimAPI.DcimRacksRetrieve(ctx, rackID).Execute()
		defer utils.CloseResponseBody(httpResp)
		if err != nil {
			resp.Diagnostics.AddError("Error importing rack", utils.FormatAPIError("import rack", err, httpResp))
			return
		}

		var data RackResourceModel
		data.Tags = utils.PopulateTagsSlugFromAPI(ctx, rack.HasTags(), rack.GetTags(), data.Tags)
		if rack.GetTenant().Id != 0 {
			data.Tenant = types.StringValue(fmt.Sprintf("%d", rack.GetTenant().Id))
		}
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

		mapRackToState(ctx, rack, &data)
		data.Group = types.StringNull() // Read adds it, and records that Terraform didn't set it.
		data.CoolingCapability, data.CoolingCapacity = types.StringNull(), types.Float64Null()
		data.OuterHeight = types.Int64Null()
		if parsed.HasCustomFields {
			data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, data.CustomFields, rack.GetCustomFields(), &resp.Diagnostics)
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

	importObject(ctx, "rack", func(ctx context.Context, id int64) (*netbox.Rack, *http.Response, error) {
		return r.client.DcimAPI.DcimRacksRetrieve(ctx, id).Execute()
	}, req, resp)
}

// mapRackToState maps a Netbox Rack to the Terraform state model.

func mapRackToState(ctx context.Context, rack *netbox.Rack, data *RackResourceModel) {
	data.ID = types.StringValue(fmt.Sprintf("%d", rack.GetId()))
	data.Name = types.StringValue(rack.GetName())

	// Map facility_id
	data.FacilityID = utils.StringFromAPI(rack.HasFacilityId(), rack.GetFacilityId, data.FacilityID)

	// Map site
	if site := rack.GetSite(); site.Id != 0 {
		data.Site = utils.UpdateReferenceAttribute(data.Site, site.GetName(), site.GetSlug(), site.GetId())
	}

	// Map location
	if location, ok := rack.GetLocationOk(); ok && location != nil && location.Id != 0 {
		data.Location = utils.UpdateReferenceAttribute(data.Location, location.GetName(), location.GetSlug(), location.GetId())
	} else {
		data.Location = types.StringNull()
	}

	// Map tenant
	if tenant, ok := rack.GetTenantOk(); ok && tenant != nil && tenant.Id != 0 {
		data.Tenant = utils.UpdateReferenceAttribute(data.Tenant, tenant.GetName(), tenant.GetSlug(), tenant.GetId())
	} else {
		data.Tenant = types.StringNull()
	}

	// Map status
	if status, ok := rack.GetStatusOk(); ok && status != nil {
		if value, ok := status.GetValueOk(); ok && value != nil {
			data.Status = types.StringValue(string(*value))
		} else {
			data.Status = types.StringNull()
		}
	} else {
		data.Status = types.StringNull()
	}

	// Map role
	if role, ok := rack.GetRoleOk(); ok && role != nil && role.Id != 0 {
		data.Role = utils.UpdateReferenceAttribute(data.Role, role.GetName(), role.GetSlug(), role.GetId())
	} else {
		data.Role = types.StringNull()
	}

	// Map group
	group := rack.Group.Get()
	data.Group = utils.UpdateOptionalReferenceAttribute(data.Group, group != nil, group.GetName(), group.GetSlug(), group.GetId())

	readRackCooling(rack, data)
	data.OuterHeight = outerHeightFromAPI(rack.OuterHeight)

	// Map serial
	if serial := rack.GetSerial(); serial != "" {
		data.Serial = types.StringValue(serial)
	} else {
		data.Serial = types.StringNull()
	}

	// Map asset_tag
	if assetTag, ok := rack.GetAssetTagOk(); ok && assetTag != nil && *assetTag != "" {
		data.AssetTag = types.StringValue(*assetTag)
	} else {
		data.AssetTag = types.StringNull()
	}

	// Map rack_type
	if rackType, ok := rack.GetRackTypeOk(); ok && rackType != nil && rackType.Id != 0 {
		data.RackType = utils.UpdateReferenceAttribute(data.RackType, rackType.GetSlug(), rackType.GetModel(), rackType.GetId())
	} else {
		data.RackType = types.StringNull()
	}

	// Map form_factor
	if formFactor, ok := rack.GetFormFactorOk(); ok && formFactor != nil {
		if value, ok := formFactor.GetValueOk(); ok && value != nil {
			data.FormFactor = types.StringValue(string(*value))
		} else {
			data.FormFactor = types.StringNull()
		}
	} else {
		data.FormFactor = types.StringNull()
	}

	// Map width
	if width, ok := rack.GetWidthOk(); ok && width != nil {
		if value, ok := width.GetValueOk(); ok && value != nil {
			data.Width = types.StringValue(fmt.Sprintf("%d", *value))
		} else {
			data.Width = types.StringNull()
		}
	} else {
		data.Width = types.StringNull()
	}

	// Map u_height
	if uHeight, ok := rack.GetUHeightOk(); ok && uHeight != nil {
		data.UHeight = utils.WholeNumberFromAPI(*uHeight, data.UHeight)
	} else {
		data.UHeight = types.StringNull()
	}

	// Map starting_unit
	if startingUnit, ok := rack.GetStartingUnitOk(); ok && startingUnit != nil {
		data.StartingUnit = utils.WholeNumberFromAPI(*startingUnit, data.StartingUnit)
	} else {
		data.StartingUnit = types.StringNull()
	}

	// Map weight
	if weight, ok := rack.GetWeightOk(); ok && weight != nil {
		data.Weight = utils.DecimalFromAPI(*weight, data.Weight)
	} else {
		data.Weight = types.StringNull()
	}

	// Map max_weight
	if maxWeight, ok := rack.GetMaxWeightOk(); ok && maxWeight != nil {
		data.MaxWeight = utils.WholeNumberFromAPI(*maxWeight, data.MaxWeight)
	} else {
		data.MaxWeight = types.StringNull()
	}

	// Map weight_unit
	if weightUnit, ok := rack.GetWeightUnitOk(); ok && weightUnit != nil {
		if value, ok := weightUnit.GetValueOk(); ok && value != nil {
			data.WeightUnit = types.StringValue(string(*value))
		} else {
			data.WeightUnit = types.StringNull()
		}
	} else {
		data.WeightUnit = types.StringNull()
	}

	// Map desc_units
	if descUnits, ok := rack.GetDescUnitsOk(); ok && descUnits != nil {
		data.DescUnits = types.BoolValue(*descUnits)
	} else {
		data.DescUnits = types.BoolNull()
	}

	// Map outer_width
	if outerWidth, ok := rack.GetOuterWidthOk(); ok && outerWidth != nil {
		data.OuterWidth = utils.WholeNumberFromAPI(*outerWidth, data.OuterWidth)
	} else {
		data.OuterWidth = types.StringNull()
	}

	// Map outer_depth
	if outerDepth, ok := rack.GetOuterDepthOk(); ok && outerDepth != nil {
		data.OuterDepth = utils.WholeNumberFromAPI(*outerDepth, data.OuterDepth)
	} else {
		data.OuterDepth = types.StringNull()
	}

	// Map outer_unit
	if outerUnit, ok := rack.GetOuterUnitOk(); ok && outerUnit != nil {
		if value, ok := outerUnit.GetValueOk(); ok && value != nil {
			data.OuterUnit = types.StringValue(string(*value))
		} else {
			data.OuterUnit = types.StringNull()
		}
	} else {
		data.OuterUnit = types.StringNull()
	}

	// Map mounting_depth
	if mountingDepth, ok := rack.GetMountingDepthOk(); ok && mountingDepth != nil {
		data.MountingDepth = utils.WholeNumberFromAPI(*mountingDepth, data.MountingDepth)
	} else {
		data.MountingDepth = types.StringNull()
	}

	// Map airflow
	if airflow, ok := rack.GetAirflowOk(); ok && airflow != nil {
		if value, ok := airflow.GetValueOk(); ok && value != nil {
			data.Airflow = types.StringValue(string(*value))
		} else {
			data.Airflow = types.StringNull()
		}
	} else {
		data.Airflow = types.StringNull()
	}

	// Map description
	if description := rack.GetDescription(); description != "" {
		data.Description = types.StringValue(description)
	} else {
		data.Description = types.StringNull()
	}

	// Map comments
	if comments := rack.GetComments(); comments != "" {
		data.Comments = types.StringValue(comments)
	} else {
		data.Comments = types.StringNull()
	}

	// Filter tags to owned (slug list format)
	data.Tags = utils.PopulateTagsSlugFilteredToOwned(ctx, rack.HasTags(), rack.GetTags(), data.Tags)

	// Note: Custom fields are handled separately in Read to preserve type information
}
