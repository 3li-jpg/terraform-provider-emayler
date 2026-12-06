# Terraform provider for Emayler

Manage Emayler domains, mailboxes, and aliases with Terraform, against the
current Emayler REST API (`openapi.yaml`):

| Resource | API calls |
| --- | --- |
| `emayler_domain` | `POST /v1/domains`, `GET /v1/domains/{id}`, `DELETE /v1/domains/{id}?confirm=<name>` |
| `emayler_mailbox` | `POST /v1/mailboxes`, `GET /v1/mailboxes/{id}`, `PATCH /v1/mailboxes/{id}`, `DELETE /v1/mailboxes/{id}` |
| `emayler_alias` | `POST /v1/mailboxes/{id}/aliases`, `GET /v1/mailboxes/{id}/aliases`, `DELETE /v1/mailboxes/{id}/aliases/{aliasId}` |

Creates send an `Idempotency-Key` header derived from the resource's natural
identity (domain name, mailbox address, or mailbox plus alias address), so a
retried apply cannot create the same resource twice.

## Usage

```hcl
terraform {
  required_providers {
    emayler = {
      source = "registry.terraform.io/emayler/emayler"
    }
  }
}

provider "emayler" {}

resource "emayler_domain" "example" {
  name = "acme.com"
}

resource "emayler_mailbox" "you" {
  domain_id    = emayler_domain.example.id
  local_part   = "you"
  display_name = "You"
}

resource "emayler_alias" "billing" {
  mailbox_id = emayler_mailbox.you.id
  address    = "billing@acme.com"
}
```

See `examples/main.tf` for the full worked example, including outputs.

After creating a domain, publish its `dns_records` at your DNS provider. The
domain stays `pending` until Emayler sees matching records, then becomes
`verified`. Drift after verification shows as `degraded`.

## Authentication

Prefer the environment variable, so the key never appears in configuration:

```bash
export EMAYLER_API_KEY="your_key_here"
```

Optional, for a staging or self-hosted API:

```bash
export EMAYLER_BASE_URL="https://api.emayler.com"   # this is the default
```

You can also set `api_key` (sensitive) and `base_url` in the provider block.
Configuration wins over the environment when both are set.

## Security notes

- **No secrets in state.** The API key is provider configuration held in
  memory only. Terraform never writes provider configuration to state, and
  this provider defines no secret attributes on any resource.
- **No mailbox passwords, ever.** There is no password argument on
  `emayler_mailbox`. Set and rotate mailbox passwords in the Emayler
  dashboard, or with the mailbox password API
  (`POST /v1/mailboxes/{id}/password`), outside Terraform.
- **Sending stays off until approval.** `send_enabled` is granted by an
  Emayler operator, never by the API, an API key, or Terraform. Creating
  domains and mailboxes here enables inbound mail only.
- **Domain deletion is guarded.** The API requires
  `DELETE /v1/domains/{id}?confirm=<name>` with the exact domain name, and
  refuses (409) while mailboxes holding messages still exist on the domain.
  Delete those mailboxes first. Destroy in dependency order.
- State still contains resource IDs and addresses, which are not secrets,
  but treat state files as sensitive anyway and keep them out of version
  control (encrypt remote state, use restricted backends).

## Import

```bash
terraform import emayler_domain.example dom_01HPEXAMPLE
terraform import emayler_mailbox.you mbx_01HPEXAMPLE
terraform import emayler_alias.billing mbx_01HPEXAMPLE/als_01HPEXAMPLE
```

Aliases import with the composite `<mailbox_id>/<alias_id>` form because the
API nests aliases under mailboxes and has no single-alias GET endpoint.

## Updates and replacements

- `emayler_domain`: no update endpoint exists. Changing `name` replaces the
  resource.
- `emayler_mailbox`: `display_name`, `spam_threshold`, and `is_catch_all`
  update in place via `PATCH /v1/mailboxes/{id}`. Changing `address`,
  `domain_id`, or `local_part` replaces the resource.
- `emayler_alias`: changing `mailbox_id` or `address` replaces the resource.

## Build from source

Requires Go 1.23 or newer.

```bash
go build -o terraform-provider-emayler .
```

To use the local build, add a `dev_overrides` block to your CLI config
(`~/.terraformrc` on most platforms):

```hcl
provider_installation {
  dev_overrides {
    "registry.terraform.io/emayler/emayler" = "/absolute/path/to/build/dir"
  }
  direct {}
}
```

Then run `terraform plan` and `terraform apply` as usual. Remove the override
to go back to a released provider.

## Limitations

- No data sources yet: read state through the resources you manage, or the
  Emayler API and dashboard.
- Resource creation provisions the domain, mailbox, or alias only. DNS
  publishing, sending approval, and mailbox passwords happen outside
  Terraform, as described above.