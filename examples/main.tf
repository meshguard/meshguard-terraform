terraform {
  required_providers {
    meshguard = {
      source = "registry.terraform.io/meshguard/meshguard"
    }
  }
}

# Configure the MeshGuard provider.
# Values can also be set via MESHGUARD_GATEWAY_URL and MESHGUARD_ADMIN_TOKEN.
provider "meshguard" {
  gateway_url = "https://gw.meshguard.app"
  admin_token = var.meshguard_admin_token
}

variable "meshguard_admin_token" {
  description = "MeshGuard admin API token"
  type        = string
  sensitive   = true
}

# ---------------------------------------------------------------------------
# Agents
# ---------------------------------------------------------------------------

resource "meshguard_agent" "code_reviewer" {
  name       = "code-reviewer"
  trust_tier = "verified"
  tags       = ["ci", "code-review"]
  metadata = {
    team        = "platform"
    environment = "production"
  }
}

resource "meshguard_agent" "summarizer" {
  name       = "doc-summarizer"
  trust_tier = "trusted"
  tags       = ["docs"]
}

# ---------------------------------------------------------------------------
# Policies
# ---------------------------------------------------------------------------

resource "meshguard_policy" "code_review_policy" {
  name = "code-review-policy"
  content = yamlencode({
    name        = "code-review-policy"
    version     = "1.0"
    description = "Policy for code review agents"
    appliesTo   = ["code-reviewer"]
    defaultEffect = "deny"
    rules = [
      {
        name   = "allow-read-repos"
        effect = "allow"
        conditions = {
          action = ["read"]
          path   = ["/api/repos/*"]
        }
      },
      {
        name   = "allow-post-comments"
        effect = "allow"
        conditions = {
          action = ["write"]
          path   = ["/api/repos/*/comments"]
        }
      },
    ]
  })
}

# ---------------------------------------------------------------------------
# Alert Channels
# ---------------------------------------------------------------------------

resource "meshguard_alert_channel" "slack_alerts" {
  type          = "slack"
  endpoint      = "https://hooks.slack.com/services/T00/B00/xxx"
  slack_channel = "#meshguard-alerts"
  severity      = "warning"
  triggers      = ["deny", "error"]
}

resource "meshguard_alert_channel" "pagerduty_critical" {
  type                  = "pagerduty"
  endpoint              = "https://events.pagerduty.com/v2/enqueue"
  pagerduty_routing_key = var.pagerduty_key
  severity              = "critical"
  triggers              = ["deny"]
}

variable "pagerduty_key" {
  description = "PagerDuty routing key"
  type        = string
  sensitive   = true
  default     = ""
}

# ---------------------------------------------------------------------------
# Data Sources
# ---------------------------------------------------------------------------

data "meshguard_agents" "all" {}

data "meshguard_agents" "trusted_only" {
  trust_tier = "trusted"
}

data "meshguard_policies" "all" {}

# ---------------------------------------------------------------------------
# Outputs
# ---------------------------------------------------------------------------

output "code_reviewer_id" {
  description = "ID of the code-reviewer agent"
  value       = meshguard_agent.code_reviewer.id
}

output "code_reviewer_api_key" {
  description = "API key for the code-reviewer agent (sensitive)"
  value       = meshguard_agent.code_reviewer.api_key
  sensitive   = true
}

output "total_agents" {
  description = "Total number of agents"
  value       = data.meshguard_agents.all.count
}

output "policy_count" {
  description = "Total number of policies"
  value       = length(data.meshguard_policies.all.policies)
}
