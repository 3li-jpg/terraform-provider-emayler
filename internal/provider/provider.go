// Package provider implements the Terraform provider for the Emayler API:
// domains, mailboxes, and aliases, against the current REST contract.
//
// Security posture: the provider API key is sensitive configuration sourced
// from the EMAYLER_API_KEY environment variable (preferred) or the api_key
// argument. It is held only in memory by the client and is never written to
// Terraform state. Mailbox passwords are not accepted by this provider at
// all, so they cannot leak into state either.
package provider

import (
	"context"
	"os"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	providerschema "github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	emaylerclient "github.com/emayler/terraform-provider-emayler/internal/client"
)

type emaylerProvider struct{}

// New returns a new Emayler provider.
func New() provider.Provider {
	return &emaylerProvider{}
}

var (
	_ provider.Provider = (*emaylerProvider)(nil)
)

func (p *emaylerProvider) Metadata(ctx context.Context, req provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "emayler"
}

type providerModel struct {
	APIKey  types.String `tfsdk:"api_key"`
	BaseURL types.String `tfsdk:"base_url"`
}

func (p *emaylerProvider) Schema(ctx context.Context, req provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = providerschema.Schema{
		Description: "Manage Emayler domains, mailboxes, and aliases through the Emayler API. Sending stays off until Emayler approves your organisation; this provider cannot change that.",
		Attributes: map[string]providerschema.Attribute{
			"api_key": providerschema.StringAttribute{
				Optional:  true,
				Sensitive: true,
				Description: "Emayler API key. Prefer the EMAYLER_API_KEY environment variable so the key never appears in configuration. " +
					"Either way it is kept in memory only and is never written to Terraform state.",
			},
			"base_url": providerschema.StringAttribute{
				Optional:    true,
				Description: "Emayler API base URL. Defaults to https://api.emayler.com, or the EMAYLER_BASE_URL environment variable when neither is set here.",
			},
		},
	}
}

func (p *emaylerProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var cfg providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	apiKey := ""
	if !cfg.APIKey.IsNull() && !cfg.APIKey.IsUnknown() {
		apiKey = cfg.APIKey.ValueString()
	}
	if apiKey == "" {
		apiKey = os.Getenv("EMAYLER_API_KEY")
	}

	baseURL := ""
	if !cfg.BaseURL.IsNull() && !cfg.BaseURL.IsUnknown() {
		baseURL = cfg.BaseURL.ValueString()
	}
	if baseURL == "" {
		baseURL = os.Getenv("EMAYLER_BASE_URL")
	}

	c, err := emaylerclient.New(baseURL, apiKey)
	if err != nil {
		resp.Diagnostics.AddError("Emayler provider configuration failed", err.Error())
		return
	}

	resp.DataSourceData = c
	resp.ResourceData = c
}

func (p *emaylerProvider) Resources(ctx context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		NewDomainResource,
		NewMailboxResource,
		NewAliasResource,
	}
}

func (p *emaylerProvider) DataSources(ctx context.Context) []func() datasource.DataSource {
	return nil
}

// clientFromProviderData extracts the shared API client in each resource's
// Configure method.
func clientFromProviderData(data any) (*emaylerclient.Client, diag.Diagnostics) {
	var diags diag.Diagnostics
	if data == nil {
		diags.AddError("Emayler provider not configured", "The Emayler provider Configure method did not run. Check the provider block.")
		return nil, diags
	}
	c, ok := data.(*emaylerclient.Client)
	if !ok {
		diags.AddError("Unexpected provider data", "Expected the Emayler API client from the provider Configure method.")
		return nil, diags
	}
	return c, diags
}

// stringPointerValue converts a nullable API string to a Terraform value:
// nil becomes null, anything else becomes a known string.
func stringPointerValue(s *string) types.String {
	if s == nil {
		return types.StringNull()
	}
	return types.StringValue(*s)
}
