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

var _ datasource.DataSource = &PoliciesDataSource{}

func NewPoliciesDataSource() datasource.DataSource {
	return &PoliciesDataSource{}
}

type PoliciesDataSource struct {
	client *MeshGuardClient
}

type PoliciesDataSourceModel struct {
	Policies    []PolicyDataModel `tfsdk:"policies"`
	GlobalCount types.Int64       `tfsdk:"global_count"`
	OrgCount    types.Int64       `tfsdk:"org_count"`
}

type PolicyDataModel struct {
	ID            types.String `tfsdk:"id"`
	Name          types.String `tfsdk:"name"`
	Description   types.String `tfsdk:"description"`
	Scope         types.String `tfsdk:"scope"`
	RulesCount    types.Int64  `tfsdk:"rules_count"`
	VersionNumber types.Int64  `tfsdk:"version_number"`
	IsActive      types.Bool   `tfsdk:"is_active"`
	CreatedAt     types.String `tfsdk:"created_at"`
	UpdatedAt     types.String `tfsdk:"updated_at"`
}

func (d *PoliciesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_policies"
}

func (d *PoliciesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists all MeshGuard policies, including both global and organization-scoped policies.",
		Attributes: map[string]schema.Attribute{
			"global_count": schema.Int64Attribute{
				Description: "Number of global (built-in) policies.",
				Computed:    true,
			},
			"org_count": schema.Int64Attribute{
				Description: "Number of organization-specific policies.",
				Computed:    true,
			},
			"policies": schema.ListNestedAttribute{
				Description: "List of policies.",
				Computed:    true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							Description: "Policy ID (only present for org-scoped policies).",
							Computed:    true,
						},
						"name": schema.StringAttribute{
							Description: "Policy name.",
							Computed:    true,
						},
						"description": schema.StringAttribute{
							Description: "Policy description.",
							Computed:    true,
						},
						"scope": schema.StringAttribute{
							Description: "Policy scope: global or org.",
							Computed:    true,
						},
						"rules_count": schema.Int64Attribute{
							Description: "Number of rules in the policy.",
							Computed:    true,
						},
						"version_number": schema.Int64Attribute{
							Description: "Policy version number.",
							Computed:    true,
						},
						"is_active": schema.BoolAttribute{
							Description: "Whether the policy is active.",
							Computed:    true,
						},
						"created_at": schema.StringAttribute{
							Description: "ISO 8601 creation timestamp.",
							Computed:    true,
						},
						"updated_at": schema.StringAttribute{
							Description: "ISO 8601 last update timestamp.",
							Computed:    true,
						},
					},
				},
			},
		},
	}
}

func (d *PoliciesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *PoliciesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config PoliciesDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Listing MeshGuard policies")

	httpReq, err := d.client.newRequest(ctx, "GET", "/policies", nil)
	if err != nil {
		resp.Diagnostics.AddError("Request Error", fmt.Sprintf("Unable to create request: %s", err))
		return
	}

	httpResp, err := d.client.HTTPClient.Do(httpReq)
	if err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to list policies: %s", err))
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
		Policies []struct {
			ID            string      `json:"id"`
			Name          string      `json:"name"`
			Description   string      `json:"description"`
			Scope         string      `json:"scope"`
			RulesCount    json.Number `json:"rulesCount"`
			VersionNumber json.Number `json:"versionNumber"`
			IsActive      bool        `json:"isActive"`
			CreatedAt     string      `json:"createdAt"`
			UpdatedAt     string      `json:"updatedAt"`
		} `json:"policies"`
		GlobalCount int `json:"globalCount"`
		OrgCount    int `json:"orgCount"`
	}

	if err := json.Unmarshal(respBody, &result); err != nil {
		resp.Diagnostics.AddError("Parse Error", fmt.Sprintf("Unable to parse response: %s", err))
		return
	}

	config.GlobalCount = types.Int64Value(int64(result.GlobalCount))
	config.OrgCount = types.Int64Value(int64(result.OrgCount))
	config.Policies = make([]PolicyDataModel, len(result.Policies))

	for i, p := range result.Policies {
		policy := PolicyDataModel{
			Name:  types.StringValue(p.Name),
			Scope: types.StringValue(p.Scope),
		}

		if p.ID != "" {
			policy.ID = types.StringValue(p.ID)
		} else {
			policy.ID = types.StringNull()
		}

		if p.Description != "" {
			policy.Description = types.StringValue(p.Description)
		} else {
			policy.Description = types.StringNull()
		}

		if rc, err := p.RulesCount.Int64(); err == nil {
			policy.RulesCount = types.Int64Value(rc)
		} else {
			policy.RulesCount = types.Int64Value(0)
		}

		if vn, err := p.VersionNumber.Int64(); err == nil {
			policy.VersionNumber = types.Int64Value(vn)
		} else {
			policy.VersionNumber = types.Int64Value(0)
		}

		policy.IsActive = types.BoolValue(p.IsActive)

		if p.CreatedAt != "" {
			policy.CreatedAt = types.StringValue(p.CreatedAt)
		} else {
			policy.CreatedAt = types.StringNull()
		}

		if p.UpdatedAt != "" {
			policy.UpdatedAt = types.StringValue(p.UpdatedAt)
		} else {
			policy.UpdatedAt = types.StringNull()
		}

		config.Policies[i] = policy
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}
