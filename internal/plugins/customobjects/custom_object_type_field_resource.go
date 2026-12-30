package customobjects

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"

	nbschema "github.com/bab3l/terraform-provider-netbox/internal/schema"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.ResourceWithConfigure      = &CustomObjectTypeFieldResource{}
	_ resource.ResourceWithIdentity       = &CustomObjectTypeFieldResource{}
	_ resource.ResourceWithImportState    = &CustomObjectTypeFieldResource{}
	_ resource.ResourceWithModifyPlan     = &CustomObjectTypeFieldResource{}
	_ resource.ResourceWithValidateConfig = &CustomObjectTypeFieldResource{}
)

// fieldKinds are the types of fields in version 1.0 of the plugin.
var fieldKinds = []string{
	kindArray, kindBoolean, kindColor, kindCoordinates, kindDate, kindDatetime, kindDecimal, kindInteger, kindJSON, kindLongtext,
	kindMAC, kindMultiobject, kindMultiselect, kindObject, kindSelect, kindText, kindURL,
}

var elementKinds = []string{kindBoolean, kindDate, kindDatetime, kindDecimal, kindInteger, kindText}

const (
	defaultSearchWeight = 500
	setNull             = "set_null"
	objectTypeExample   = "such as `dcim.device`, or the `object_type` of a `netbox_custom_object_type`"
)

// NewCustomObjectTypeFieldResource returns the resource netbox_custom_object_type_field.
func NewCustomObjectTypeFieldResource() resource.Resource {
	return &CustomObjectTypeFieldResource{definitionResource{object: "custom object type field", path: fieldsPath}}
}

// CustomObjectTypeFieldResource manages a field of a type of custom objects.
type CustomObjectTypeFieldResource struct{ definitionResource }

type fieldAttributes struct {
	ID                  types.String  `tfsdk:"id"`
	CustomObjectType    types.String  `tfsdk:"custom_object_type"`
	Name                types.String  `tfsdk:"name"`
	Type                types.String  `tfsdk:"type"`
	Label               types.String  `tfsdk:"label"`
	Description         types.String  `tfsdk:"description"`
	GroupName           types.String  `tfsdk:"group_name"`
	Comments            types.String  `tfsdk:"comments"`
	Required            types.Bool    `tfsdk:"required"`
	Unique              types.Bool    `tfsdk:"unique"`
	Primary             types.Bool    `tfsdk:"primary"`
	Context             types.Bool    `tfsdk:"context"`
	Default             types.Dynamic `tfsdk:"default"`
	ChoiceSet           types.String  `tfsdk:"choice_set"`
	ValidationRegex     types.String  `tfsdk:"validation_regex"`
	ValidationMinimum   types.Number  `tfsdk:"validation_minimum"`
	ValidationMaximum   types.Number  `tfsdk:"validation_maximum"`
	ArrayElementType    types.String  `tfsdk:"array_element_type"`
	ArrayTupleSize      types.Int64   `tfsdk:"array_tuple_size"`
	ArrayMinLength      types.Int64   `tfsdk:"array_min_length"`
	ArrayMaxLength      types.Int64   `tfsdk:"array_max_length"`
	RelatedObjectType   types.String  `tfsdk:"related_object_type"`
	RelatedObjectTypes  types.Set     `tfsdk:"related_object_types"`
	RelatedObjectFilter types.Dynamic `tfsdk:"related_object_filter"`
	RelatedName         types.String  `tfsdk:"related_name"`
	OnDeleteBehavior    types.String  `tfsdk:"on_delete_behavior"`
	Weight              types.Int64   `tfsdk:"weight"`
	SearchWeight        types.Int64   `tfsdk:"search_weight"`
	FilterLogic         types.String  `tfsdk:"filter_logic"`
	UIVisible           types.String  `tfsdk:"ui_visible"`
	UIEditable          types.String  `tfsdk:"ui_editable"`
	IsCloneable         types.Bool    `tfsdk:"is_cloneable"`
	Deprecated          types.Bool    `tfsdk:"deprecated"`
	DeprecatedSince     types.String  `tfsdk:"deprecated_since"`
	ScheduledRemoval    types.String  `tfsdk:"scheduled_removal"`
	SchemaID            types.Int64   `tfsdk:"schema_id"`
}

