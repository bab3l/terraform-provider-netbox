package netboxlookup

import (
	"context"
	"fmt"
	"net/http"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/diag"
)

// These lookups resolve references that are written as an ID or a name; see
// utils.ParseReferenceID.

// LookupProviderNetwork looks up a Provider Network by ID or name.
func LookupProviderNetwork(ctx context.Context, client *netbox.APIClient, value string) (*int64, diag.Diagnostics) {
	const resourceName = "Provider Network"
	if id, ok := utils.ParseReferenceID(value); ok {
		network, resp, err := client.CircuitsAPI.CircuitsProviderNetworksRetrieve(ctx, id).Execute()
		return retrievedID(resourceName, id, network, resp, err)
	}
	list, resp, err := client.CircuitsAPI.CircuitsProviderNetworksList(ctx).Name([]string{value}).Execute()
	return listedID(resourceName, value, list.GetResults(), resp, err)
}

// LookupVLANTranslationPolicy looks up a VLAN Translation Policy by ID or name.
func LookupVLANTranslationPolicy(ctx context.Context, client *netbox.APIClient, value string) (*int64, diag.Diagnostics) {
	const resourceName = "VLAN Translation Policy"
	if id, ok := utils.ParseReferenceID(value); ok {
		policy, resp, err := client.IpamAPI.IpamVlanTranslationPoliciesRetrieve(ctx, id).Execute()
		return retrievedID(resourceName, id, policy, resp, err)
	}
	list, resp, err := client.IpamAPI.IpamVlanTranslationPoliciesList(ctx).Name([]string{value}).Execute()
	return listedID(resourceName, value, list.GetResults(), resp, err)
}

// LookupRearPortTemplate looks up a Rear Port Template by ID, or by name within
// a device type or module type (either may be nil).
func LookupRearPortTemplate(ctx context.Context, client *netbox.APIClient, value string, deviceTypeID, moduleTypeID *int64) (*int64, diag.Diagnostics) {
	const resourceName = "Rear Port Template"
	if id, ok := utils.ParseReferenceID(value); ok {
		template, resp, err := client.DcimAPI.DcimRearPortTemplatesRetrieve(ctx, id).Execute()
		return retrievedID(resourceName, id, template, resp, err)
	}
	request := client.DcimAPI.DcimRearPortTemplatesList(ctx).Name([]string{value})
	if deviceTypeID != nil {
		request = request.DeviceTypeId([]*int64{deviceTypeID})
	}
	if moduleTypeID != nil {
		request = request.ModuleTypeId([]*int64{moduleTypeID})
	}
	list, resp, err := request.Execute()
	return listedID(resourceName, value, list.GetResults(), resp, err)
}

// LookupCustomFieldChoiceSetByName looks up a Custom Field Choice Set by name.
func LookupCustomFieldChoiceSetByName(ctx context.Context, client *netbox.APIClient, name string) (*int64, diag.Diagnostics) {
	list, resp, err := client.ExtrasAPI.ExtrasCustomFieldChoiceSetsList(ctx).Name([]string{name}).Execute()
	return listedID("Custom Field Choice Set", name, list.GetResults(), resp, err)
}

// retrievedID returns the ID of an object retrieved by ID, or the error.
func retrievedID[T withID](resourceName string, id int64, object T, resp *http.Response, err error) (*int64, diag.Diagnostics) {
	defer utils.CloseResponseBody(resp)
	if err != nil {
		return nil, diag.Diagnostics{diag.NewErrorDiagnostic(
			resourceName+" lookup failed",
			utils.FormatAPIError(fmt.Sprintf("read %s ID %d", resourceName, id), err, resp)+allDigitsHint(resp),
		)}
	}
	result := object.GetId()
	return &result, nil
}

// listedID returns the ID of the only object in a list filtered by name, or an
// error if there is none or more than one.
func listedID[T any, P interface {
	*T
	withID
}](resourceName, name string, results []T, resp *http.Response, err error) (*int64, diag.Diagnostics) {
	defer utils.CloseResponseBody(resp)
	if err != nil {
		return nil, diag.Diagnostics{diag.NewErrorDiagnostic(
			resourceName+" lookup failed",
			utils.FormatAPIError(fmt.Sprintf("list %s objects named '%s'", resourceName, name), err, resp),
		)}
	}
	switch len(results) {
	case 0:
		return nil, diag.Diagnostics{diag.NewErrorDiagnostic(
			resourceName+" lookup failed",
			fmt.Sprintf("No %s found with name '%s'", resourceName, name),
		)}
	case 1:
		id := P(&results[0]).GetId()
		return &id, nil
	default:
		return nil, ambiguousLookup(resourceName, name, len(results))
	}
}
