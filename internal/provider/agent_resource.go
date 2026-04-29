package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// Ensure provider-defined types fully satisfy framework interfaces.
var (
	_ resource.Resource                = &AgentResource{}
	_ resource.ResourceWithImportState = &AgentResource{}
)

// NewAgentResource returns a new agent resource.
func NewAgentResource() resource.Resource {
	return &AgentResource{}
}

// AgentResource defines the resource implementation.
type AgentResource struct {
	client *MeshGuardClient
}

// AgentResourceModel maps the resource schema data.
type AgentResourceModel struct {
	ID        types.String `tfsdk:"id"`
	Name      types.String `tfsdk:"name"`
	TrustTier types.String `tfsdk:"trust_tier"`
	Tags      types.List   `tfsdk:"tags"`
	Metadata  types.Map    `tfsdk:"metadata"`
	APIKey    types.String `tfsdk:"api_key"`
	CreatedAt types.String `tfsdk:"created_at"`
}

func (r *AgentResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_agent"
}

func (r *AgentResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a MeshGuard agent. Agents represent AI systems that communicate through the MeshGuard gateway.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "The unique identifier of the agent.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"name": schema.StringAttribute{
				Description: "The display name of the agent.",
				Required:    true,
			},
			"trust_tier": schema.StringAttribute{
				Description: "The trust tier assigned to the agent. Valid values: unverified, verified, trusted, privileged.",
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString("unverified"),
				Validators: []validator.String{
					stringvalidator.OneOf("unverified", "verified", "trusted", "privileged"),
				},
			},
			"tags": schema.ListAttribute{
				Description: "A list of tags associated with the agent.",
				Optional:    true,
				Computed:    true,
				ElementType: types.StringType,
				PlanModifiers: []planmodifier.List{
					listplanmodifier.UseStateForUnknown(),
				},
			},
			"metadata": schema.MapAttribute{
				Description: "Arbitrary key-value metadata attached to the agent.",
				Optional:    true,
				Computed:    true,
				ElementType: types.StringType,
				PlanModifiers: []planmodifier.Map{
					mapplanmodifier.UseStateForUnknown(),
				},
			},
			"api_key": schema.StringAttribute{
				Description: "The agent API token (JWT). Only available at creation time.",
				Computed:    true,
				Sensitive:   true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"created_at": schema.StringAttribute{
				Description: "ISO 8601 timestamp of when the agent was created.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
		},
	}
}