type fieldModel struct {
	fieldAttributes
	ForceDestroy types.Bool `tfsdk:"force_destroy"`
}

// Metadata sets the name of the resource.
func (r *CustomObjectTypeFieldResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_custom_object_type_field"
}

func typeIDAttribute() schema.StringAttribute {
	return schema.StringAttribute{
		MarkdownDescription: "ID of the custom object type. Changing it creates a new object.",
		Required:            true,
		Validators:          []validator.String{isID()},
		PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
	}
}

// Schema defines the attributes.
func (r *CustomObjectTypeFieldResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	length := func(description string, least int64) schema.Int64Attribute {
		return schema.Int64Attribute{MarkdownDescription: description, Optional: true, Validators: []validator.Int64{int64validator.AtLeast(least)}}
	}
	searchWeight := schema.Int64Attribute{
		MarkdownDescription: fmt.Sprintf("Weight in the search. Lower values are more important, and 0 leaves the field out. Defaults to `%d`, and is always 0 for `coordinates`.", defaultSearchWeight),
		Optional:            true, Computed: true,
		Validators: []validator.Int64{int64validator.AtLeast(0)},
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a field of a `netbox_custom_object_type`.\n\nDestroying a field deletes its values in every object. NetBox can't change some attributes of a field, so that changing them replaces it, which the plan shows." + experimental,
		Attributes: map[string]schema.Attribute{
			"id":                 nbschema.IDAttribute("custom object type field"),
			"custom_object_type": typeIDAttribute(),
			"name":               nameAttribute("field", 50),
			"type": schema.StringAttribute{
				MarkdownDescription: "Type of the field: `" + strings.Join(fieldKinds, "`, `") + "`. NetBox converts existing values if they change to a text (`text`, `longtext`, `select` or `color`) or from one, between `integer` and `decimal`, and between `date` and `datetime`. Most other changes create a new field, which the plan shows. If a conversion can change values, such as `decimal` to `integer`, and objects have some, it needs `force_destroy`.",
				Required:            true,
				Validators:          []validator.String{stringvalidator.OneOf(fieldKinds...)},
			},
			"label":              optionalString("Name that NetBox displays. NetBox derives it from the name if it isn't set."),
			"description":        nbschema.DescriptionAttribute("field"),
			"group_name":         optionalString("Fields with the same group are displayed together."),
			"comments":           optionalString("Notes about the field. Supports Markdown formatting."),
			"required":           defaultBool("Whether every object needs a value.", false),
			"unique":             defaultBool("Whether every object needs another value. `netbox_custom_object_type_constraint` does this for a combination of fields.", false),
			"primary":            defaultBool("Whether the value is the name of the object. NetBox allows one such field, and sets this to `false` for the others.", false),
			"context":            defaultBool("Whether NetBox displays the value where another object refers to the object.", false),
			"default":            schema.DynamicAttribute{MarkdownDescription: "Value for new objects that have none, in the form of the values in `netbox_custom_object`. If a field accepts several types of objects, it is `{ content_type_id = 6, object_id = 1 }`, with the ID that NetBox has for the type. Version 1.0 of the plugin stores a default for `multiobject`, but doesn't use it.", Optional: true},
			"choice_set":         optionalString("ID of the `netbox_custom_field_choice_set` with the choices. Required for `select` and `multiselect`.", isID()),
			"validation_regex":   optionalString("Regular expression that a text or URL must match."),
			"validation_minimum": schema.NumberAttribute{MarkdownDescription: "Smallest number allowed. Version 1.0 of the plugin only accepts whole numbers.", Optional: true},
			"validation_maximum": schema.NumberAttribute{MarkdownDescription: "Largest number allowed. Version 1.0 of the plugin only accepts whole numbers.", Optional: true},
			"array_element_type": optionalString("Type of the values in an `array`, which requires it: `"+strings.Join(elementKinds, "`, `")+"`. Changing it creates a new field.", stringvalidator.OneOf(elementKinds...)),
			"array_tuple_size":   length("Makes an `array` a list of lists with this many values. Changing it creates a new field.", 2),
			"array_min_length":   length("Smallest number of items in an `array`.", 1),
			"array_max_length":   length("Largest number of items in an `array`.", 1),
			"related_object_type": optionalString("Type of the objects that an `object` or `multiobject` can have, "+objectTypeExample+
				". Changing it creates a new field.", stringvalidator.ConflictsWith(path.MatchRoot("related_object_types"))),
			"related_object_types": schema.SetAttribute{
				MarkdownDescription: "Instead of `related_object_type`, several types of objects, each " + objectTypeExample + ". Changing it creates a new field.",
				Optional:            true,
				ElementType:         types.StringType,
				Validators:          []validator.Set{setvalidator.SizeAtLeast(1)},
			},
			"related_object_filter": schema.DynamicAttribute{MarkdownDescription: "Limits the objects that the NetBox UI offers, such as `{ status = \"active\" }`.", Optional: true},
			"related_name":          optionalString("Name for the relation from the other object, for example in export templates."),
			"on_delete_behavior": optionalString("What happens to a custom object when the object in this `object` field is deleted: `set_null` clears the field, `cascade` deletes the custom object, and `protect` prevents it. NetBox uses `set_null` if it isn't set.",
				stringvalidator.OneOf(setNull, "cascade", "protect")),
			"weight":            defaultInt64("Fields with a higher weight are displayed later.", 100),
			"search_weight":     searchWeight,
			"filter_logic":      defaultString("How filters compare the value: `loose` finds parts of it, `exact` the whole value, and `disabled` makes no filter.", "loose", "disabled", "exact", "loose"),
			"ui_visible":        defaultString("Whether the UI displays the field: `always`, `if-set` or `hidden`.", "always", "always", "if-set", "hidden"),
			"ui_editable":       defaultString("Whether the UI can edit the field: `yes`, `no` or `hidden`.", "yes", "yes", "no", "hidden"),
			"is_cloneable":      defaultBool("Whether cloning an object copies the value.", false),
			"deprecated":        defaultBool("Marks the field as deprecated, which only informs.", false),
			"deprecated_since":  optionalString("Version of the type that deprecated the field, such as `2.0.0`."),
			"scheduled_removal": optionalString("Version of the type that will remove the field, such as `3.0.0`."),
			"schema_id": schema.Int64Attribute{
				MarkdownDescription: "Number of the field within its type, in the portable schema of the plugin.",
				Computed:            true,
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			forceDestroy: defaultBool("Whether the field can be destroyed or replaced while objects have a value in it. NetBox deletes these values. This also allows a change of `type` that can change values. To take effect for destroying, `true` must be applied before the field is destroyed.", false),
		},
	}
}

func isObjectKind(kind string) bool { return kind == kindObject || kind == kindMultiobject }

// ValidateConfig checks attributes that depend on the type.
func (r *CustomObjectTypeFieldResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config fieldModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() || config.Type.IsUnknown() {
		return
	}
	kind := config.Type.ValueString()
	for _, rule := range []struct {
		attribute  string
		value      attr.Value
		applies    bool
		isRequired bool
	}{
		{"choice_set", config.ChoiceSet, kind == kindSelect || kind == kindMultiselect, true},
		{"array_element_type", config.ArrayElementType, kind == kindArray, true},
		{"array_tuple_size", config.ArrayTupleSize, kind == kindArray, false},
		{"array_min_length", config.ArrayMinLength, kind == kindArray, false},
		{"array_max_length", config.ArrayMaxLength, kind == kindArray, false},
		{"related_object_type", config.RelatedObjectType, isObjectKind(kind), config.RelatedObjectTypes.IsNull()},
		{"related_object_types", config.RelatedObjectTypes, isObjectKind(kind), false},
		{"related_object_filter", config.RelatedObjectFilter, isObjectKind(kind), false},
		{"related_name", config.RelatedName, isObjectKind(kind), false},
		{"on_delete_behavior", config.OnDeleteBehavior, kind == kindObject, false},
	} {
		switch {
		case rule.applies && rule.isRequired && rule.value.IsNull():
			resp.Diagnostics.AddAttributeError(path.Root(rule.attribute), "Missing attribute", fmt.Sprintf("A field of the type %s requires %s.", kind, rule.attribute))
		case !rule.applies && !rule.value.IsNull():
			resp.Diagnostics.AddAttributeError(path.Root(rule.attribute), "Attribute not supported", fmt.Sprintf("A field of the type %s can't have %s.", kind, rule.attribute))
		}
	}
	if known := config.RelatedObjectFilter; !known.IsNull() && !known.IsUnknown() && !known.IsUnderlyingValueUnknown() {
		if _, ok := elements(known); !ok {
			resp.Diagnostics.AddAttributeError(path.Root("related_object_filter"), "Invalid filter", "related_object_filter must be an object, such as { status = \"active\" }.")
		}
	}
}

// ModifyPlan plans a new field for what NetBox can't change, and drops
// differences that mean nothing.
func (r *CustomObjectTypeFieldResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() || r.client == nil || !plugin.Require(ctx, r.client, path.Root("name"), &resp.Diagnostics) {
		return
	}
	var plan, state, config fieldModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if config.SearchWeight.IsNull() && !plan.Type.IsUnknown() {
		weight := int64(defaultSearchWeight)
		if plan.Type.ValueString() == kindCoordinates {
			weight = 0
		}
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("search_weight"), weight)...)
	}
	if req.State.Raw.IsNull() {
		return
	}
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	keep := func(attribute string, value attr.Value) {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root(attribute), value)...)
	}
	replace := func(attribute string, changed bool) {
		if changed {
			resp.RequiresReplace = append(resp.RequiresReplace, path.Root(attribute))
		}
	}
	references := newReferenceTypes(ctx, r.client)
	sameKind := plan.Type.Equal(state.Type)
	if sameKind && sameDynamic(plan.Default, state.Default, references.sameValue(plan.definition())) {
		keep("default", state.Default)
	}
	if sameDynamic(plan.RelatedObjectFilter, state.RelatedObjectFilter, sameJSON) {
		keep("related_object_filter", state.RelatedObjectFilter)
	}
	single := references.sameTypes(ctx, plan.RelatedObjectType, state.RelatedObjectType)
	if single {
		keep("related_object_type", state.RelatedObjectType)
	}
	several := references.sameTypes(ctx, plan.RelatedObjectTypes, state.RelatedObjectTypes)
	if several {
		keep("related_object_types", state.RelatedObjectTypes)
	}

	replace("type", !sameKind && (plan.Type.IsUnknown() || !converts(state.Type.ValueString(), plan.Type.ValueString())))
	replace("array_element_type", sameKind && !plan.ArrayElementType.Equal(state.ArrayElementType))
	replace("array_tuple_size", sameKind && !plan.ArrayTupleSize.Equal(state.ArrayTupleSize))
	replace("related_object_type", sameKind && !single)
	replace("related_object_types", sameKind && !several)
	replace("name", !state.RelatedObjectTypes.IsNull() && !plan.Name.Equal(state.Name))
}

