package provider

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"time"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/datasources"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	"github.com/bab3l/terraform-provider-netbox/internal/plugins"
	"github.com/bab3l/terraform-provider-netbox/internal/resources"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// Ensure NetboxProvider satisfies various provider interfaces.
var _ provider.Provider = &NetboxProvider{}

// NetboxProvider defines the provider implementation.
type NetboxProvider struct {
	// version is set to the provider version on release, "dev" when the
	// provider is built and ran locally, and "test" when running acceptance
	// testing.
	version string
}

// NetboxProviderModel describes the provider data model.
type NetboxProviderModel struct {
	ServerURL types.String `tfsdk:"server_url"`
	APIToken  types.String `tfsdk:"api_token"`
	Insecure  types.Bool   `tfsdk:"insecure"`
	// RequestTimeout is the per-request timeout in seconds.
	RequestTimeout types.Int64 `tfsdk:"request_timeout"`
	MaxRetries     types.Int64 `tfsdk:"max_retries"`
}

func (p *NetboxProvider) Metadata(ctx context.Context, req provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "netbox"
	resp.Version = p.version
}

func (p *NetboxProvider) Schema(ctx context.Context, req provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The Netbox provider is used to interact with Netbox, an open-source web application designed to help manage and document computer networks. This provider allows you to manage Netbox resources such as sites, devices, racks, IP addresses, and more using Terraform.\n\n**Supported NetBox versions: " + netboxversion.Supported.String() + ".** The provider is tested against these releases, and warns when it connects to a NetBox outside that range. For NetBox 4.1, use provider 0.1.x.",
		Attributes: map[string]schema.Attribute{
			"server_url": schema.StringAttribute{
				MarkdownDescription: "The base URL of your Netbox instance (e.g., `https://netbox.example.com`). Can also be set via the `NETBOX_SERVER_URL` environment variable.",
				Optional:            true,
			},
			"api_token": schema.StringAttribute{
				MarkdownDescription: "The API token for authenticating with Netbox. Generate this token in your Netbox user profile. Both token versions work: v2 tokens (`nbt_<key>.<secret>`, NetBox 4.5 and later) and v1 tokens (40 characters), which NetBox deprecated in 4.6 and removes in 5.0. Can also be set via the `NETBOX_API_TOKEN` environment variable.",
				Optional:            true,
				Sensitive:           true,
			},
			"insecure": schema.BoolAttribute{
				MarkdownDescription: "Whether to skip TLS certificate verification. Defaults to false. Can also be set via the `NETBOX_INSECURE` environment variable.",
				Optional:            true,
			},
			"request_timeout": schema.Int64Attribute{
				MarkdownDescription: "Timeout in seconds for each request to the NetBox API, including reading the response. Defaults to 60. Can also be set via the `NETBOX_REQUEST_TIMEOUT` environment variable.",
				Optional:            true,
			},
			"max_retries": schema.Int64Attribute{
				MarkdownDescription: "How many times to retry a request NetBox did not process: `429 Too Many Requests` for every request, and `502`, `503`, `504` or a connection error for reads, updates and deletes (creates and partial updates are not retried, because the first attempt may have been applied). Waits 1, 2, 4, ... seconds between attempts, or what `Retry-After` asks for. Defaults to 3; 0 disables retries. Can also be set via the `NETBOX_MAX_RETRIES` environment variable.",
				Optional:            true,
			},
		},
	}
}

