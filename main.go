package main

import (
	"context"
	"log"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"

	"github.com/emayler/terraform-provider-emayler/internal/provider"
)

func main() {
	err := providerserver.Serve(context.Background(), provider.New, providerserver.ServeOpts{
		// Published address once this provider is released to the Terraform
		// Registry. For local builds, use provider_installation dev_overrides
		// instead (see README.md).
		Address: "registry.terraform.io/emayler/emayler",
	})
	if err != nil {
		log.Fatal(err)
	}
}