// converts reports whether NetBox can change the type of a field and keep the
// values. It leaves that to PostgreSQL, and answers other changes with an error.
func converts(from, to string) bool {
	texts, numbers, times := []string{kindText, kindLongtext, kindSelect, kindColor}, []string{kindInteger, kindDecimal}, []string{kindDate, kindDatetime}
	both := func(kinds []string) bool { return slices.Contains(kinds, from) && slices.Contains(kinds, to) }
	if fixed := []string{kindArray, kindCoordinates, kindMultiobject, kindObject, kindURL}; slices.Contains(fixed, from) || slices.Contains(fixed, to) {
		return false
	}
	return slices.Contains(texts, to) ||
		slices.Contains(texts, from) && (to != kindMAC || from == kindLongtext) ||
		both(numbers) || both(times) ||
		from == kindJSON && (slices.Contains(numbers, to) || to == kindBoolean)
}

// definition returns the field as objects have it.
func (m *fieldAttributes) definition() field {
	return field{Name: m.Name.ValueString(), Kind: m.Type.ValueString(), Element: m.ArrayElementType.ValueString(), Polymorphic: !m.RelatedObjectTypes.IsNull()}
}

func sameJSON(a, b any) bool { return reflect.DeepEqual(normalNumbers(a), normalNumbers(b)) }

