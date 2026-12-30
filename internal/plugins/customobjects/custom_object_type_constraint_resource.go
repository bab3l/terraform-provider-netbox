package customobjects

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"time"

	nbschema "github.com/bab3l/terraform-provider-netbox/internal/schema"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.ResourceWithConfigure      = &CustomObjectTypeConstraintResource{}
	_ resource.ResourceWithIdentity       = &CustomObjectTypeConstraintResource{}
	_ resource.ResourceWithImportState    = &CustomObjectTypeConstraintResource{}
	_ resource.ResourceWithModifyPlan     = &CustomObjectTypeConstraintResource{}
	_ resource.ResourceWithValidateConfig = &CustomObjectTypeConstraintResource{}
)

const (
	constraintUnique = "unique"
	constraintCheck  = "check"
	conditionName    = "condition"
	ruleName         = "rule"
	fieldsName       = "fields"
	predicateField   = "field"
	predicateLookup  = "lookup"
	predicateValue   = "value"
)

// NewCustomObjectTypeConstraintResource returns the resource netbox_custom_object_type_constraint.
func NewCustomObjectTypeConstraintResource() resource.Resource {
	return &CustomObjectTypeConstraintResource{definitionResource{object: "custom object type constraint", path: constraintsPath}}
}

// CustomObjectTypeConstraintResource manages a constraint of a type of custom objects.
type CustomObjectTypeConstraintResource struct{ definitionResource }

type constraintModel struct {
	ID               types.String  `tfsdk:"id"`
	CustomObjectType types.String  `tfsdk:"custom_object_type"`
	Name             types.String  `tfsdk:"name"`
	Type             types.String  `tfsdk:"type"`
	Description      types.String  `tfsdk:"description"`
	Fields           types.List    `tfsdk:"fields"`
	CaseInsensitive  types.Bool    `tfsdk:"case_insensitive"`
	NullsDistinct    types.Bool    `tfsdk:"nulls_distinct"`
	Condition        types.Dynamic `tfsdk:"condition"`
	Rule             types.Dynamic `tfsdk:"rule"`
	ErrorMessage     types.String  `tfsdk:"error_message"`
}

// Metadata sets the name of the resource.
func (r *CustomObjectTypeConstraintResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_custom_object_type_constraint"
}

// Schema defines the attributes.
func (r *CustomObjectTypeConstraintResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	const predicates = "A list of `{ field, lookup, value }`: `field` is the ID of a field, and `lookup` is `exact`, `n` (not equal, or empty), `in` (`value` is a list), `isnull` (`value` is `true` or `false`), `gt`, `gte`, `lt` or `lte`. A `value` of `{ field = <ID> }` compares with another field."
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a constraint of a `netbox_custom_object_type`, which the database enforces for every object. NetBox refuses a constraint that existing objects break." + experimental,
		Attributes: map[string]schema.Attribute{
			"id":                 nbschema.IDAttribute("custom object type constraint"),
			"custom_object_type": typeIDAttribute(),
			"name":               nameAttribute("constraint", 50),
			"type":               defaultString("`unique` if no two objects can have the same values in `fields`, or `check` if every object must satisfy the `rule`.", constraintUnique, constraintUnique, constraintCheck),
			"description":        nbschema.DescriptionAttribute("constraint"),
			fieldsName: schema.ListAttribute{
				MarkdownDescription: "IDs of the fields of a `unique` constraint. A constraint of one field needs `case_insensitive` or a `condition`: use `unique` of the field otherwise.",
				Optional:            true,
				ElementType:         types.Int64Type,
			},
			"case_insensitive": defaultBool("Whether a `unique` constraint ignores the case of texts and URLs.", false),
			"nulls_distinct":   defaultBool("Whether objects with an empty field never conflict in a `unique` constraint.", true),
			conditionName:      schema.DynamicAttribute{MarkdownDescription: "The constraint only applies to objects that match all of this. " + predicates, Optional: true},
			ruleName:           schema.DynamicAttribute{MarkdownDescription: "What every object must satisfy in a `check` constraint, which requires it. The form is that of `condition`. A comparison with an empty value is satisfied.", Optional: true},
			"error_message":    optionalString("Error for an object that breaks a `check` constraint."),
		},
	}
}

