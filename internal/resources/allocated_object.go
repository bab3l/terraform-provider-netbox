package resources

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// allocatableResource is what allocatedResource needs from the resource it is
// based on.
type allocatableResource interface {
	resource.ResourceWithConfigure
	resource.ResourceWithImportState
	resource.ResourceWithIdentity
}

// allocatedResource manages an object whose value (an address, a prefix or a
// VLAN ID) NetBox picks when it is created: the next free one of a parent
// object. netbox_available_ip_address, netbox_available_prefix and
// netbox_available_vlan are such resources.
//
// Once allocated, the object is an ordinary one. So everything but the choice of
// the value is left to the ordinary resource (base): its attributes, its request,
// reading, updating, deleting and importing. This type changes the schema, and
// converts plans and states between the two schemas. They differ only in the
// attributes in allocated, which NetBox sets and the configuration can't, and
// those in allocation, which base doesn't know.
type allocatedResource struct {
	base allocatableResource
	// typeName is the name of the resource without the prefix of the provider.
	typeName    string
	description string
	// allocated replaces attributes of base by computed ones.
	allocated map[string]schema.Attribute
	// allocation holds the attributes that say how to allocate, or replaces
	// attributes of base that do.
	allocation map[string]schema.Attribute
	// parents are the attributes in allocation that hold the ID of the parent and
	// that NetBox doesn't report. An import ID can include one.
	parents []string

	// prepareCreate makes base create the object with the next free value. It
	// gets the plan with the schema of this resource.
	prepareCreate func(ctx context.Context, plan tfsdk.Plan, result *allocationResult) diag.Diagnostics
	// afterCreate and afterRead are optional.
	afterCreate func(ctx context.Context, resp *resource.CreateResponse)
	afterRead   func(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse)
}

var (
	_ allocatableResource             = &allocatedResource{}
	_ resource.ResourceWithModifyPlan = &allocatedResource{}
)

// allocationResult is the outcome of the request to allocate an object.
type allocationResult struct {
	// parent describes the parent object in error messages.
	parent string
	// full describes in an error message what the parent doesn't have.
	full string
	// status is the HTTP status, or 0 if there was no response.
	status int
	err    error
}

// allocate sends the request to allocate one object.
//
// It is sent only once: NetBox may have allocated an object even if the response
// didn't arrive. The HTTP client of the provider repeats a POST only after 429
// Too Many Requests, which means that NetBox didn't handle it.
func allocate[T any](result *allocationResult, execute func() ([]T, *http.Response, error)) (*T, *http.Response, error) {
	objects, httpResp, err := execute()
	if err == nil && len(objects) != 1 {
		err = fmt.Errorf("NetBox returned %d objects instead of 1", len(objects))
	}
	result.err = err
	if httpResp != nil {
		result.status = httpResp.StatusCode
	}
	if err != nil {
		return nil, httpResp, err
	}
	return &objects[0], httpResp, nil
}

// explain returns the diagnostics of a failed request with what the user has to
// know about the allocation.
func (r *allocationResult) explain(diags diag.Diagnostics) diag.Diagnostics {
	switch {
	case r.err == nil:
		return diags
	case r.status == http.StatusConflict:
		return diag.Diagnostics{diag.NewErrorDiagnostic("No free value left",
			fmt.Sprintf("%s has no free %s left (NetBox answered 409 Conflict). Nothing was created.", r.parent, r.full))}
	case r.status >= 400 && r.status < 500:
		return diags // NetBox refused the request.
	}
	diags.AddError("The allocation may have succeeded",
		fmt.Sprintf("It is not known whether NetBox allocated a %s from %s, because its answer didn't arrive or can't be read. "+
			"The provider didn't try again, because that could allocate a second one. "+
			"Look for a new object there before you apply again, and import or delete it.", r.full, r.parent))
	return diags
}

func (r *allocatedResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + r.typeName
}

func (r *allocatedResource) baseSchema(ctx context.Context) schema.Schema {
	var resp resource.SchemaResponse
	r.base.Schema(ctx, resource.SchemaRequest{}, &resp)
	return resp.Schema
}

func (r *allocatedResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = r.baseSchema(ctx)
	resp.Schema.MarkdownDescription = r.description
	maps.Copy(resp.Schema.Attributes, r.allocated)
	maps.Copy(resp.Schema.Attributes, r.allocation)
}

func (r *allocatedResource) IdentitySchema(ctx context.Context, req resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	r.base.IdentitySchema(ctx, req, resp)
}

func (r *allocatedResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.base.Configure(ctx, req, resp)
}

// toBase converts an object of this resource's schema to one of base's.
func toBase(ctx context.Context, value tftypes.Value, base schema.Schema, diags *diag.Diagnostics) tftypes.Value {
	return convertObject(value, tftypes.Value{}, base.Type().TerraformType(ctx), diags)
}

