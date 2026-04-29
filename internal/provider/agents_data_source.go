package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

var _ datasource.DataSource = &AgentsDataSource{}

func NewAgentsDataSource() datasource.DataSource {
	return &AgentsDataSource{}
}

type AgentsDataSource struct {
	client *MeshGuardClient
}

type AgentsDataSourceModel struct {
	TrustTier      types.String       `tfsdk:"trust_tier"`
	IncludeRevoked types.Bool         `tfsdk:"include_revoked"`
	Agents         []AgentDataModel   `tfsdk:"agents"`
	Count          types.Int64        `tfsdk:"count"`
}

type AgentDataModel struct {
	ID        types.String `tfsdk:"id"`
	Name      types.String `tfsdk:"name"`
	TrustTier types.String `tfsdk:"trust_tier"`
	Tags      types.List   `tfsdk:"tags"`
	CreatedAt types.String `tfsdk:"created_at"`
	RevokedAt types.String `tfsdk:"revoked_at"`
}

func (d *AgentsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_agents"
}

func (d *AgentsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists all MeshGuard agents. Supports optional filtering by trust tier.",
		Attributes: map[string]schema.Attribute{
			"trust_tier": schema.StringAttribute{
				Description: "Optional filter by trust tier (unverified, verified, trusted, privileged).",
				Optional:    true,
			},
			"include_revoked": schema.BoolAttribute{
				Description: "Whether to include revoked agents. Defaults to false.",
				Optional:    true,
			},
			"count": schema.Int64Attribute{
				Description: "Total number of agents returned.",
				Computed:    true,
			},
			"agents": schema.ListNestedAttribute{
				Description: "List of agents.",
				Computed:    true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							Description: "Agent ID.",
							Computed:    true,
						},
						"name": schema.StringAttribute{
							Description: "Agent name.",
							Computed:    true,
						},
						"trust_tier": schema.StringAttribute{
							Description: "Agent trust tier.",
							Computed:    true,
						},
						"tags": schema.ListAttribute{
							Description: "Agent tags.",
							Computed:    true,
							ElementType: types.StringType,
						},
						"created_at": schema.StringAttribute{
							Description: "ISO 8601 creation timestamp.",
							Computed:    true,
						},
						"revoked_at": schema.StringAttribute{
							Description: "ISO 8601 revocation timestamp, if revoked.",
							Computed:    true,
						},
					},
				},
			},
		},
	}
}

func (d *AgentsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	client, ok := req.ProviderData.(*MeshGuardClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected DataSource Configure Type",
			fmt.Sprintf("Expected *MeshGuardClient, got: %T.", req.ProviderData),
		)
		return
	}

	d.client = client
}

func (d *AgentsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config AgentsDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Build query string
	queryParts := []string{}
	if !config.TrustTier.IsNull() && !config.TrustTier.IsUnknown() {
		queryParts = append(queryParts, fmt.Sprintf("trust_tier=%s", config.TrustTier.ValueString()))
	}
	if !config.IncludeRevoked.IsNull() && !config.IncludeRevoked.IsUnknown() && config.IncludeRevoked.ValueBool() {
		queryParts = append(queryParts, "include_revoked=true")
	}

	path := "/agents"
	if len(queryParts) > 0 {
		path += "?"
		for i, part := range queryParts {
			if i > 0 {
				path += "&"
			}
			path += part
		}
	}

	tflog.Debug(ctx, "Listing MeshGuard agents", map[string]interface{}{
		"path": path,
	})

	httpReq, err := d.client.newRequest(ctx, "GET", path, nil)
	if err != nil {
		resp.Diagnostics.AddError("Request Error", fmt.Sprintf("Unable to create request: %s", err))
		return
	}

	httpResp, err := d.client.HTTPClient.Do(httpReq)
	if err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to list agents: %s", err))
		return
	}
	defer httpResp.Body.Close()

	respBody, err := io.ReadAll(httpResp.Body)
	if err != nil {
		resp.Diagnostics.AddError("Read Error", fmt.Sprintf("Unable to read response body: %s", err))
		return
	}

	if httpResp.StatusCode != 200 {
		resp.Diagnostics.AddError(
			"API Error",
			fmt.Sprintf("MeshGuard API returned status %d: %s", httpResp.StatusCode, string(respBody)),
		)
		return
	}

	var result struct {
		Agents []struct {
			ID        string   `json:"id"`
			Name      string   `json:"name"`
			TrustTier string   `json:"trustTier"`
			Tags      []string `json:"tags"`
			CreatedAt string   `json:"createdAt"`
			RevokedAt *string  `json:"revokedAt"`
		} `json:"agents"`
		Count int `json:"count"`
	}

	if err := json.Unmarshal(respBody, &result); err != nil {
		resp.Diagnostics.AddError("Parse Error", fmt.Sprintf("Unable to parse response: %s", err))
		return
	}

	config.Count = types.Int64Value(int64(result.Count))
	config.Agents = make([]AgentDataModel, len(result.Agents))

	for i, a := range result.Agents {
		agent := AgentDataModel{
			ID:        types.StringValue(a.ID),
			Name:      types.StringValue(a.Name),
			TrustTier: types.StringValue(a.TrustTier),
			CreatedAt: types.StringValue(a.CreatedAt),
		}

		if a.Tags != nil {
			tagsList, diags := types.ListValueFrom(ctx, types.StringType, a.Tags)
			resp.Diagnostics.Append(diags...)
			agent.Tags = tagsList
		} else {
			agent.Tags, _ = types.ListValueFrom(ctx, types.StringType, []string{})
		}

		if a.RevokedAt != nil {
			agent.RevokedAt = types.StringValue(*a.RevokedAt)
		} else {
			agent.RevokedAt = types.StringNull()
		}

		config.Agents[i] = agent
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}
