package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

var (
	_ resource.Resource                = &PolicyResource{}
	_ resource.ResourceWithImportState = &PolicyResource{}
)

func NewPolicyResource() resource.Resource {
	return &PolicyResource{}
}

type PolicyResource struct {
	client *MeshGuardClient
}

type PolicyResourceModel struct {
	ID            types.String `tfsdk:"id"`
	Name          types.String `tfsdk:"name"`
	Content       types.String `tfsdk:"content"`
	Description   types.String `tfsdk:"description"`
	CreatedAt     types.String `tfsdk:"created_at"`
	UpdatedAt     types.String `tfsdk:"updated_at"`
	RuleCount     types.Int64  `tfsdk:"rule_count"`
	VersionNumber types.Int64  `tfsdk:"version_number"`
	IsActive      types.Bool   `tfsdk:"is_active"`
}

func (r *PolicyResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_policy"
}

func (r *PolicyResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a MeshGuard YAML policy. Policies define rules for how the gateway evaluates AI agent requests.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "The unique identifier of the policy.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"name": schema.StringAttribute{
				Description: "The policy name. Used as the unique key for the policy within the organization.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"content": schema.StringAttribute{
				Description: "The YAML policy content. Must be a valid MeshGuard policy document.",
				Required:    true,
			},
			"description": schema.StringAttribute{
				Description: "A human-readable description of the policy.",
				Optional:    true,
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"created_at": schema.StringAttribute{
				Description: "ISO 8601 timestamp of when the policy was created.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"updated_at": schema.StringAttribute{
				Description: "ISO 8601 timestamp of when the policy was last updated.",
				Computed:    true,
			},
			"rule_count": schema.Int64Attribute{
				Description: "Number of rules defined in the policy.",
				Computed:    true,
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.UseStateForUnknown(),
				},
			},
			"version_number": schema.Int64Attribute{
				Description: "The current version number of the policy. Incremented on each update.",
				Computed:    true,
			},
			"is_active": schema.BoolAttribute{
				Description: "Whether the policy is actively enforced.",
				Computed:    true,
			},
		},
	}
}

func (r *PolicyResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	client, ok := req.ProviderData.(*MeshGuardClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Resource Configure Type",
			fmt.Sprintf("Expected *MeshGuardClient, got: %T.", req.ProviderData),
		)
		return
	}

	r.client = client
}