func (r *AgentResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *AgentResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan AgentResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Build request body
	body := map[string]interface{}{
		"name": plan.Name.ValueString(),
	}

	if !plan.TrustTier.IsNull() && !plan.TrustTier.IsUnknown() {
		body["trustTier"] = plan.TrustTier.ValueString()
	}

	if !plan.Tags.IsNull() && !plan.Tags.IsUnknown() {
		var tags []string
		resp.Diagnostics.Append(plan.Tags.ElementsAs(ctx, &tags, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
		body["tags"] = tags
	}

	if !plan.Metadata.IsNull() && !plan.Metadata.IsUnknown() {
		var metadata map[string]string
		resp.Diagnostics.Append(plan.Metadata.ElementsAs(ctx, &metadata, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
		// Convert to map[string]interface{} for the API
		meta := make(map[string]interface{}, len(metadata))
		for k, v := range metadata {
			meta[k] = v
		}
		body["metadata"] = meta
	}

	bodyJSON, err := json.Marshal(body)
	if err != nil {
		resp.Diagnostics.AddError("Marshal Error", fmt.Sprintf("Unable to marshal request body: %s", err))
		return
	}

	tflog.Debug(ctx, "Creating MeshGuard agent", map[string]interface{}{
		"name": plan.Name.ValueString(),
	})

	httpReq, err := r.client.newRequest(ctx, "POST", "/agents", strings.NewReader(string(bodyJSON)))
	if err != nil {
		resp.Diagnostics.AddError("Request Error", fmt.Sprintf("Unable to create request: %s", err))
		return
	}

	httpResp, err := r.client.HTTPClient.Do(httpReq)
	if err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to create agent: %s", err))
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
		Agent struct {
			ID        string                 `json:"id"`
			Name      string                 `json:"name"`
			TrustTier string                 `json:"trustTier"`
			Tags      []string               `json:"tags"`
			Metadata  map[string]interface{} `json:"metadata"`
			CreatedAt string                 `json:"createdAt"`
		} `json:"agent"`
		Token string `json:"token"`
	}

	if err := json.Unmarshal(respBody, &result); err != nil {
		resp.Diagnostics.AddError("Parse Error", fmt.Sprintf("Unable to parse response: %s", err))
		return
	}

	plan.ID = types.StringValue(result.Agent.ID)
	plan.Name = types.StringValue(result.Agent.Name)
	plan.TrustTier = types.StringValue(result.Agent.TrustTier)
	plan.APIKey = types.StringValue(result.Token)
	plan.CreatedAt = types.StringValue(result.Agent.CreatedAt)

	// Set tags
	if result.Agent.Tags != nil {
		tagValues := make([]types.String, len(result.Agent.Tags))
		for i, t := range result.Agent.Tags {
			tagValues[i] = types.StringValue(t)
		}
		tagsList, diags := types.ListValueFrom(ctx, types.StringType, result.Agent.Tags)
		resp.Diagnostics.Append(diags...)
		plan.Tags = tagsList
	} else {
		plan.Tags, _ = types.ListValueFrom(ctx, types.StringType, []string{})
	}

	// Set metadata
	if result.Agent.Metadata != nil {
		metaMap := make(map[string]string, len(result.Agent.Metadata))
		for k, v := range result.Agent.Metadata {
			metaMap[k] = fmt.Sprintf("%v", v)
		}
		metaValue, diags := types.MapValueFrom(ctx, types.StringType, metaMap)
		resp.Diagnostics.Append(diags...)
		plan.Metadata = metaValue
	} else {
		plan.Metadata, _ = types.MapValueFrom(ctx, types.StringType, map[string]string{})
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *AgentResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state AgentResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Reading MeshGuard agent", map[string]interface{}{
		"id": state.ID.ValueString(),
	})

	httpReq, err := r.client.newRequest(ctx, "GET", fmt.Sprintf("/agents/%s", state.ID.ValueString()), nil)
	if err != nil {
		resp.Diagnostics.AddError("Request Error", fmt.Sprintf("Unable to create request: %s", err))
		return
	}

	httpResp, err := r.client.HTTPClient.Do(httpReq)
	if err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read agent: %s", err))
		return
	}
	defer httpResp.Body.Close()

	if httpResp.StatusCode == 404 {
		// Agent was deleted out of band — remove from state.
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
		Agent struct {
			ID        string                 `json:"id"`
			Name      string                 `json:"name"`
			TrustTier string                 `json:"trustTier"`
			Tags      []string               `json:"tags"`
			Metadata  map[string]interface{} `json:"metadata"`
			CreatedAt string                 `json:"createdAt"`
			RevokedAt *string                `json:"revokedAt"`
		} `json:"agent"`
	}

	if err := json.Unmarshal(respBody, &result); err != nil {
		resp.Diagnostics.AddError("Parse Error", fmt.Sprintf("Unable to parse response: %s", err))
		return
	}

	// If the agent has been revoked, treat it as deleted.
	if result.Agent.RevokedAt != nil {
		resp.State.RemoveResource(ctx)
		return
	}

	state.ID = types.StringValue(result.Agent.ID)
	state.Name = types.StringValue(result.Agent.Name)
	state.TrustTier = types.StringValue(result.Agent.TrustTier)
	state.CreatedAt = types.StringValue(result.Agent.CreatedAt)

	// Preserve api_key from state (not returned by GET)
	// state.APIKey stays as-is

	if result.Agent.Tags != nil {
		tagsList, diags := types.ListValueFrom(ctx, types.StringType, result.Agent.Tags)
		resp.Diagnostics.Append(diags...)
		state.Tags = tagsList
	} else {
		state.Tags, _ = types.ListValueFrom(ctx, types.StringType, []string{})
	}

	if result.Agent.Metadata != nil {
		metaMap := make(map[string]string, len(result.Agent.Metadata))
		for k, v := range result.Agent.Metadata {
			metaMap[k] = fmt.Sprintf("%v", v)
		}
		metaValue, diags := types.MapValueFrom(ctx, types.StringType, metaMap)
		resp.Diagnostics.Append(diags...)
		state.Metadata = metaValue
	} else {
		state.Metadata, _ = types.MapValueFrom(ctx, types.StringType, map[string]string{})
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *AgentResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan AgentResourceModel
	var state AgentResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	body := make(map[string]interface{})

	if plan.Name.ValueString() != state.Name.ValueString() {
		body["name"] = plan.Name.ValueString()
	}

	if plan.TrustTier.ValueString() != state.TrustTier.ValueString() {
		body["trustTier"] = plan.TrustTier.ValueString()
	}

	if !plan.Tags.Equal(state.Tags) {
		var tags []string
		resp.Diagnostics.Append(plan.Tags.ElementsAs(ctx, &tags, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
		body["tags"] = tags
	}

	if !plan.Metadata.Equal(state.Metadata) {
		var metadata map[string]string
		resp.Diagnostics.Append(plan.Metadata.ElementsAs(ctx, &metadata, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
		meta := make(map[string]interface{}, len(metadata))
		for k, v := range metadata {
			meta[k] = v
		}
		body["metadata"] = meta
	}

	if len(body) == 0 {
		// Nothing changed.
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
		return
	}

	bodyJSON, err := json.Marshal(body)
	if err != nil {
		resp.Diagnostics.AddError("Marshal Error", fmt.Sprintf("Unable to marshal request body: %s", err))
		return
	}

	tflog.Debug(ctx, "Updating MeshGuard agent", map[string]interface{}{
		"id": state.ID.ValueString(),
	})

	httpReq, err := r.client.newRequest(ctx, "PATCH", fmt.Sprintf("/agents/%s", state.ID.ValueString()), strings.NewReader(string(bodyJSON)))
	if err != nil {
		resp.Diagnostics.AddError("Request Error", fmt.Sprintf("Unable to create request: %s", err))
		return
	}

	httpResp, err := r.client.HTTPClient.Do(httpReq)
	if err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to update agent: %s", err))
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
		Agent struct {
			ID        string                 `json:"id"`
			Name      string                 `json:"name"`
			TrustTier string                 `json:"trustTier"`
			Tags      []string               `json:"tags"`
			Metadata  map[string]interface{} `json:"metadata"`
			CreatedAt string                 `json:"createdAt"`
		} `json:"agent"`
	}

	if err := json.Unmarshal(respBody, &result); err != nil {
		resp.Diagnostics.AddError("Parse Error", fmt.Sprintf("Unable to parse response: %s", err))
		return
	}

	plan.ID = state.ID
	plan.Name = types.StringValue(result.Agent.Name)
	plan.TrustTier = types.StringValue(result.Agent.TrustTier)
	plan.CreatedAt = state.CreatedAt
	plan.APIKey = state.APIKey // Preserve from original creation

	if result.Agent.Tags != nil {
		tagsList, diags := types.ListValueFrom(ctx, types.StringType, result.Agent.Tags)
		resp.Diagnostics.Append(diags...)
		plan.Tags = tagsList
	} else {
		plan.Tags, _ = types.ListValueFrom(ctx, types.StringType, []string{})
	}

	if result.Agent.Metadata != nil {
		metaMap := make(map[string]string, len(result.Agent.Metadata))
		for k, v := range result.Agent.Metadata {
			metaMap[k] = fmt.Sprintf("%v", v)
		}
		metaValue, diags := types.MapValueFrom(ctx, types.StringType, metaMap)
		resp.Diagnostics.Append(diags...)
		plan.Metadata = metaValue
	} else {
		plan.Metadata, _ = types.MapValueFrom(ctx, types.StringType, map[string]string{})
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *AgentResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state AgentResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Deleting (revoking) MeshGuard agent", map[string]interface{}{
		"id": state.ID.ValueString(),
	})

	httpReq, err := r.client.newRequest(ctx, "DELETE", fmt.Sprintf("/agents/%s", state.ID.ValueString()), nil)
	if err != nil {
		resp.Diagnostics.AddError("Request Error", fmt.Sprintf("Unable to create request: %s", err))
		return
	}

	httpResp, err := r.client.HTTPClient.Do(httpReq)
	if err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to delete agent: %s", err))
		return
	}
	defer httpResp.Body.Close()

	// 404 is acceptable — agent is already gone.
	if httpResp.StatusCode != 200 && httpResp.StatusCode != 404 {
		respBody, _ := io.ReadAll(httpResp.Body)
		resp.Diagnostics.AddError(
			"API Error",
			fmt.Sprintf("MeshGuard API returned status %d: %s", httpResp.StatusCode, string(respBody)),
		)
	}
}

func (r *AgentResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