func (r *referenceTypes) sameValue(f field) func(a, b any) bool {
	return func(a, b any) bool {
		if isObjectKind(f.Kind) {
			return sameJSON(defaultForAPI(f, a), defaultForAPI(f, b))
		}
		// Here, an empty value isn't the same as none.
		same, err := r.equal(f, a, b)
		return err == nil && same && (a == nil) == (b == nil)
	}
}

// typeNames returns the types in a string or a set of strings, as in NetBox. ok is
// false if some aren't known.
func (r *referenceTypes) typeNames(ctx context.Context, value attr.Value) (names []string, ok bool) {
	if !fullyKnown(value) {
		return nil, false
	}
	configured := []string{}
	switch v := value.(type) {
	case types.String:
		if !v.IsNull() {
			configured = append(configured, v.ValueString())
		}
	case types.Set:
		configured = utils.SetToStringSlice(ctx, v)
	}
	for _, name := range configured {
		table, err := r.toTable(name)
		if err != nil {
			return nil, false // The same apply may create it.
		}
		names = append(names, table)
	}
	slices.Sort(names)
	return names, true
}

func (r *referenceTypes) sameTypes(ctx context.Context, a, b attr.Value) bool {
	x, ok := r.typeNames(ctx, a)
	y, ok2 := r.typeNames(ctx, b)
	return ok && ok2 && slices.Equal(x, y)
}

