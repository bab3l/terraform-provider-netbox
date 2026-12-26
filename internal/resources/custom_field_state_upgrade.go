package resources

import (
	"context"
	"math/big"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ resource.ResourceWithUpgradeState = &CustomFieldResource{}

// customFieldResourceModelV0 is the state written by provider 0.1.x, where the
// validation limits were integers. It describes released state: don't change it.
type customFieldResourceModelV0 struct {
	ID                types.String `tfsdk:"id"`
	ObjectTypes       types.Set    `tfsdk:"object_types"`
	Type              types.String `tfsdk:"type"`
	RelatedObjectType types.String `tfsdk:"related_object_type"`
	Name              types.String `tfsdk:"name"`
	Label             types.String `tfsdk:"label"`
	GroupName         types.String `tfsdk:"group_name"`
	Description       types.String `tfsdk:"description"`
	Required          types.Bool   `tfsdk:"required"`
	SearchWeight      types.Int64  `tfsdk:"search_weight"`
	FilterLogic       types.String `tfsdk:"filter_logic"`
	UIVisible         types.String `tfsdk:"ui_visible"`
	UIEditable        types.String `tfsdk:"ui_editable"`
	IsCloneable       types.Bool   `tfsdk:"is_cloneable"`
	Default           types.String `tfsdk:"default"`
	Weight            types.Int64  `tfsdk:"weight"`
	ValidationMinimum types.Int64  `tfsdk:"validation_minimum"`
	ValidationMaximum types.Int64  `tfsdk:"validation_maximum"`
	ValidationRegex   types.String `tfsdk:"validation_regex"`
	ChoiceSet         types.String `tfsdk:"choice_set"`
	Comments          types.String `tfsdk:"comments"`
}

// customFieldSchemaV0 has only what reading old state needs: names and types.
func customFieldSchemaV0() *schema.Schema {
	return &schema.Schema{
		Attributes: map[string]schema.Attribute{
			"id":                  schema.StringAttribute{Computed: true},
			"object_types":        schema.SetAttribute{Required: true, ElementType: types.StringType},
			"type":                schema.StringAttribute{Required: true},
			"related_object_type": schema.StringAttribute{Optional: true},
			"name":                schema.StringAttribute{Required: true},
			"label":               schema.StringAttribute{Optional: true},
			"group_name":          schema.StringAttribute{Optional: true},
			"description":         schema.StringAttribute{Optional: true},
			"required":            schema.BoolAttribute{Optional: true, Computed: true},
			"search_weight":       schema.Int64Attribute{Optional: true, Computed: true},
			"filter_logic":        schema.StringAttribute{Optional: true, Computed: true},
			"ui_visible":          schema.StringAttribute{Optional: true, Computed: true},
			"ui_editable":         schema.StringAttribute{Optional: true, Computed: true},
			"is_cloneable":        schema.BoolAttribute{Optional: true, Computed: true},
			"default":             schema.StringAttribute{Optional: true},
			"weight":              schema.Int64Attribute{Optional: true, Computed: true},
			"validation_minimum":  schema.Int64Attribute{Optional: true},
			"validation_maximum":  schema.Int64Attribute{Optional: true},
			"validation_regex":    schema.StringAttribute{Optional: true},
			"choice_set":          schema.StringAttribute{Optional: true},
			"comments":            schema.StringAttribute{Optional: true},
		},
	}
}

// UpgradeState upgrades state written by older provider versions.
func (r *CustomFieldResource) UpgradeState(_ context.Context) map[int64]resource.StateUpgrader {
	return map[int64]resource.StateUpgrader{
		// Version 1 (provider 0.2.0) made the validation limits decimals.
		0: {
			PriorSchema: customFieldSchemaV0(),
			StateUpgrader: func(ctx context.Context, req resource.UpgradeStateRequest, resp *resource.UpgradeStateResponse) {
				var old customFieldResourceModelV0
				resp.Diagnostics.Append(req.State.Get(ctx, &old)...)
				if resp.Diagnostics.HasError() {
					return
				}
				resp.Diagnostics.Append(resp.State.Set(ctx, &CustomFieldResourceModel{
					ID:                old.ID,
					ObjectTypes:       old.ObjectTypes,
					Type:              old.Type,
					RelatedObjectType: old.RelatedObjectType,
					Name:              old.Name,
					Label:             old.Label,
					GroupName:         old.GroupName,
					Description:       old.Description,
					Required:          old.Required,
					SearchWeight:      old.SearchWeight,
					FilterLogic:       old.FilterLogic,
					UIVisible:         old.UIVisible,
					UIEditable:        old.UIEditable,
					IsCloneable:       old.IsCloneable,
					Default:           old.Default,
					Weight:            old.Weight,
					ValidationMinimum: int64ToNumber(old.ValidationMinimum),
					ValidationMaximum: int64ToNumber(old.ValidationMaximum),
					ValidationRegex:   old.ValidationRegex,
					ChoiceSet:         old.ChoiceSet,
					Comments:          old.Comments,
				})...)
			},
		},
	}
}

func int64ToNumber(v types.Int64) types.Number {
	if v.IsNull() {
		return types.NumberNull()
	}
	return types.NumberValue(new(big.Float).SetInt64(v.ValueInt64()))
}