func (p *NetboxProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var data NetboxProviderModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Configuration values are now available.
	serverURL := os.Getenv("NETBOX_SERVER_URL")
	apiToken := os.Getenv("NETBOX_API_TOKEN")
	insecure, _ := strconv.ParseBool(os.Getenv("NETBOX_INSECURE"))
	timeoutSeconds := envInt64(&resp.Diagnostics, "NETBOX_REQUEST_TIMEOUT", "request_timeout", int64(defaultRequestTimeout/time.Second))
	maxRetries := envInt64(&resp.Diagnostics, "NETBOX_MAX_RETRIES", "max_retries", defaultMaxRetries)

	if !data.ServerURL.IsNull() {
		serverURL = data.ServerURL.ValueString()
	}
	if !data.APIToken.IsNull() {
		apiToken = data.APIToken.ValueString()
	}
	if !data.Insecure.IsNull() {
		insecure = data.Insecure.ValueBool()
	}
	if !data.RequestTimeout.IsNull() {
		timeoutSeconds = data.RequestTimeout.ValueInt64()
	}
	if !data.MaxRetries.IsNull() {
		maxRetries = data.MaxRetries.ValueInt64()
	}
	if timeoutSeconds <= 0 {
		resp.Diagnostics.AddAttributeError(path.Root("request_timeout"), "Invalid request timeout",
			fmt.Sprintf("request_timeout must be a positive number of seconds, got %d.", timeoutSeconds))
	}
	if maxRetries < 0 || maxRetries > 10 {
		resp.Diagnostics.AddAttributeError(path.Root("max_retries"), "Invalid max_retries",
			fmt.Sprintf("max_retries must be between 0 and 10, got %d.", maxRetries))
	}

	// Validation
	if serverURL == "" {
		resp.Diagnostics.AddAttributeError(
			path.Root("server_url"),
			"Missing Netbox Server URL",
			"The provider cannot create the Netbox API client as there is a missing or empty value for the Netbox server URL. "+
				"Set the server_url value in the configuration or use the NETBOX_SERVER_URL environment variable. "+
				"If either is already set, ensure the value is not empty.",
		)
	}
	if apiToken == "" {
		resp.Diagnostics.AddAttributeError(
			path.Root("api_token"),
			"Missing Netbox API Token",
			"The provider cannot create the Netbox API client as there is a missing or empty value for the Netbox API token. "+
				"Set the api_token value in the configuration or use the NETBOX_API_TOKEN environment variable. "+
				"If either is already set, ensure the value is not empty.",
		)
	}
	if resp.Diagnostics.HasError() {
		return
	}

	ctx = tflog.SetField(ctx, "netbox_server_url", serverURL)
	ctx = tflog.SetField(ctx, "netbox_insecure", insecure)
	ctx = tflog.SetField(ctx, "netbox_request_timeout", timeoutSeconds)
	ctx = tflog.SetField(ctx, "netbox_max_retries", maxRetries)
	tflog.Debug(ctx, "Creating Netbox client")

	// Create a new Netbox client using go-netbox
	cfg := netbox.NewConfiguration()
	cfg.Servers = netbox.ServerConfigurations{
		{
			URL: serverURL,
		},
	}

	// Set up authentication. Never log the token or this header.
	cfg.DefaultHeader = map[string]string{
		"Authorization": utils.AuthorizationHeader(apiToken),
	}

	cfg.UserAgent = fmt.Sprintf("terraform-provider-netbox/%s (NetBox %s)", p.version, netbox.NetBoxVersion)
	cfg.HTTPClient = newHTTPClient(httpClientOptions{
		insecure:   insecure,
		timeout:    time.Duration(timeoutSeconds) * time.Second,
		maxRetries: int(maxRetries),
	})
	warnAboutConnection(serverURL, insecure, &resp.Diagnostics)

	client := netbox.NewAPIClient(cfg)
	checkNetBoxVersion(ctx, client, &resp.Diagnostics)
	if utils.IsV2Token(apiToken) && !netboxversion.Require(client, netboxversion.V2Tokens, path.Root("api_token"), &resp.Diagnostics) {
		return
	}
	// Make the Netbox client available during DataSource and Resource
	// type Configure methods.
	resp.DataSourceData = client
	resp.ResourceData = client
	tflog.Info(ctx, "Configured Netbox client", map[string]any{"success": true})
}

