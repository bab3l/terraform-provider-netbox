package resources

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// allocatedFromKey is the key of the private state that holds the VLAN group a
// VLAN was allocated from, as an allocatedFromGroup.
//
// Unlike the other parents, NetBox reports the current group of a VLAN, so the
// group in the state changes if somebody moves the VLAN. Only by remembering the
// original group can a plan tell that from another group in the configuration,
// and move the VLAN back instead of allocating a new one.
const allocatedFromKey = "allocated_from"

// allocatedFromGroup holds the ways to refer to a VLAN group.
type allocatedFromGroup struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Slug string `json:"slug"`
}

func newAllocatedFromGroup(vlan *netbox.VLAN) ([]byte, error) {
	var group allocatedFromGroup
	if g := vlan.Group.Get(); g != nil {
		group = allocatedFromGroup{ID: g.GetId(), Name: g.GetName(), Slug: g.GetSlug()}
	}
	return json.Marshal(group)
}

// isGroup reports whether reference, from a configuration, denotes the group.
func (g allocatedFromGroup) isGroup(reference string) bool {
	if id, ok := utils.ParseReferenceID(reference); ok {
		return id == g.ID
	}
	return strings.EqualFold(reference, g.Name) || strings.EqualFold(reference, g.Slug)
}

// NewAvailableVLANResource returns the resource that allocates the next free
// VLAN ID of a VLAN group.
func NewAvailableVLANResource() resource.Resource {
	base := &VLANResource{}
	var created []byte
	const groupChange = "Changing the group allocates a new VLAN ID."
	return &allocatedResource{
		base:     base,
		typeName: "available_vlan",
		description: "Creates a VLAN with the next free VLAN ID of a VLAN group, and manages it like `netbox_vlan`. " +
			"NetBox picks the VLAN ID once, when the resource is created. It stays the same until the resource is replaced or destroyed, even if a lower ID becomes free. " +
			"Changing `group` replaces the resource and allocates another VLAN ID.",
		allocated: map[string]schema.Attribute{
			"vid": schema.Int64Attribute{
				MarkdownDescription: "The allocated VLAN ID.",
				Computed:            true,
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
		},
		allocation: map[string]schema.Attribute{
			"group": schema.StringAttribute{
				MarkdownDescription: "ID or slug of the VLAN group to allocate from. Changing it allocates a new VLAN ID. If the VLAN is moved to another group outside Terraform, the next apply moves it back.",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplaceIf(func(ctx context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
						resp.RequiresReplace = true
						stored, diags := req.Private.GetKey(ctx, allocatedFromKey)
						resp.Diagnostics.Append(diags...)
						var group allocatedFromGroup
						if len(stored) > 0 && json.Unmarshal(stored, &group) == nil && !req.PlanValue.IsUnknown() {
							// An imported VLAN may not have had a group.
							resp.RequiresReplace = group.ID != 0 && !group.isGroup(req.PlanValue.ValueString())
						}
					}, groupChange, groupChange),
				},
			},
		},
		prepareCreate: func(ctx context.Context, plan tfsdk.Plan, result *allocationResult) diag.Diagnostics {
			var group types.String
			diags := plan.GetAttribute(ctx, path.Root("group"), &group)
			result.full = "VLAN ID"
			result.parent = "VLAN group " + group.ValueString()

			base.create = func(ctx context.Context, request netbox.WritableVLANRequest) (*netbox.VLAN, *http.Response, error) {
				groupID := request.Group.Get()
				if groupID == nil {
					return nil, nil, fmt.Errorf("group is required")
				}
				var conversion diag.Diagnostics
				fields := partialUpdate(&request, &conversion)
				if conversion.HasError() {
					return nil, nil, diagnosticsError(conversion)
				}
				delete(fields, "vid")
				delete(fields, "group")
				requests := []netbox.CreateAvailableVLANRequest{{Name: request.Name, AdditionalProperties: fields}}
				vlan, httpResp, err := allocate(result, func() ([]netbox.VLAN, *http.Response, error) {
					return base.client.IpamAPI.IpamVlanGroupsAvailableVlansCreate(ctx, *groupID).CreateAvailableVLANRequest(requests).Execute()
				})
				if err == nil {
					created, err = newAllocatedFromGroup(vlan)
				}
				return vlan, httpResp, err
			}
			return diags
		},
		afterCreate: func(ctx context.Context, resp *resource.CreateResponse) {
			resp.Diagnostics.Append(resp.Private.SetKey(ctx, allocatedFromKey, created)...)
		},
		// The first refresh after an import stores the group.
		afterRead: func(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
			stored, diags := req.Private.GetKey(ctx, allocatedFromKey)
			resp.Diagnostics.Append(diags...)
			var id types.String
			resp.Diagnostics.Append(resp.State.GetAttribute(ctx, path.Root("id"), &id)...)
			vlanID, err := utils.ParseID(id.ValueString())
			if resp.Diagnostics.HasError() || len(stored) > 0 || err != nil {
				return
			}
			vlan, httpResp, err := base.client.IpamAPI.IpamVlansRetrieve(ctx, vlanID).Execute()
			defer utils.CloseResponseBody(httpResp)
			if err == nil {
				stored, err = newAllocatedFromGroup(vlan)
			}
			if err != nil {
				resp.Diagnostics.AddError("Error reading VLAN", utils.FormatAPIError(fmt.Sprintf("read the group of VLAN ID %d", vlanID), err, httpResp))
				return
			}
			resp.Diagnostics.Append(resp.Private.SetKey(ctx, allocatedFromKey, stored)...)
		},
	}
}