func (r *PolicyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan PolicyResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	body := map[string]interface{}{
		"name": plan.Name.ValueString(),
		"yaml": plan.Content.ValueString(),
	}

	bodyJSON, err := json.Marshal(body)
	if err != nil {
		resp.Diagnostics.AddError("Marshal Error", fmt.Sprintf("Unable to marshal request body: %s", err))
		return
	}

	tflog.Debug(ctx, "Creating MeshGuard policy", map[string]interface{}{
		"name": plan.Name.ValueString(),
	})

	httpReq, err := r.client.newRequest(ctx, "POST", "/policies", strings.NewReader(string(bodyJSON)))
	if err != nil {
		resp.Diagnostics.AddError("Request Error", fmt.Sprintf("Unable to create request: %s", err))
		return
	}

	httpResp, err := r.client.HTTPClient.Do(httpReq)
	if err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to create policy: %s", err))
		return
	}
	defer httpResp.Body.Close()

	respBody, err := io.ReadAll(httpResp.Body)
	if err != nil {
		resp.Diagnostics.AddError("Read Error", fmt.Sprintf("Unable to read response body: %s", err))
		return
	}

	if httpResp.StatusCode != 201 {
		resp.Diagnostics.AddError(
			"API Error",
			fmt.Sprintf("MeshGuard API returned status %d: %s", httpResp.StatusCode, string(respBody)),
		)
		return
	}

	var result struct {
		Policy policyAPIResponse `json:"policy"`
	}

	if err := json.Unmarshal(respBody, &result); err != nil {
		resp.Diagnostics.AddError("Parse Error", fmt.Sprintf("Unable to parse response: %s", err))
		return
	}

	r.mapAPIResponseToModel(&plan, &result.Policy)

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *PolicyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state PolicyResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Reading MeshGuard policy", map[string]interface{}{
		"name": state.Name.ValueString(),
	})

	httpReq, err := r.client.newRequest(ctx, "GET", fmt.Sprintf("/policies/%s", state.Name.ValueString()), nil)
	if err != nil {
		resp.Diagnostics.AddError("Request Error", fmt.Sprintf("Unable to create request: %s", err))
		return
	}

	httpResp, err := r.client.HTTPClient.Do(httpReq)
	if err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read policy: %s", err))
		return
	}
	defer httpResp.Body.Close()

	if httpResp.StatusCode == 404 {
		resp.State.RemoveResource(ctx)
		return
	}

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
		Policy policyAPIResponse `json:"policy"`
		Scope  string            `json:"scope"`
	}

	if err := json.Unmarshal(respBody, &result); err != nil {
		resp.Diagnostics.AddError("Parse Error", fmt.Sprintf("Unable to parse response: %s", err))
		return
	}

	r.mapAPIResponseToModel(&state, &result.Policy)

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *PolicyResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan PolicyResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// The API uses POST (upsert) to update a policy.
	body := map[string]interface{}{
		"name": plan.Name.ValueString(),
		"yaml": plan.Content.ValueString(),
	}

	bodyJSON, err := json.Marshal(body)
	if err != nil {
		resp.Diagnostics.AddError("Marshal Error", fmt.Sprintf("Unable to marshal request body: %s", err))
		return
	}

	tflog.Debug(ctx, "Updating MeshGuard policy", map[string]interface{}{
		"name": plan.Name.ValueString(),
	})

	httpReq, err := r.client.newRequest(ctx, "POST", "/policies", strings.NewReader(string(bodyJSON)))
	if err != nil {
		resp.Diagnostics.AddError("Request Error", fmt.Sprintf("Unable to create request: %s", err))
		return
	}

	httpResp, err := r.client.HTTPClient.Do(httpReq)
	if err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to update policy: %s", err))
		return
	}
	defer httpResp.Body.Close()

	respBody, err := io.ReadAll(httpResp.Body)
	if err != nil {
		resp.Diagnostics.AddError("Read Error", fmt.Sprintf("Unable to read response body: %s", err))
		return
	}

	if httpResp.StatusCode != 201 && httpResp.StatusCode != 200 {
		resp.Diagnostics.AddError(
			"API Error",
			fmt.Sprintf("MeshGuard API returned status %d: %s", httpResp.StatusCode, string(respBody)),
		)
		return
	}

	var result struct {
		Policy policyAPIResponse `json:"policy"`
	}

	if err := json.Unmarshal(respBody, &result); err != nil {
		resp.Diagnostics.AddError("Parse Error", fmt.Sprintf("Unable to parse response: %s", err))
		return
	}

	r.mapAPIResponseToModel(&plan, &result.Policy)

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *PolicyResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state PolicyResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Deleting MeshGuard policy", map[string]interface{}{
		"name": state.Name.ValueString(),
	})

	httpReq, err := r.client.newRequest(ctx, "DELETE", fmt.Sprintf("/policies/%s", state.Name.ValueString()), nil)
	if err != nil {
		resp.Diagnostics.AddError("Request Error", fmt.Sprintf("Unable to create request: %s", err))
		return
	}

	httpResp, err := r.client.HTTPClient.Do(httpReq)
	if err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to delete policy: %s", err))
		return
	}
	defer httpResp.Body.Close()

	if httpResp.StatusCode != 200 && httpResp.StatusCode != 404 {
		respBody, _ := io.ReadAll(httpResp.Body)
		resp.Diagnostics.AddError(
			"API Error",
			fmt.Sprintf("MeshGuard API returned status %d: %s", httpResp.StatusCode, string(respBody)),
		)
	}
}

func (r *PolicyResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	// Import by policy name.
	resource.ImportStatePassthroughID(ctx, path.Root("name"), req, resp)
}

// ---------------------------------------------------------------------------
// Internal helpers
// ---------------------------------------------------------------------------

type policyAPIResponse struct {
	ID            string      `json:"id"`
	Name          string      `json:"name"`
	Version       string      `json:"version"`
	VersionNumber json.Number `json:"versionNumber"`
	Description   string      `json:"description"`
	IsActive      bool        `json:"isActive"`
	CreatedAt     string      `json:"createdAt"`
	UpdatedAt     string      `json:"updatedAt"`
	// Global policy fields
	RulesCount    json.Number `json:"rulesCount"`
	DefaultEffect string     `json:"defaultEffect"`
	// Rules array (for org policies that include it)
	Rules []json.RawMessage `json:"rules"`
}

func (r *PolicyResource) mapAPIResponseToModel(model *PolicyResourceModel, p *policyAPIResponse) {
	if p.ID != "" {
		model.ID = types.StringValue(p.ID)
	}
	model.Name = types.StringValue(p.Name)

	if p.Description != "" {
		model.Description = types.StringValue(p.Description)
	}
	if p.CreatedAt != "" {
		model.CreatedAt = types.StringValue(p.CreatedAt)
	}
	if p.UpdatedAt != "" {
		model.UpdatedAt = types.StringValue(p.UpdatedAt)
	}

	model.IsActive = types.BoolValue(p.IsActive)

	// Rule count: prefer explicit rulesCount, fall back to len(rules)
	if rc, err := p.RulesCount.Int64(); err == nil && rc > 0 {
		model.RuleCount = types.Int64Value(rc)
	} else if len(p.Rules) > 0 {
		model.RuleCount = types.Int64Value(int64(len(p.Rules)))
	} else {
		model.RuleCount = types.Int64Value(0)
	}

	if vn, err := p.VersionNumber.Int64(); err == nil {
		model.VersionNumber = types.Int64Value(vn)
	} else {
		model.VersionNumber = types.Int64Value(1)
	}
}