func (p *NetboxProvider) Resources(ctx context.Context) []func() resource.Resource {
	return append([]func() resource.Resource{
		resources.NewSiteResource,
		resources.NewSiteASNAssignmentResource,
		resources.NewSiteGroupResource,
		resources.NewTenantGroupResource,
		resources.NewTenantResource,
		resources.NewPlatformResource,
		resources.NewManufacturerResource,
		resources.NewRegionResource,
		resources.NewLocationResource,
		resources.NewRackResource,
		resources.NewRackRoleResource,
		resources.NewRackGroupResource,
		resources.NewDeviceRoleResource,
		resources.NewDeviceTypeResource,
		resources.NewDeviceResource,
		resources.NewDevicePrimaryIPResource,
		resources.NewInterfaceResource,
		resources.NewInterfacePrimaryMACAddressResource,
		resources.NewMACAddressResource,
		resources.NewVRFResource,
		resources.NewVLANGroupResource,
		resources.NewVLANResource,
		resources.NewVLANTranslationPolicyResource,
		resources.NewVLANTranslationRuleResource,
		resources.NewPrefixResource,
		resources.NewAvailableIPAddressResource,
		resources.NewAvailablePrefixResource,
		resources.NewAvailableVLANResource,
		resources.NewIPAddressResource,
		resources.NewClusterTypeResource,
		resources.NewClusterResource,
		resources.NewVirtualMachineResource,
		resources.NewVirtualMachinePrimaryIPResource,
		resources.NewVirtualMachineTypeResource,
		resources.NewVMInterfaceResource,
		resources.NewVMInterfacePrimaryMACAddressResource,
		resources.NewProviderResource,
		resources.NewCircuitTypeResource,
		resources.NewCircuitResource,
		resources.NewCableResource,
		resources.NewCableBundleResource,
		resources.NewTagResource,
		resources.NewContactResource,
		resources.NewWebhookResource,
		resources.NewConfigContextResource,
		resources.NewConfigContextProfileResource,
		resources.NewContactGroupResource,
		resources.NewContactRoleResource,
		resources.NewClusterGroupResource,
		resources.NewIPRangeResource,
		resources.NewRIRResource,
		resources.NewAggregateResource,
		resources.NewProviderAccountResource,
		resources.NewCircuitTerminationResource,
		resources.NewCustomFieldResource,
		resources.NewRoleResource,
		resources.NewASNResource,
		resources.NewProviderNetworkResource,
		resources.NewRackTypeResource,
		resources.NewVirtualChassisResource,
		resources.NewVirtualCircuitResource,
		resources.NewVirtualCircuitTerminationResource,
		resources.NewVirtualCircuitTypeResource,
		resources.NewDeviceBayResource,
		resources.NewPowerPanelResource,
		resources.NewPowerFeedResource,
		resources.NewServiceResource,
		resources.NewWirelessLANResource,
		resources.NewWirelessLANGroupResource,
		resources.NewWirelessLinkResource,
		resources.NewInventoryItemResource,
		resources.NewInventoryItemRoleResource,
		resources.NewModuleTypeResource,
		resources.NewModuleTypeProfileResource,
		resources.NewModuleResource,
		resources.NewModuleBayResource,
		resources.NewModuleBayTypeResource,
		resources.NewConsolePortResource,
		resources.NewConsoleServerPortResource,
		resources.NewPowerPortResource,
		resources.NewPowerOutletResource,
		resources.NewConsolePortTemplateResource,
		resources.NewConsoleServerPortTemplateResource,
		resources.NewPowerPortTemplateResource,
		resources.NewPowerOutletTemplateResource,
		resources.NewCoolingSourceResource,
		resources.NewCoolingFeedResource,
		resources.NewCoolingIntakeResource,
		resources.NewCoolingOutflowResource,
		resources.NewCoolingIntakeTemplateResource,
		resources.NewCoolingOutflowTemplateResource,
		resources.NewInterfaceTemplateResource,
		resources.NewConfigTemplateResource,
		resources.NewRouteTargetResource,
		resources.NewVirtualDiskResource,
		resources.NewASNRangeResource,
		resources.NewDeviceBayTemplateResource,
		resources.NewIKEProposalResource,
		resources.NewIKEPolicyResource,
		resources.NewIPSecProposalResource,
		resources.NewIPSecPolicyResource,
		resources.NewIPSecProfileResource,
		resources.NewTunnelGroupResource,
		resources.NewTunnelResource,
		resources.NewTunnelTerminationResource,
		resources.NewL2VPNResource,
		resources.NewL2VPNTerminationResource,
		resources.NewCircuitGroupResource,
		resources.NewCircuitGroupAssignmentResource,
		resources.NewRearPortTemplateResource,
		resources.NewFrontPortTemplateResource,
		resources.NewRearPortResource,
		resources.NewFrontPortResource,
		resources.NewFHRPGroupResource,
		resources.NewJournalEntryResource,
		resources.NewCustomFieldChoiceSetResource,
		resources.NewCustomLinkResource,
		resources.NewEventRuleResource,
		resources.NewNotificationGroupResource,
		resources.NewOwnerGroupResource,
		resources.NewOwnerResource,
		resources.NewRackReservationResource,
		resources.NewVirtualDeviceContextResource,
		resources.NewModuleBayTemplateResource,
		resources.NewInventoryItemTemplateResource,
		resources.NewContactAssignmentResource,
		resources.NewServiceTemplateResource,
		resources.NewFHRPGroupAssignmentResource,
		resources.NewExportTemplateResource,
	}, plugins.Resources()...)
}

