terraform {
  required_version = ">= 1.4"
  required_providers {
    emayler = {
      source = "registry.terraform.io/emayler/emayler"
    }
  }
}

# Auth: prefer the EMAYLER_API_KEY environment variable so the key never
# appears in configuration or state:
#   export EMAYLER_API_KEY="your_key_here"
# The provider block below is intentionally empty. base_url defaults to
# https://api.emayler.com (override with EMAYLER_BASE_URL for a self-hosted
# or staging API).
provider "emayler" {}

resource "emayler_domain" "example" {
  name = "acme.com"
  # After apply, publish the dns_records output at your DNS provider, then
  # Emayler marks the domain verified (status = "verified").
}

resource "emayler_mailbox" "you" {
  domain_id    = emayler_domain.example.id
  local_part   = "you"
  display_name = "You"
  # Equivalent form: address = "you@acme.com"
  #
  # There is no password attribute, by design. Set or rotate the mailbox
  # password in the Emayler dashboard (or with the mailbox password API)
  # outside Terraform, so no secret ever lands in state.
}

resource "emayler_alias" "billing" {
  mailbox_id = emayler_mailbox.you.id
  address    = "billing@acme.com"
}

output "domain_status" {
  value = emayler_domain.example.status
}

output "dns_records" {
  value = emayler_domain.example.dns_records
}

output "mailbox_address" {
  value = emayler_mailbox.you.address
}