# Terraform Provider for MeshGuard

Manage [MeshGuard](https://meshguard.app) AI gateway resources with Terraform.

## Requirements

- [Terraform](https://developer.hashicorp.com/terraform/downloads) >= 1.0
- [Go](https://golang.org/doc/install) >= 1.22 (to build the provider)

## Building the Provider

```bash
go build -o terraform-provider-meshguard
```

## Installing Locally

```bash
# Build and install into the Terraform plugin directory
go build -o terraform-provider-meshguard
mkdir -p ~/.terraform.d/plugins/registry.terraform.io/meshguard/meshguard/0.1.0/$(go env GOOS)_$(go env GOARCH)
cp terraform-provider-meshguard ~/.terraform.d/plugins/registry.terraform.io/meshguard/meshguard/0.1.0/$(go env GOOS)_$(go env GOARCH)/
```

## Provider Configuration

```hcl
provider "meshguard" {
  gateway_url = "https://gw.meshguard.app"   # or MESHGUARD_GATEWAY_URL
  admin_token = "msat_..."                    # or MESHGUARD_ADMIN_TOKEN
}
```

| Argument      | Environment Variable         | Description              |
|---------------|------------------------------|--------------------------|
| `gateway_url` | `MESHGUARD_GATEWAY_URL`      | MeshGuard gateway URL    |
| `admin_token` | `MESHGUARD_ADMIN_TOKEN`      | Admin API token          |

## Resources

### meshguard_agent

Manages an AI agent registered with the MeshGuard gateway.

```hcl
resource "meshguard_agent" "example" {
  name       = "my-agent"
  trust_tier = "verified"       # unverified | verified | trusted | privileged
  tags       = ["production"]
  metadata   = { team = "platform" }
}
```

### meshguard_policy

Manages a YAML policy document.

```hcl
resource "meshguard_policy" "example" {
  name    = "my-policy"
  content = file("policies/my-policy.yaml")
}
```

### meshguard_alert_channel

Manages an alert notification channel.

```hcl
resource "meshguard_alert_channel" "slack" {
  type          = "slack"
  endpoint      = "https://hooks.slack.com/services/..."
  slack_channel = "#alerts"
  severity      = "warning"
  triggers      = ["deny", "error"]
}
```

## Data Sources

### meshguard_agents

```hcl
data "meshguard_agents" "all" {
  trust_tier = "trusted"  # optional filter
}
```

### meshguard_policies

```hcl
data "meshguard_policies" "all" {}
```

## Regulated Deployment Example

The `examples/regulated-industries` bootstrap shows how to manage HIPAA, FedRAMP Moderate, and FINRA agent-governance configuration with the existing provider resources:

- `meshguard_agent` for regulated production agents with owner, environment, data classification, evidence profile, and archive metadata.
- `meshguard_policy` for policy-as-code bundles.
- `meshguard_alert_channel` for compliance and security alert routing.

Run the example with environment variables or a local `terraform.tfvars` file:

```bash
cd examples/regulated-industries
terraform init
terraform plan \
  -var='meshguard_gateway_url=https://gw.meshguard.app' \
  -var='meshguard_admin_token=msat_...' \
  -var='security_webhook_url=https://hooks.example/security' \
  -var='security_webhook_secret=change-me'
```

For regulated evidence, retain the Terraform plan, apply transcript, policy files, and resulting policy digests with the MeshGuard evidence bundle for the reporting period.

## Development

```bash
# Run tests
go test ./...

# Build
go build -o terraform-provider-meshguard

# Run with Terraform debug mode
TF_LOG=DEBUG terraform plan
```

## License

MPL-2.0
