package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

var (
	_ resource.Resource                = &AlertChannelResource{}
	_ resource.ResourceWithImportState = &AlertChannelResource{}
)

func NewAlertChannelResource() resource.Resource {
	return &AlertChannelResource{}
}

type AlertChannelResource struct {
	client *MeshGuardClient
}

type AlertChannelResourceModel struct {
	ID                  types.String `tfsdk:"id"`
	Type                types.String `tfsdk:"type"`
	Endpoint            types.String `tfsdk:"endpoint"`
	Triggers            types.List   `tfsdk:"triggers"`
	Severity            types.String `tfsdk:"severity"`
	SlackChannel        types.String `tfsdk:"slack_channel"`
	WebhookSecret       types.String `tfsdk:"webhook_secret"`
	PagerdutyRoutingKey types.String `tfsdk:"pagerduty_routing_key"`
	EmailTo             types.List   `tfsdk:"email_to"`
	Enabled             types.Bool   `tfsdk:"enabled"`
}

func (r *AlertChannelResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_alert_channel"
}

func (r *AlertChannelResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a MeshGuard alert channel. Alert channels define where and how notifications are sent when policy events occur.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "The unique identifier of the alert channel.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"type": schema.StringAttribute{
				Description: "The type of alert channel. Valid values: slack, webhook, pagerduty, email.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.OneOf("slack", "webhook", "pagerduty", "email"),
				},
			},
			"endpoint": schema.StringAttribute{
				Description: "The endpoint URL for the alert channel (webhook URL, Slack webhook URL, PagerDuty events API URL, or SMTP host).",
				Required:    true,
				Sensitive:   true,
			},
			"triggers": schema.ListAttribute{
				Description: "List of event triggers for this channel. Valid values: deny, error, rate_limit, all.",
				Optional:    true,
				Computed:    true,
				ElementType: types.StringType,
				PlanModifiers: []planmodifier.List{
					listplanmodifier.UseStateForUnknown(),
				},
			},
			"severity": schema.StringAttribute{
				Description: "Minimum severity level to trigger alerts. Valid values: info, warning, critical.",
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString("warning"),
				Validators: []validator.String{
					stringvalidator.OneOf("info", "warning", "critical"),
				},
			},
			"slack_channel": schema.StringAttribute{
				Description: "Slack channel to post alerts to (only for type=slack).",
				Optional:    true,
			},
			"webhook_secret": schema.StringAttribute{
				Description: "HMAC secret for signing webhook payloads (only for type=webhook).",
				Optional:    true,
				Sensitive:   true,
			},
			"pagerduty_routing_key": schema.StringAttribute{
				Description: "PagerDuty routing key for the integration (only for type=pagerduty).",
				Optional:    true,
				Sensitive:   true,
			},
			"email_to": schema.ListAttribute{
				Description: "List of email addresses to send alerts to (only for type=email).",
				Optional:    true,
				ElementType: types.StringType,
			},
			"enabled": schema.BoolAttribute{
				Description: "Whether the alert channel is enabled.",
				Computed:    true,
			},
		},
	}
}

func (r *AlertChannelResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *AlertChannelResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan AlertChannelResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	body := r.buildRequestBody(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	bodyJSON, err := json.Marshal(body)
	if err != nil {
		resp.Diagnostics.AddError("Marshal Error", fmt.Sprintf("Unable to marshal request body: %s", err))
		return
	}

	tflog.Debug(ctx, "Creating MeshGuard alert channel", map[string]interface{}{
		"type": plan.Type.ValueString(),
	})

	httpReq, err := r.client.newRequest(ctx, "POST", "/alerts/channels", strings.NewReader(string(bodyJSON)))
	if err != nil {
		resp.Diagnostics.AddError("Request Error", fmt.Sprintf("Unable to create request: %s", err))
		return
	}

	httpResp, err := r.client.HTTPClient.Do(httpReq)
	if err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to create alert channel: %s", err))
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
		Channel alertChannelAPIResponse `json:"channel"`
	}

	if err := json.Unmarshal(respBody, &result); err != nil {
		resp.Diagnostics.AddError("Parse Error", fmt.Sprintf("Unable to parse response: %s", err))
		return
	}

	r.mapAPIResponseToModel(ctx, &plan, &result.Channel, resp)

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *AlertChannelResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state AlertChannelResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Reading MeshGuard alert channel", map[string]interface{}{
		"id": state.ID.ValueString(),
	})

	httpReq, err := r.client.newRequest(ctx, "GET", fmt.Sprintf("/alerts/channels/%s", state.ID.ValueString()), nil)
	if err != nil {
		resp.Diagnostics.AddError("Request Error", fmt.Sprintf("Unable to create request: %s", err))
		return
	}

	httpResp, err := r.client.HTTPClient.Do(httpReq)
	if err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read alert channel: %s", err))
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
		Channel alertChannelAPIResponse `json:"channel"`
	}

	if err := json.Unmarshal(respBody, &result); err != nil {
		resp.Diagnostics.AddError("Parse Error", fmt.Sprintf("Unable to parse response: %s", err))
		return
	}

	r.mapAPIResponseToModel(ctx, &state, &result.Channel, resp)

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *AlertChannelResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan AlertChannelResourceModel
	var state AlertChannelResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	body := r.buildRequestBody(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	bodyJSON, err := json.Marshal(body)
	if err != nil {
		resp.Diagnostics.AddError("Marshal Error", fmt.Sprintf("Unable to marshal request body: %s", err))
		return
	}

	tflog.Debug(ctx, "Updating MeshGuard alert channel", map[string]interface{}{
		"id": state.ID.ValueString(),
	})

	httpReq, err := r.client.newRequest(ctx, "PATCH", fmt.Sprintf("/alerts/channels/%s", state.ID.ValueString()), strings.NewReader(string(bodyJSON)))
	if err != nil {
		resp.Diagnostics.AddError("Request Error", fmt.Sprintf("Unable to create request: %s", err))
		return
	}

	httpResp, err := r.client.HTTPClient.Do(httpReq)
	if err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to update alert channel: %s", err))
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
		Channel alertChannelAPIResponse `json:"channel"`
	}

	if err := json.Unmarshal(respBody, &result); err != nil {
		resp.Diagnostics.AddError("Parse Error", fmt.Sprintf("Unable to parse response: %s", err))
		return
	}

	plan.ID = state.ID
	r.mapAPIResponseToModel(ctx, &plan, &result.Channel, resp)

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *AlertChannelResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state AlertChannelResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Deleting MeshGuard alert channel", map[string]interface{}{
		"id": state.ID.ValueString(),
	})

	httpReq, err := r.client.newRequest(ctx, "DELETE", fmt.Sprintf("/alerts/channels/%s", state.ID.ValueString()), nil)
	if err != nil {
		resp.Diagnostics.AddError("Request Error", fmt.Sprintf("Unable to create request: %s", err))
		return
	}

	httpResp, err := r.client.HTTPClient.Do(httpReq)
	if err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to delete alert channel: %s", err))
		return
	}
	defer httpResp.Body.Close()

	if httpResp.StatusCode != 200 && httpResp.StatusCode != 204 && httpResp.StatusCode != 404 {
		respBody, _ := io.ReadAll(httpResp.Body)
		resp.Diagnostics.AddError(
			"API Error",
			fmt.Sprintf("MeshGuard API returned status %d: %s", httpResp.StatusCode, string(respBody)),
		)
	}
}