func (p *NetboxProvider) DataSources(ctx context.Context) []func() datasource.DataSource {
	return append([]func() datasource.DataSource{
		datasources.NewSiteDataSource,
		datasources.NewSiteGroupDataSource,
		datasources.NewTenantGroupDataSource,
		datasources.NewTenantDataSource,
		datasources.NewManufacturerDataSource,
		datasources.NewPlatformDataSource,
		datasources.NewRegionDataSource,
		datasources.NewLocationDataSource,
		datasources.NewRackDataSource,
		datasources.NewRackRoleDataSource,
		datasources.NewRackGroupDataSource,
		datasources.NewDeviceRoleDataSource,
		datasources.NewDeviceTypeDataSource,
		datasources.NewDeviceDataSource,
		datasources.NewDevicesDataSource,
		datasources.NewInterfaceDataSource,
		datasources.NewMACAddressDataSource,
		datasources.NewInterfacesDataSource,
		datasources.NewVRFDataSource,
		datasources.NewVLANGroupDataSource,
		datasources.NewVLANDataSource,
		datasources.NewVLANTranslationPolicyDataSource,
		datasources.NewVLANTranslationRuleDataSource,
		datasources.NewPrefixDataSource,
		datasources.NewIPAddressDataSource,
		datasources.NewIPAddressesDataSource,
		datasources.NewPrefixesDataSource,
		datasources.NewClusterTypeDataSource,
		datasources.NewClusterDataSource,
		datasources.NewVirtualMachineDataSource,
		datasources.NewVirtualMachineTypeDataSource,
		datasources.NewVirtualMachinesDataSource,
		datasources.NewVMInterfaceDataSource,
		datasources.NewProviderDataSource,
		datasources.NewCircuitTypeDataSource,
		datasources.NewCircuitDataSource,
		datasources.NewCableDataSource,
		datasources.NewCableBundleDataSource,
		datasources.NewTagDataSource,
		datasources.NewContactDataSource,
		datasources.NewWebhookDataSource,
		datasources.NewConfigContextDataSource,
		datasources.NewConfigContextProfileDataSource,
		datasources.NewContactGroupDataSource,
		datasources.NewContactRoleDataSource,
		datasources.NewClusterGroupDataSource,
		datasources.NewIPRangeDataSource,
		datasources.NewRIRDataSource,
		datasources.NewAggregateDataSource,
		datasources.NewProviderAccountDataSource,
		datasources.NewCircuitTerminationDataSource,
		datasources.NewCustomFieldDataSource,
		datasources.NewRoleDataSource,
		datasources.NewASNDataSource,
		datasources.NewProviderNetworkDataSource,
		datasources.NewRackTypeDataSource,
		datasources.NewVirtualChassisDataSource,
		datasources.NewVirtualCircuitDataSource,
		datasources.NewVirtualCircuitTerminationDataSource,
		datasources.NewVirtualCircuitTypeDataSource,
		datasources.NewDeviceBayDataSource,
		datasources.NewPowerPanelDataSource,
		datasources.NewPowerFeedDataSource,
		datasources.NewServiceDataSource,
		datasources.NewWirelessLANDataSource,
		datasources.NewWirelessLANGroupDataSource,
		datasources.NewWirelessLinkDataSource,
		datasources.NewInventoryItemDataSource,
		datasources.NewInventoryItemRoleDataSource,
		datasources.NewModuleTypeDataSource,
		datasources.NewModuleTypeProfileDataSource,
		datasources.NewModuleDataSource,
		datasources.NewModuleBayDataSource,
		datasources.NewModuleBayTypeDataSource,
		datasources.NewConsolePortDataSource,
		datasources.NewConsoleServerPortDataSource,
		datasources.NewPowerPortDataSource,
		datasources.NewPowerOutletDataSource,
		datasources.NewConsolePortTemplateDataSource,
		datasources.NewConsoleServerPortTemplateDataSource,
		datasources.NewPowerPortTemplateDataSource,
		datasources.NewPowerOutletTemplateDataSource,
		datasources.NewCoolingSourceDataSource,
		datasources.NewCoolingFeedDataSource,
		datasources.NewCoolingIntakeDataSource,
		datasources.NewCoolingOutflowDataSource,
		datasources.NewCoolingIntakeTemplateDataSource,
		datasources.NewCoolingOutflowTemplateDataSource,
		datasources.NewInterfaceTemplateDataSource,
		datasources.NewConfigTemplateDataSource,
		datasources.NewRouteTargetDataSource,
		datasources.NewVirtualDiskDataSource,
		datasources.NewASNRangeDataSource,
		datasources.NewDeviceBayTemplateDataSource,
		datasources.NewIKEProposalDataSource,
		datasources.NewIKEPolicyDataSource,
		datasources.NewIPSecProposalDataSource,
		datasources.NewIPSecPolicyDataSource,
		datasources.NewIPSecProfileDataSource,
		datasources.NewTunnelGroupDataSource,
		datasources.NewTunnelDataSource,
		datasources.NewTunnelTerminationDataSource,
		datasources.NewL2VPNDataSource,
		datasources.NewL2VPNTerminationDataSource,
		datasources.NewCircuitGroupDataSource,
		datasources.NewCircuitGroupAssignmentDataSource,
		datasources.NewRearPortTemplateDataSource,
		datasources.NewFrontPortTemplateDataSource,
		datasources.NewRearPortDataSource,
		datasources.NewFrontPortDataSource,
		datasources.NewFHRPGroupDataSource,
		datasources.NewJournalEntryDataSource,
		datasources.NewCustomFieldChoiceSetDataSource,
		datasources.NewCustomLinkDataSource,
		datasources.NewEventRuleDataSource,
		datasources.NewNotificationGroupDataSource,
		datasources.NewOwnerGroupDataSource,
		datasources.NewOwnerDataSource,
		datasources.NewRackReservationDataSource,
		datasources.NewVirtualDeviceContextDataSource,
		datasources.NewModuleBayTemplateDataSource,
		datasources.NewCableTerminationDataSource,
		datasources.NewInventoryItemTemplateDataSource,
		datasources.NewUserDataSource,
		datasources.NewContactAssignmentDataSource,
		datasources.NewServiceTemplateDataSource,
		datasources.NewFHRPGroupAssignmentDataSource,
		datasources.NewExportTemplateDataSource,
		datasources.NewScriptDataSource,
	}, plugins.DataSources()...)
}