// convertObject returns an object of type to with the attributes of value.
// Attributes value doesn't have are taken from others, or null.
func convertObject(value, others tftypes.Value, to tftypes.Type, diags *diag.Diagnostics) tftypes.Value {
	if value.IsNull() {
		return tftypes.NewValue(to, nil)
	}
	var known, other map[string]tftypes.Value
	err := value.As(&known)
	if err == nil && !others.IsNull() {
		err = others.As(&other)
	}
	object, ok := to.(tftypes.Object)
	if err != nil || !ok {
		diags.AddError("Error converting the resource", fmt.Sprintf("Can't convert %s to %s: %v. Please report this issue to the provider developers.", value.Type(), to, err))
		return tftypes.NewValue(to, nil)
	}
	attributes := make(map[string]tftypes.Value, len(object.AttributeTypes))
	for name, typ := range object.AttributeTypes {
		if v, ok := known[name]; ok {
			attributes[name] = v
		} else if v, ok := other[name]; ok {
			attributes[name] = v
		} else {
			attributes[name] = tftypes.NewValue(typ, nil)
		}
	}
	return tftypes.NewValue(to, attributes)
}

// ModifyPlan lets base modify the plan if it does so.
func (r *allocatedResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	planner, ok := r.base.(resource.ResourceWithModifyPlan)
	if !ok {
		return
	}
	base := r.baseSchema(ctx)
	original := resp.Plan
	convert := func(value tftypes.Value) tftypes.Value { return toBase(ctx, value, base, &resp.Diagnostics) }
	req.Config = tfsdk.Config{Raw: convert(req.Config.Raw), Schema: base}
	req.Plan = tfsdk.Plan{Raw: convert(req.Plan.Raw), Schema: base}
	req.State = tfsdk.State{Raw: convert(req.State.Raw), Schema: base}
	resp.Plan = tfsdk.Plan{Raw: convert(original.Raw), Schema: base}
	planner.ModifyPlan(ctx, req, resp)
	resp.Plan = tfsdk.Plan{
		Raw:    convertObject(resp.Plan.Raw, original.Raw, original.Schema.Type().TerraformType(ctx), &resp.Diagnostics),
		Schema: original.Schema,
	}
}

func (r *allocatedResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var result allocationResult
	resp.Diagnostics.Append(r.prepareCreate(ctx, req.Plan, &result)...)
	if resp.Diagnostics.HasError() {
		return
	}

	base := r.baseSchema(ctx)
	plan, full := req.Plan, resp.State.Schema
	req.Config = tfsdk.Config{Raw: toBase(ctx, req.Config.Raw, base, &resp.Diagnostics), Schema: base}
	req.Plan = tfsdk.Plan{Raw: toBase(ctx, plan.Raw, base, &resp.Diagnostics), Schema: base}
	resp.State = tfsdk.State{Raw: toBase(ctx, resp.State.Raw, base, &resp.Diagnostics), Schema: base}
	for name, attribute := range r.allocated {
		// Null and not unknown, so that base writes references as IDs, as it
		// does after an import.
		null, err := attribute.GetType().ValueFromTerraform(ctx, tftypes.NewValue(attribute.GetType().TerraformType(ctx), nil))
		if err != nil {
			resp.Diagnostics.AddError("Error creating the resource", err.Error())
			return
		}
		resp.Diagnostics.Append(req.Plan.SetAttribute(ctx, path.Root(name), null)...)
	}
	if !resp.Diagnostics.HasError() {
		r.base.Create(ctx, req, resp)
		if resp.Diagnostics.HasError() {
			resp.Diagnostics = result.explain(resp.Diagnostics)
		}
	}
	resp.State = tfsdk.State{
		Raw:    convertObject(resp.State.Raw, plan.Raw, full.Type().TerraformType(ctx), &resp.Diagnostics),
		Schema: full,
	}
	if r.afterCreate != nil && !resp.State.Raw.IsNull() {
		r.afterCreate(ctx, resp)
	}
}

func (r *allocatedResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	base := r.baseSchema(ctx)
	original := req.State
	baseReq := req
	baseReq.State = tfsdk.State{Raw: toBase(ctx, req.State.Raw, base, &resp.Diagnostics), Schema: base}
	resp.State = tfsdk.State{Raw: toBase(ctx, resp.State.Raw, base, &resp.Diagnostics), Schema: base}
	if !resp.Diagnostics.HasError() {
		r.base.Read(ctx, baseReq, resp)
	}
	resp.State = tfsdk.State{
		Raw:    convertObject(resp.State.Raw, original.Raw, original.Schema.Type().TerraformType(ctx), &resp.Diagnostics),
		Schema: original.Schema,
	}
	if r.afterRead != nil && !resp.State.Raw.IsNull() && !resp.Diagnostics.HasError() {
		r.afterRead(ctx, req, resp)
	}
}