func (r *AlertChannelResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// ---------------------------------------------------------------------------
// Internal helpers
// ---------------------------------------------------------------------------

type alertChannelAPIResponse struct {
	ID                  string   `json:"id"`
	Type                string   `json:"type"`
	Endpoint            string   `json:"endpoint"`
	Triggers            []string `json:"triggers"`
	Severity            string   `json:"severity"`
	SlackChannel        string   `json:"slackChannel"`
	WebhookSecret       string   `json:"webhookSecret"`
	PagerdutyRoutingKey string   `json:"pagerdutyRoutingKey"`
	EmailTo             []string `json:"emailTo"`
	Enabled             bool     `json:"enabled"`
}

func (r *AlertChannelResource) buildRequestBody(ctx context.Context, model *AlertChannelResourceModel, diags *diag.Diagnostics) map[string]interface{} {
	body := map[string]interface{}{
		"type":     model.Type.ValueString(),
		"endpoint": model.Endpoint.ValueString(),
	}

	if !model.Severity.IsNull() && !model.Severity.IsUnknown() {
		body["severity"] = model.Severity.ValueString()
	}

	if !model.Triggers.IsNull() && !model.Triggers.IsUnknown() {
		var triggers []string
		diags.Append(model.Triggers.ElementsAs(ctx, &triggers, false)...)
		body["triggers"] = triggers
	}

	if !model.SlackChannel.IsNull() && !model.SlackChannel.IsUnknown() {
		body["slackChannel"] = model.SlackChannel.ValueString()
	}

	if !model.WebhookSecret.IsNull() && !model.WebhookSecret.IsUnknown() {
		body["webhookSecret"] = model.WebhookSecret.ValueString()
	}

	if !model.PagerdutyRoutingKey.IsNull() && !model.PagerdutyRoutingKey.IsUnknown() {
		body["pagerdutyRoutingKey"] = model.PagerdutyRoutingKey.ValueString()
	}

	if !model.EmailTo.IsNull() && !model.EmailTo.IsUnknown() {
		var emailTo []string
		diags.Append(model.EmailTo.ElementsAs(ctx, &emailTo, false)...)
		body["emailTo"] = emailTo
	}

	return body
}

func (r *AlertChannelResource) mapAPIResponseToModel(ctx context.Context, model *AlertChannelResourceModel, ch *alertChannelAPIResponse, resp interface{}) {
	if ch.ID != "" {
		model.ID = types.StringValue(ch.ID)
	}
	model.Type = types.StringValue(ch.Type)
	// Preserve endpoint from plan (API may redact it).
	if ch.Endpoint != "" {
		model.Endpoint = types.StringValue(ch.Endpoint)
	}
	model.Severity = types.StringValue(ch.Severity)
	model.Enabled = types.BoolValue(ch.Enabled)

	if ch.Triggers != nil {
		triggersList, _ := types.ListValueFrom(ctx, types.StringType, ch.Triggers)
		model.Triggers = triggersList
	} else {
		model.Triggers, _ = types.ListValueFrom(ctx, types.StringType, []string{})
	}

	if ch.SlackChannel != "" {
		model.SlackChannel = types.StringValue(ch.SlackChannel)
	}
	if ch.PagerdutyRoutingKey != "" {
		model.PagerdutyRoutingKey = types.StringValue(ch.PagerdutyRoutingKey)
	}
	if ch.EmailTo != nil {
		emailToList, _ := types.ListValueFrom(ctx, types.StringType, ch.EmailTo)
		model.EmailTo = emailToList
	}
}
