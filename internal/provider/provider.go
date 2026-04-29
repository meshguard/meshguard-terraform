package provider

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Ensure the implementation satisfies the expected interfaces.
var _ provider.Provider = &MeshGuardProvider{}

// MeshGuardProvider defines the provider implementation.
type MeshGuardProvider struct {
	version string
}

// MeshGuardProviderModel maps provider schema data to a Go type.
type MeshGuardProviderModel struct {
	GatewayURL types.String `tfsdk:"gateway_url"`
	AdminToken types.String `tfsdk:"admin_token"`
}

// MeshGuardClient is the HTTP client used by resources and data sources.
type MeshGuardClient struct {
	HTTPClient *http.Client
	GatewayURL string // Base URL without trailing slash, e.g. "https://gw.meshguard.app"
	AdminToken string
}

// New returns a factory function that creates the provider.
func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &MeshGuardProvider{
			version: version,
		}
	}
}

func (p *MeshGuardProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "meshguard"
	resp.Version = p.version
}

func (p *MeshGuardProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Terraform provider for managing MeshGuard AI gateway resources including agents, policies, and alert channels.",
		Attributes: map[string]schema.Attribute{
			"gateway_url": schema.StringAttribute{
				Description: "The MeshGuard gateway URL. Can also be set with the MESHGUARD_GATEWAY_URL environment variable.",
				Optional:    true,
			},
			"admin_token": schema.StringAttribute{
				Description: "Admin API token for authenticating with the MeshGuard gateway. Can also be set with the MESHGUARD_ADMIN_TOKEN environment variable.",
				Optional:    true,
				Sensitive:   true,
			},
		},
	}
}

func (p *MeshGuardProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var config MeshGuardProviderModel

	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Resolve gateway_url: config > env
	gatewayURL := os.Getenv("MESHGUARD_GATEWAY_URL")
	if !config.GatewayURL.IsNull() && !config.GatewayURL.IsUnknown() {
		gatewayURL = config.GatewayURL.ValueString()
	}
	if gatewayURL == "" {
		resp.Diagnostics.AddError(
			"Missing MeshGuard Gateway URL",
			"The provider requires a gateway_url to be set in the provider configuration or via the MESHGUARD_GATEWAY_URL environment variable.",
		)
	}

	// Resolve admin_token: config > env
	adminToken := os.Getenv("MESHGUARD_ADMIN_TOKEN")
	if !config.AdminToken.IsNull() && !config.AdminToken.IsUnknown() {
		adminToken = config.AdminToken.ValueString()
	}
	if adminToken == "" {
		resp.Diagnostics.AddError(
			"Missing MeshGuard Admin Token",
			"The provider requires an admin_token to be set in the provider configuration or via the MESHGUARD_ADMIN_TOKEN environment variable.",
		)
	}

	if resp.Diagnostics.HasError() {
		return
	}

	// Normalise URL: strip trailing slash
	gatewayURL = strings.TrimRight(gatewayURL, "/")

	client := &MeshGuardClient{
		HTTPClient: &http.Client{
			Timeout: 30 * time.Second,
		},
		GatewayURL: gatewayURL,
		AdminToken: adminToken,
	}

	resp.DataSourceData = client
	resp.ResourceData = client
}

func (p *MeshGuardProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		NewAgentResource,
		NewPolicyResource,
		NewAlertChannelResource,
	}
}

func (p *MeshGuardProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		NewAgentsDataSource,
		NewPoliciesDataSource,
	}
}

// ---------------------------------------------------------------------------
// HTTP helper methods on MeshGuardClient
// ---------------------------------------------------------------------------

// newRequest creates an authenticated HTTP request against the admin API.
func (c *MeshGuardClient) newRequest(ctx context.Context, method, path string, body *strings.Reader) (*http.Request, error) {
	url := fmt.Sprintf("%s/admin%s", c.GatewayURL, path)

	var req *http.Request
	var err error
	if body != nil {
		req, err = http.NewRequestWithContext(ctx, method, url, body)
	} else {
		req, err = http.NewRequestWithContext(ctx, method, url, nil)
	}
	if err != nil {
		return nil, err
	}

	req.Header.Set("X-Admin-Token", c.AdminToken)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "terraform-provider-meshguard")

	return req, nil
}