func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &NetboxProvider{
			version: version,
		}
	}
}

// envInt64 reads an integer setting from the environment, falling back to def
// when it is unset; an unparsable value is reported against attr.
func envInt64(diags *diag.Diagnostics, env, attr string, def int64) int64 {
	raw := os.Getenv(env)
	if raw == "" {
		return def
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		diags.AddAttributeError(path.Root(attr), "Invalid "+env, fmt.Sprintf("%s must be an integer, got %q.", env, raw))
		return def
	}
	return v
}

// warnAboutConnection warns if others on the network could read the API token. A
// connection to the same computer doesn't leave it.
func warnAboutConnection(serverURL string, insecure bool, diags *diag.Diagnostics) {
	server, err := url.Parse(serverURL)
	if err != nil {
		return // the first request reports it
	}
	switch {
	case server.Scheme == "http":
		// insecure has no effect without TLS.
		ip := net.ParseIP(server.Hostname())
		if server.Hostname() != "localhost" && !ip.IsLoopback() {
			diags.AddAttributeWarning(path.Root("server_url"), "Connection to NetBox isn't encrypted",
				"server_url starts with http://, so the API token and all data are sent unencrypted. Use https:// if NetBox supports it.")
		}
	case insecure:
		diags.AddAttributeWarning(path.Root("insecure"), "Certificate of NetBox isn't checked",
			"With insecure = true, another server could pose as NetBox and get the API token. "+
				"For a certificate of your own CA, add the CA to the trusted certificates of this computer, or set the environment variable SSL_CERT_FILE on Linux, and remove insecure.")
	}
}

// checkNetBoxVersion reads the server's NetBox version, records it for the
// capability checks in netboxversion, and warns when it is outside the range
// this provider is tested with. It never fails configuration: with an
// unreachable or restricted /api/status/ the version stays unknown (see
// netboxversion for what that means), and the API calls that follow report real
// connection problems.
func checkNetBoxVersion(ctx context.Context, client *netbox.APIClient, diags *diag.Diagnostics) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	status, httpResp, err := client.StatusAPI.StatusRetrieve(ctx).Execute()
	if httpResp != nil && httpResp.Body != nil {
		_ = httpResp.Body.Close()
	}
	if err != nil {
		tflog.Warn(ctx, "Could not read the NetBox version from /api/status/", map[string]any{"error": err.Error()})
		return
	}
	reported, _ := status["netbox-version"].(string)
	if reported == "" {
		tflog.Warn(ctx, "NetBox /api/status/ did not report netbox-version")
		return
	}
	tflog.Info(ctx, "Connected to NetBox", map[string]any{"netbox_version": reported, "supported_versions": netboxversion.Supported.String()})

	version, err := netboxversion.Parse(reported)
	if err != nil {
		diags.AddWarning(
			"Unrecognised NetBox version",
			fmt.Sprintf("The NetBox server reports version %q, which this provider cannot interpret. It assumes that the server has every NetBox feature the provider knows.", reported),
		)
		return
	}
	netboxversion.Register(client, version)
	if !netboxversion.Supported.Contains(version) {
		diags.AddWarning(
			"Unsupported NetBox version",
			fmt.Sprintf("The NetBox server reports version %s. This provider is tested only with NetBox %s. "+
				"Other releases may have API changes that cause errors or unexpected differences.",
				reported, netboxversion.Supported),
		)
	}
}