// ValidateConfig checks what depends on the type, and the dynamic attributes.
func (r *CustomObjectTypeConstraintResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config constraintModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	for name, value := range map[string]types.Dynamic{conditionName: config.Condition, ruleName: config.Rule} {
		if !fullyKnown(value) {
			continue
		}
		if converted, err := toJSON(value); err != nil {
			resp.Diagnostics.AddAttributeError(path.Root(name), "Invalid "+name, err.Error())
		} else if _, err := normalPredicates(converted); err != nil {
			resp.Diagnostics.AddAttributeError(path.Root(name), "Invalid "+name, err.Error())
		}
	}
	if config.Type.IsUnknown() {
		return
	}
	needed, other, kind := fieldsName, ruleName, constraintUnique
	values := map[string]attr.Value{fieldsName: config.Fields, ruleName: config.Rule}
	if config.Type.ValueString() == constraintCheck {
		needed, other, kind = ruleName, fieldsName, constraintCheck
	}
	if values[needed].IsNull() {
		resp.Diagnostics.AddAttributeError(path.Root(needed), "Missing attribute", fmt.Sprintf("A constraint of the type %s requires %s.", kind, needed))
	}
	if !values[other].IsNull() {
		resp.Diagnostics.AddAttributeError(path.Root(other), "Attribute not supported", fmt.Sprintf("A constraint of the type %s can't have %s.", kind, other))
	}
}

// normalPredicates returns the same for equal conditions or rules, configured or
// from NetBox.
func normalPredicates(value any) ([]map[string]any, error) {
	result := []map[string]any{}
	if value == nil {
		return result, nil
	}
	list, ok := value.([]any)
	if !ok {
		return nil, fmt.Errorf("it must be a list")
	}
	for _, element := range list {
		predicate, _ := element.(map[string]any)
		field, lookup := predicate[predicateField], scalar(predicate[predicateLookup])
		if _, hasValue := predicate[predicateValue]; len(predicate) != 3 || field == nil || lookup == "" || !hasValue {
			return nil, fmt.Errorf("each element must be { field = <ID>, lookup = \"exact\", value = ... }")
		}
		result = append(result, map[string]any{
			predicateField: scalar(objectID(field)), predicateLookup: lookup, predicateValue: normalOperand(predicate[predicateValue]),
		})
	}
	return result, nil
}

func normalOperand(value any) any {
	switch v := value.(type) {
	case map[string]any:
		if field, ok := v[predicateField]; ok {
			return map[string]any{predicateField: scalar(objectID(field))}
		}
	case []any:
		result := make([]any, len(v))
		for i := range v {
			result[i] = normalOperand(v[i])
		}
		return result
	case string:
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			return t.UTC().Format(time.RFC3339Nano)
		}
		return strings.TrimSpace(v)
	}
	return normalNumbers(value)
}

func samePredicates(a, b any) bool {
	if a == nil {
		a = []any{}
	}
	if b == nil {
		b = []any{}
	}
	x, err := normalPredicates(a)
	if err != nil {
		return false
	}
	y, err := normalPredicates(b)
	return err == nil && reflect.DeepEqual(x, y)
}

// predicatesFrom returns predicates from NetBox in the form for configurations.
func predicatesFrom(value any) any {
	list, _ := value.([]any)
	if len(list) == 0 {
		return nil
	}
	result := make([]any, 0, len(list))
	for _, element := range list {
		predicate, _ := element.(map[string]any)
		operand := predicate[predicateValue]
		if other, ok := operand.(map[string]any); ok {
			operand = map[string]any{predicateField: objectID(other[predicateField])}
		}
		result = append(result, map[string]any{predicateField: objectID(predicate[predicateField]), predicateLookup: predicate[predicateLookup], predicateValue: operand})
	}
	return result
}

// ModifyPlan plans a new constraint if one of its fields is replaced: NetBox
// deletes the constraint with the old one. It also drops differences that mean
// nothing.
func (r *CustomObjectTypeConstraintResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() || r.client == nil || !plugin.Require(ctx, r.client, path.Root("name"), &resp.Diagnostics) || req.State.Raw.IsNull() {
		return
	}
	var plan, state constraintModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !fullyKnown(plan.Fields) {
		resp.RequiresReplace = append(resp.RequiresReplace, path.Root(fieldsName))
	}
	for name, values := range map[string][2]types.Dynamic{conditionName: {plan.Condition, state.Condition}, ruleName: {plan.Rule, state.Rule}} {
		if !fullyKnown(values[0]) {
			resp.RequiresReplace = append(resp.RequiresReplace, path.Root(name))
		} else if sameDynamic(values[0], values[1], samePredicates) {
			resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root(name), values[1])...)
		}
	}
}