// keepsValues reports whether a conversion keeps every value, or fails. Others round
// numbers, remove times, or make one text of several values.
func keepsValues(from, to string) bool {
	switch to {
	case from:
		return true
	case kindText, kindLongtext:
		return slices.Contains([]string{kindText, kindLongtext, kindSelect, kindColor, kindInteger, kindBoolean, kindDate, kindMAC}, from)
	case kindDecimal:
		return from == kindInteger
	case kindDatetime:
		return from == kindDate
	}
	return false
}

func isDigits(text string) bool { return text != "" && strings.Trim(text, "0123456789") == "" }

// defaultForAPI returns a default as the plugin wants it: IDs as numbers.
func defaultForAPI(f field, value any) any {
	if !isObjectKind(f.Kind) {
		return value
	}
	switch v := value.(type) {
	case string:
		if isDigits(v) {
			return json.Number(v)
		}
	case []any:
		result := make([]any, len(v))
		for i := range v {
			result[i] = defaultForAPI(f, v[i])
		}
		return result
	case map[string]any:
		result := make(map[string]any, len(v))
		for name := range v {
			result[name] = defaultForAPI(f, v[name])
		}
		return result
	}
	return value
}

func (r *CustomObjectTypeFieldResource) write(ctx context.Context, plan *fieldModel, diags *diag.Diagnostics) bool {
	references, definition := newReferenceTypes(ctx, r.client), plan.definition()
	body := map[string]any{
		"name":               plan.Name.ValueString(),
		"type":               plan.Type.ValueString(),
		"label":              plan.Label.ValueString(),
		"description":        plan.Description.ValueString(),
		"group_name":         plan.GroupName.ValueString(),
		"comments":           plan.Comments.ValueString(),
		"required":           plan.Required.ValueBool(),
		"unique":             plan.Unique.ValueBool(),
		"primary":            plan.Primary.ValueBool(),
		"context":            plan.Context.ValueBool(),
		"choice_set":         nullable(plan.ChoiceSet),
		"validation_regex":   plan.ValidationRegex.ValueString(),
		"validation_minimum": nullable(plan.ValidationMinimum),
		"validation_maximum": nullable(plan.ValidationMaximum),
		"array_element_type": plan.ArrayElementType.ValueString(),
		"array_tuple_size":   plan.ArrayTupleSize.ValueInt64Pointer(),
		"array_min_length":   plan.ArrayMinLength.ValueInt64Pointer(),
		"array_max_length":   plan.ArrayMaxLength.ValueInt64Pointer(),
		"related_name":       plan.RelatedName.ValueString(),
		"weight":             plan.Weight.ValueInt64(),
		"search_weight":      plan.SearchWeight.ValueInt64(),
		"filter_logic":       plan.FilterLogic.ValueString(),
		"ui_visible":         plan.UIVisible.ValueString(),
		"ui_editable":        plan.UIEditable.ValueString(),
		"is_cloneable":       plan.IsCloneable.ValueBool(),
		"deprecated":         plan.Deprecated.ValueBool(),
		"deprecated_since":   plan.DeprecatedSince.ValueString(),
		"scheduled_removal":  plan.ScheduledRemoval.ValueString(),
	}
	if definition.Kind == kindObject {
		body["on_delete_behavior"] = setNull
		if !plan.OnDeleteBehavior.IsNull() {
			body["on_delete_behavior"] = plan.OnDeleteBehavior.ValueString()
		}
	}
	var err error
	if body["default"], err = toJSON(plan.Default); err != nil {
		diags.AddAttributeError(path.Root("default"), "Invalid default", err.Error())
	}
	body["default"] = defaultForAPI(definition, body["default"])
	if body["related_object_filter"], err = toJSON(plan.RelatedObjectFilter); err != nil {
		diags.AddAttributeError(path.Root("related_object_filter"), "Invalid filter", err.Error())
	}
	isNew := !utils.IsSet(plan.ID)
	if isNew {
		body["custom_object_type"] = plan.CustomObjectType.ValueString()
		body["is_polymorphic"] = definition.Polymorphic
	}
	if isObjectKind(definition.Kind) {
		r.addRelatedTypes(ctx, plan, references, isNew, body, diags)
	}
	if diags.HasError() {
		return false
	}
	saved := r.save(ctx, plan.ID, body, diags)
	if saved == nil {
		return false
	}
	plan.refresh(ctx, references, saved, diags)
	return !diags.HasError()
}

