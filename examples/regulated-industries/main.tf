terraform {
  required_providers {
    meshguard = {
      source = "registry.terraform.io/meshguard/meshguard"
    }
  }
}

variable "meshguard_gateway_url" {
  description = "MeshGuard gateway URL for the regulated deployment."
  type        = string
}

variable "meshguard_admin_token" {
  description = "MeshGuard admin API token."
  type        = string
  sensitive   = true
}

variable "security_webhook_url" {
  description = "Security or compliance webhook for critical MeshGuard alerts."
  type        = string
  sensitive   = true
}

variable "security_webhook_secret" {
  description = "HMAC secret used to sign MeshGuard webhook alerts."
  type        = string
  sensitive   = true
}

provider "meshguard" {
  gateway_url = var.meshguard_gateway_url
  admin_token = var.meshguard_admin_token
}

# ---------------------------------------------------------------------------
# HIPAA
# ---------------------------------------------------------------------------

resource "meshguard_agent" "hipaa_clinical_assistant" {
  name       = "hipaa-clinical-assistant-prod"
  trust_tier = "trusted"
  tags       = ["production", "hipaa", "ephi", "clinical"]
  metadata = {
    owner               = "clinical-platform"
    data_classification = "ephi"
    environment         = "production"
    evidence_profile    = "hipaa-quarterly"
    logging_mode        = "metadata-only"
  }
}

resource "meshguard_policy" "hipaa_agent_governance" {
  name = "hipaa-agent-governance"
  content = yamlencode({
    name          = "hipaa-agent-governance"
    version       = "1.0"
    description   = "Default-deny ePHI policy for HIPAA-scoped agents."
    defaultEffect = "deny"
    appliesTo = {
      tags = ["hipaa", "ephi"]
      trustTiers = [
        "verified",
        "trusted",
        "privileged",
      ]
    }
    rules = [
      {
        effect = "allow"
        actions = [
          "read:patient_context",
          "read:clinical_note",
          "write:clinical_draft",
        ]
      },
      {
        effect = "deny"
        actions = [
          "external_tool:*",
          "export:ephi",
          "debug:*",
        ]
      },
    ]
    delegation = {
      maxDepth = 1
      permissionCeiling = [
        "read:patient_context",
        "read:clinical_note",
        "write:clinical_draft",
      ]
    }
  })
}

# ---------------------------------------------------------------------------
# FedRAMP Moderate
# ---------------------------------------------------------------------------

resource "meshguard_agent" "fedramp_case_assistant" {
  name       = "fedramp-case-assistant-prod"
  trust_tier = "trusted"
  tags       = ["production", "fedramp", "moderate", "cui"]
  metadata = {
    owner               = "federal-platform"
    data_classification = "cui"
    environment         = "gov"
    evidence_profile    = "fedramp-monthly"
    authorization_scope = "moderate"
  }
}

resource "meshguard_policy" "fedramp_moderate_agent_governance" {
  name = "fedramp-moderate-agent-governance"
  content = yamlencode({
    name          = "fedramp-moderate-agent-governance"
    version       = "1.0"
    description   = "Default-deny policy for FedRAMP Moderate scoped agents."
    defaultEffect = "deny"
    appliesTo = {
      tags = ["fedramp", "moderate", "production"]
      trustTiers = [
        "verified",
        "trusted",
        "privileged",
      ]
    }
    rules = [
      {
        effect = "allow"
        actions = [
          "read:approved_dataset",
          "read:case_record",
          "write:case_draft",
        ]
      },
      {
        effect = "deny"
        actions = [
          "external_tool:*",
          "network:connect",
          "admin:*",
          "audit:delete",
        ]
      },
    ]
    delegation = {
      maxDepth = 1
      permissionCeiling = [
        "read:approved_dataset",
        "read:case_record",
        "write:case_draft",
      ]
    }
  })
}

# ---------------------------------------------------------------------------
# FINRA
# ---------------------------------------------------------------------------

resource "meshguard_agent" "finra_research_assistant" {
  name       = "finra-research-assistant-prod"
  trust_tier = "trusted"
  tags       = ["production", "finra", "broker-dealer", "research"]
  metadata = {
    owner               = "markets-platform"
    data_classification = "customer-and-market-data"
    environment         = "production"
    evidence_profile    = "finra-monthly"
    archive_profile     = "worm-seven-year"
  }
}

resource "meshguard_policy" "finra_supervision" {
  name = "finra-supervision"
  content = yamlencode({
    name          = "finra-supervision"
    version       = "1.0"
    description   = "Supervisory policy for broker-dealer and capital-markets agents."
    defaultEffect = "deny"
    appliesTo = {
      tags = ["finra", "broker-dealer", "production"]
      trustTiers = [
        "verified",
        "trusted",
        "privileged",
      ]
    }
    rules = [
      {
        effect = "allow"
        actions = [
          "read:market_data",
          "read:account_context",
          "write:research_draft",
          "write:recommendation_draft",
          "write:customer_message_draft",
        ]
      },
      {
        effect = "deny"
        actions = [
          "trade:execute",
          "order:cancel",
          "order:modify",
          "account:transfer",
          "retention:shorten",
        ]
      },
    ]
    delegation = {
      maxDepth = 1
      permissionCeiling = [
        "read:market_data",
        "read:account_context",
        "write:research_draft",
        "write:recommendation_draft",
        "write:customer_message_draft",
      ]
    }
  })
}

# ---------------------------------------------------------------------------
# Compliance Alerting
# ---------------------------------------------------------------------------

resource "meshguard_alert_channel" "regulated_security_ops" {
  type           = "webhook"
  endpoint       = var.security_webhook_url
  webhook_secret = var.security_webhook_secret
  severity       = "critical"
  triggers       = ["deny", "error", "rate_limit"]
}

output "regulated_agent_ids" {
  description = "Agent IDs created for regulated blueprint bootstrap."
  value = {
    hipaa_clinical_assistant = meshguard_agent.hipaa_clinical_assistant.id
    fedramp_case_assistant   = meshguard_agent.fedramp_case_assistant.id
    finra_research_assistant = meshguard_agent.finra_research_assistant.id
  }
}

output "regulated_policy_ids" {
  description = "Policy IDs created for regulated blueprint bootstrap."
  value = {
    hipaa_agent_governance            = meshguard_policy.hipaa_agent_governance.id
    fedramp_moderate_agent_governance = meshguard_policy.fedramp_moderate_agent_governance.id
    finra_supervision                 = meshguard_policy.finra_supervision.id
  }
}