func (r *allocatedResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	base := r.baseSchema(ctx)
	plan, prior := req.Plan, resp.State
	req.Config = tfsdk.Config{Raw: toBase(ctx, req.Config.Raw, base, &resp.Diagnostics), Schema: base}
	req.Plan = tfsdk.Plan{Raw: toBase(ctx, req.Plan.Raw, base, &resp.Diagnostics), Schema: base}
	req.State = tfsdk.State{Raw: toBase(ctx, req.State.Raw, base, &resp.Diagnostics), Schema: base}
	resp.State = req.State
	if !resp.Diagnostics.HasError() {
		r.base.Update(ctx, req, resp)
	}
	if resp.Diagnostics.HasError() {
		resp.State = prior
		return
	}
	resp.State = tfsdk.State{
		Raw:    convertObject(resp.State.Raw, plan.Raw, plan.Schema.Type().TerraformType(ctx), &resp.Diagnostics),
		Schema: prior.Schema,
	}
}

func (r *allocatedResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	base := r.baseSchema(ctx)
	full := resp.State.Schema
	original := req.State.Raw
	req.State = tfsdk.State{Raw: toBase(ctx, req.State.Raw, base, &resp.Diagnostics), Schema: base}
	resp.State = req.State
	if !resp.Diagnostics.HasError() {
		r.base.Delete(ctx, req, resp)
	}
	resp.State = tfsdk.State{
		Raw:    convertObject(resp.State.Raw, original, full.Type().TerraformType(ctx), &resp.Diagnostics),
		Schema: full,
	}
}

// ImportState accepts what base accepts, and "<attribute>:<parent ID>:<ID>",
// because NetBox doesn't store which parent an object was allocated from. After
// an import without the parent, the next apply writes it to the state.
func (r *allocatedResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	var parentAttribute string
	var parentID int64
	importID := req.ID
	byIdentity := req.Identity != nil && !req.Identity.Raw.IsNull()
	if byIdentity {
		resp.Diagnostics.Append(req.Identity.GetAttribute(ctx, path.Root("id"), &importID)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}
	if parts := strings.Split(importID, ":"); len(parts) > 1 && len(r.parents) > 0 {
		var err error
		if len(parts) == 3 && slices.Contains(r.parents, parts[0]) {
			parentAttribute = parts[0]
			parentID, err = utils.ParseID(parts[1])
		} else {
			err = errors.New("wrong format")
		}
		if err != nil {
			forms := make([]string, len(r.parents))
			for i, parent := range r.parents {
				forms[i] = fmt.Sprintf(`"%s:<ID of the parent>:<ID>"`, parent)
			}
			resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf(`Expected "<ID>" or %s, got %q.`, strings.Join(forms, " or "), importID))
			return
		}
		if byIdentity {
			// The object's identity is only its own ID.
			resp.Diagnostics.Append(req.Identity.SetAttribute(ctx, path.Root("id"), parts[2])...)
			resp.Diagnostics.Append(resp.Identity.SetAttribute(ctx, path.Root("id"), parts[2])...)
			if resp.Diagnostics.HasError() {
				return
			}
		} else {
			req.ID = parts[2]
		}
	}

	base := r.baseSchema(ctx)
	full := resp.State.Schema
	resp.State = tfsdk.State{Raw: toBase(ctx, resp.State.Raw, base, &resp.Diagnostics), Schema: base}
	r.base.ImportState(ctx, req, resp)
	resp.State = tfsdk.State{
		Raw:    convertObject(resp.State.Raw, tftypes.Value{}, full.Type().TerraformType(ctx), &resp.Diagnostics),
		Schema: full,
	}
	if parentAttribute != "" && !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(parentAttribute), parentID)...)
	}
}

// allocatedString returns an attribute whose value NetBox picks. Updates keep it.
func allocatedString(description string) schema.Attribute {
	return schema.StringAttribute{
		MarkdownDescription: description,
		Computed:            true,
		PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
}

// replaceIfReallocated replaces the object when an attribute that says how to
// allocate changes, but not when the state lacks it after an import.
func replaceIfReallocated() planmodifier.Int64 {
	const description = "Changing this allocates a new object."
	return int64planmodifier.RequiresReplaceIf(func(_ context.Context, req planmodifier.Int64Request, resp *int64planmodifier.RequiresReplaceIfFuncResponse) {
		resp.RequiresReplace = !req.StateValue.IsNull()
	}, description, description)
}

func describeParent(object string, id int64) string {
	return object + " " + strconv.FormatInt(id, 10)
}

// diagnosticsError returns the first error in diags.
func diagnosticsError(diags diag.Diagnostics) error {
	for _, d := range diags.Errors() {
		return fmt.Errorf("%s: %s", d.Summary(), d.Detail())
	}
	return nil
}