// addRelatedTypes adds the types of related objects to a request. NetBox accepts
// them only for a new field, and yet requires them if a request has a type.
func (r *CustomObjectTypeFieldResource) addRelatedTypes(ctx context.Context, plan *fieldModel, references *referenceTypes, isNew bool, body map[string]any, diags *diag.Diagnostics) {
	if !isNew {
		delete(body, "type") // It can't have changed.
		return
	}
	configured := []string{plan.RelatedObjectType.ValueString()}
	if !plan.RelatedObjectTypes.IsNull() {
		configured = utils.SetToStringSlice(ctx, plan.RelatedObjectTypes)
	}
	related := make([]map[string]string, 0, len(configured))
	for _, name := range configured {
		table, err := references.toTable(name)
		app, model, ok := strings.Cut(table, ".")
		if err == nil && !ok {
			err = fmt.Errorf("%q is not a type of objects, %s", name, strings.ReplaceAll(objectTypeExample, "`", ""))
		}
		if err != nil {
			diags.AddAttributeError(path.Root("related_object_type"), "Invalid type of related objects", err.Error())
			return
		}
		related = append(related, map[string]string{"app_label": app, "model": model})
	}
	if plan.RelatedObjectTypes.IsNull() {
		body["app_label"], body["model"] = related[0]["app_label"], related[0]["model"]
	} else {
		body["related_object_types_input"] = related
	}
}