func (r *CustomObjectTypeConstraintResource) write(ctx context.Context, plan *constraintModel, diags *diag.Diagnostics) bool {
	fields := []int64{}
	if !plan.Fields.IsNull() {
		diags.Append(plan.Fields.ElementsAs(ctx, &fields, false)...)
	}
	body := map[string]any{
		"custom_object_type": plan.CustomObjectType.ValueString(),
		"name":               plan.Name.ValueString(),
		"type":               plan.Type.ValueString(),
		"description":        plan.Description.ValueString(),
		fieldsName:           fields,
		"case_insensitive":   plan.CaseInsensitive.ValueBool(),
		"nulls_distinct":     plan.NullsDistinct.ValueBool(),
		"error_message":      plan.ErrorMessage.ValueString(),
	}
	for name, value := range map[string]types.Dynamic{conditionName: plan.Condition, ruleName: plan.Rule} {
		converted, err := toJSON(value)
		if err != nil {
			diags.AddAttributeError(path.Root(name), "Invalid "+name, err.Error())
		}
		if converted == nil {
			converted = []any{}
		}
		body[name] = converted
	}
	if diags.HasError() {
		return false
	}
	saved := r.save(ctx, plan.ID, body, diags)
	if saved == nil {
		return false
	}
	plan.refresh(saved, diags)
	return !diags.HasError()
}

func (m *constraintModel) refresh(saved map[string]any, diags *diag.Diagnostics) {
	m.ID = types.StringValue(scalar(saved["id"]))
	m.CustomObjectType = types.StringValue(scalar(objectID(saved["custom_object_type"])))
	m.Name = textFrom(m.Name, saved["name"])
	m.Type = textFrom(m.Type, choice(saved["type"]))
	m.Description = textFrom(m.Description, saved["description"])
	m.CaseInsensitive = boolFrom(saved["case_insensitive"])
	m.NullsDistinct = boolFrom(saved["nulls_distinct"])
	m.ErrorMessage = textFrom(m.ErrorMessage, saved["error_message"])

	fields, _ := saved[fieldsName].([]any)
	switch {
	case len(fields) > 0:
		ids := make([]attr.Value, 0, len(fields))
		for _, f := range fields {
			ids = append(ids, int64From(objectID(f)))
		}
		m.Fields = types.ListValueMust(types.Int64Type, ids)
	case !utils.IsSet(m.Fields) || len(m.Fields.Elements()) > 0:
		m.Fields = types.ListNull(types.Int64Type)
	}
	for name, value := range map[string]*types.Dynamic{conditionName: &m.Condition, ruleName: &m.Rule} {
		var err error
		if *value, err = dynamicFrom(*value, predicatesFrom(saved[name]), samePredicates); err != nil {
			diags.AddAttributeError(path.Root(name), "Could not read the "+name, err.Error())
		}
	}
}

// Create creates the constraint.
func (r *CustomObjectTypeConstraintResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan constraintModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	plan.ID = types.StringNull()
	if !resp.Diagnostics.HasError() && r.write(ctx, &plan, &resp.Diagnostics) {
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
		setDefinitionIdentity(ctx, resp.Identity, plan.ID, &resp.Diagnostics)
	}
}

// Read refreshes the state.
func (r *CustomObjectTypeConstraintResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state constraintModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if saved := r.read(ctx, state.ID, resp); saved != nil {
		state.refresh(saved, &resp.Diagnostics)
		resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	}
}

// Update updates the constraint.
func (r *CustomObjectTypeConstraintResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan constraintModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if !resp.Diagnostics.HasError() && r.write(ctx, &plan, &resp.Diagnostics) {
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
		setDefinitionIdentity(ctx, resp.Identity, plan.ID, &resp.Diagnostics)
	}
}

// Delete deletes the constraint.
func (r *CustomObjectTypeConstraintResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state constraintModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if !resp.Diagnostics.HasError() {
		r.delete(ctx, state.ID, &resp.Diagnostics)
	}
}
