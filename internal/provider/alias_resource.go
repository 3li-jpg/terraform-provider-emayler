// Package provider: emayler_alias resource.
//
// API contract (openapi.yaml): aliases are nested under their mailbox.
// GET and POST /v1/mailboxes/{id}/aliases (POST needs Idempotency-Key),
// DELETE /v1/mailboxes/{id}/aliases/{aliasId}. There is no top-level
// /v1/aliases endpoint and no single-alias GET, so Read filters the list.
package provider

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	resourceschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	emaylerclient "github.com/emayler/terraform-provider-emayler/internal/client"
)

type aliasResource struct {
	client *emaylerclient.Client
}

// NewAliasResource returns the emayler_alias resource.
func NewAliasResource() resource.Resource {
	return &aliasResource{}
}

var (
	_ resource.Resource                = (*aliasResource)(nil)
	_ resource.ResourceWithImportState = (*aliasResource)(nil)
)

type aliasModel struct {
	ID        types.String `tfsdk:"id"`
	MailboxID types.String `tfsdk:"mailbox_id"`
	Address   types.String `tfsdk:"address"`
}

func (r *aliasResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "emayler_alias"
}

func (r *aliasResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = resourceschema.Schema{
		Description: "An alias address delivering to a mailbox in Emayler.",
		Attributes: map[string]resourceschema.Attribute{
			"id": resourceschema.StringAttribute{
				Computed:    true,
				Description: "Alias ID (als_...).",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"mailbox_id": resourceschema.StringAttribute{
				Required:    true,
				Description: "Mailbox ID (mbx_...) this alias delivers to.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"address": resourceschema.StringAttribute{
				Required:    true,
				Description: "Alias email address, for example billing@acme.com. Must be on a domain in your organisation.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
		},
	}
}

func (r *aliasResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	r.client = c
}

func applyAlias(m *aliasModel, a *emaylerclient.Alias) {
	m.ID = types.StringValue(a.ID)
	m.MailboxID = types.StringValue(a.MailboxID)
	m.Address = types.StringValue(a.Address)
}

func (r *aliasResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan aliasModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if r.client == nil {
		resp.Diagnostics.AddError("Emayler provider not configured", "Check the provider block.")
		return
	}

	mailboxID := plan.MailboxID.ValueString()
	address := plan.Address.ValueString()
	if mailboxID == "" || address == "" {
		resp.Diagnostics.AddError("mailbox_id and address are required", "Set both mailbox_id and address.")
		return
	}

	// Stable key from mailbox plus address: retries reuse the same
	// Idempotency-Key, so the API cannot create the alias twice.
	idempotencyKey := emaylerclient.IdempotencyKey("emayler_alias", mailboxID, address)
	created, err := r.client.CreateAlias(ctx, mailboxID, address, idempotencyKey)
	if err != nil {
		resp.Diagnostics.AddError("Creating Emayler alias failed", err.Error())
		return
	}

	applyAlias(&plan, created)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *aliasResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state aliasModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if r.client == nil {
		resp.Diagnostics.AddError("Emayler provider not configured", "Check the provider block.")
		return
	}

	got, found, err := r.client.GetAlias(ctx, state.MailboxID.ValueString(), state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Reading Emayler alias failed", err.Error())
		return
	}
	if !found {
		resp.State.RemoveResource(ctx)
		return
	}

	applyAlias(&state, got)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *aliasResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError(
		"emayler_alias does not support in-place updates",
		"Changing mailbox_id or address replaces this resource on the next apply.",
	)
}

func (r *aliasResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state aliasModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if r.client == nil {
		resp.Diagnostics.AddError("Emayler provider not configured", "Check the provider block.")
		return
	}

	err := r.client.DeleteAlias(ctx, state.MailboxID.ValueString(), state.ID.ValueString())
	if emaylerclient.IsNotFound(err) {
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Deleting Emayler alias failed", err.Error())
	}
}

// ImportState accepts "<mailbox_id>/<alias_id>", for example
// "mbx_01HPEXAMPLE/als_01HPEXAMPLE". Read then fills in the address.
func (r *aliasResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.Split(req.ID, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		resp.Diagnostics.AddError(
			"Invalid alias import ID",
			"Expected \"<mailbox_id>/<alias_id>\", for example \"mbx_01HPEXAMPLE/als_01HPEXAMPLE\".",
		)
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("mailbox_id"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), parts[1])...)
}