// refresh takes the attributes from what NetBox returned.
func (m *fieldAttributes) refresh(ctx context.Context, references *referenceTypes, saved map[string]any, diags *diag.Diagnostics) {
	m.ID = types.StringValue(scalar(saved["id"]))
	m.CustomObjectType = types.StringValue(scalar(objectID(saved["custom_object_type"])))
	m.Name = textFrom(m.Name, saved["name"])
	m.Type = textFrom(m.Type, choice(saved["type"]))
	m.Label = textFrom(m.Label, saved["label"])
	m.Description = textFrom(m.Description, saved["description"])
	m.GroupName = textFrom(m.GroupName, saved["group_name"])
	m.Comments = textFrom(m.Comments, saved["comments"])
	m.Required = boolFrom(saved["required"])
	m.Unique = boolFrom(saved["unique"])
	m.Primary = boolFrom(saved["primary"])
	m.Context = boolFrom(saved["context"])
	m.ChoiceSet = textFrom(m.ChoiceSet, objectID(saved["choice_set"]))
	m.ValidationRegex = textFrom(m.ValidationRegex, saved["validation_regex"])
	m.ValidationMinimum = numberFrom(saved["validation_minimum"])
	m.ValidationMaximum = numberFrom(saved["validation_maximum"])
	m.ArrayElementType = textFrom(m.ArrayElementType, choice(saved["array_element_type"]))
	m.ArrayTupleSize = int64From(saved["array_tuple_size"])
	m.ArrayMinLength = int64From(saved["array_min_length"])
	m.ArrayMaxLength = int64From(saved["array_max_length"])
	m.RelatedName = textFrom(m.RelatedName, saved["related_name"])
	m.Weight = int64From(saved["weight"])
	m.SearchWeight = int64From(saved["search_weight"])
	m.FilterLogic = textFrom(m.FilterLogic, choice(saved["filter_logic"]))
	m.UIVisible = textFrom(m.UIVisible, choice(saved["ui_visible"]))
	m.UIEditable = textFrom(m.UIEditable, choice(saved["ui_editable"]))
	m.IsCloneable = boolFrom(saved["is_cloneable"])
	m.Deprecated = boolFrom(saved["deprecated"])
	m.DeprecatedSince = textFrom(m.DeprecatedSince, saved["deprecated_since"])
	m.ScheduledRemoval = textFrom(m.ScheduledRemoval, saved["scheduled_removal"])
	m.SchemaID = int64From(saved["schema_id"])

	// What NetBox does anyway is only in the state if it is configured.
	onDelete := textFrom(m.OnDeleteBehavior, choice(saved["on_delete_behavior"]))
	if !m.OnDeleteBehavior.IsNull() || onDelete.ValueString() != setNull {
		m.OnDeleteBehavior = onDelete
	}
	m.refreshRelatedTypes(ctx, references, saved, diags)

	var err error
	if m.Default, err = dynamicFrom(m.Default, saved["default"], references.sameValue(m.definition())); err != nil {
		diags.AddAttributeError(path.Root("default"), "Could not read the default", err.Error())
	}
	if m.RelatedObjectFilter, err = dynamicFrom(m.RelatedObjectFilter, saved["related_object_filter"], sameJSON); err != nil {
		diags.AddAttributeError(path.Root("related_object_filter"), "Could not read the filter", err.Error())
	}
}

// refreshRelatedTypes keeps the configured names while they mean the types that
// NetBox has.
func (m *fieldAttributes) refreshRelatedTypes(ctx context.Context, references *referenceTypes, saved map[string]any, diags *diag.Diagnostics) {
	var related struct {
		One     *contentType  `json:"related_object_type"`
		Several []contentType `json:"related_object_types"`
	}
	data, err := json.Marshal(saved)
	if err == nil {
		err = json.Unmarshal(data, &related)
	}
	if err != nil {
		diags.AddAttributeError(path.Root("related_object_type"), "Could not read the types of related objects", err.Error())
		return
	}
	one, several := types.StringNull(), types.SetNull(types.StringType)
	if related.One != nil {
		one = types.StringValue(related.One.String())
	}
	if len(related.Several) > 0 {
		names := make([]attr.Value, 0, len(related.Several))
		for _, name := range related.Several {
			names = append(names, types.StringValue(name.String()))
		}
		several = types.SetValueMust(types.StringType, names)
	}
	if !references.sameTypes(ctx, m.RelatedObjectType, one) {
		m.RelatedObjectType = one
	}
	if m.RelatedObjectTypes.ElementType(ctx) == nil || !references.sameTypes(ctx, m.RelatedObjectTypes, several) {
		m.RelatedObjectTypes = several
	}
}

type contentType struct {
	App   string `json:"app_label"`
	Model string `json:"model"`
}

func (c contentType) String() string { return c.App + "." + c.Model }

// Create creates the field.
func (r *CustomObjectTypeFieldResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan fieldModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	plan.ID = types.StringNull()
	if !resp.Diagnostics.HasError() && r.write(ctx, &plan, &resp.Diagnostics) {
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
		setDefinitionIdentity(ctx, resp.Identity, plan.ID, &resp.Diagnostics)
	}
}

// Read refreshes the state.
func (r *CustomObjectTypeFieldResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state fieldModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	saved := r.read(ctx, state.ID, resp)
	if saved == nil {
		return
	}
	if state.Name.IsNull() { // imported
		state.ForceDestroy = types.BoolValue(false)
	}
	state.refresh(ctx, newReferenceTypes(ctx, r.client), saved, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Update updates the field.
func (r *CustomObjectTypeFieldResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state fieldModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !plan.ForceDestroy.ValueBool() && !keepsValues(state.Type.ValueString(), plan.Type.ValueString()) &&
		r.hasValues(ctx, &state, fmt.Sprintf("Changing the field %s from %s to %s could change its values", state.Name.ValueString(), state.Type.ValueString(), plan.Type.ValueString()), &resp.Diagnostics) {
		return
	}
	if r.write(ctx, &plan, &resp.Diagnostics) {
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
		setDefinitionIdentity(ctx, resp.Identity, plan.ID, &resp.Diagnostics)
	}
}

// Delete deletes the field, unless objects still have a value in it.
func (r *CustomObjectTypeFieldResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state fieldModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !state.ForceDestroy.ValueBool() && r.hasValues(ctx, &state, fmt.Sprintf("Destroying the field %s would delete its values", state.Name.ValueString()), &resp.Diagnostics) {
		return
	}
	r.delete(ctx, state.ID, &resp.Diagnostics)
}

// hasValues adds an error if an object has a value in the field, or if it can't tell.
func (r *CustomObjectTypeFieldResource) hasValues(ctx context.Context, state *fieldModel, problem string, diags *diag.Diagnostics) bool {
	example, err := r.objectWithValue(ctx, state)
	switch {
	case err != nil:
		diags.AddError("Could not check whether objects have a value in the field", err.Error())
	case example != "":
		diags.AddError("Custom object type field has values",
			fmt.Sprintf("%s, for example that of the object %s. Clear them first, or set force_destroy = true, in an apply of its own. "+
				"If the same apply removes the value from a netbox_custom_object, Terraform does that too late: keep the field until the next apply.", problem, example))
	default:
		return false
	}
	return true
}

// objectWithValue returns an object with a value in the field, or "".
func (r *CustomObjectTypeFieldResource) objectWithValue(ctx context.Context, state *fieldModel) (string, error) {
	forgetTypes(r.client) // The slug or the name may have changed.
	typeID, err := utils.ParseID(state.CustomObjectType.ValueString())
	if err != nil {
		return "", err
	}
	objectType, err := typeByID(ctx, r.client, typeID)
	if err != nil || objectType == nil {
		return "", err
	}
	i := slices.IndexFunc(objectType.Fields, func(f field) bool { return fmt.Sprint(f.ID) == state.ID.ValueString() })
	if i < 0 {
		return "", nil
	}
	columns := objectType.columns(objectType.Fields[i])
	references := newReferenceTypes(ctx, r.client)
	example := ""
	err = eachObject(ctx, r.client, objectType.Slug, nil, func(object map[string]any) bool {
		for name, f := range columns {
			if value, err := references.normal(f, object[name]); err != nil || value != nil {
				example = fmt.Sprintf("%v (ID %v)", object["display"], object["id"])
			}
		}
		return example == ""
	})
	return example, err
}
