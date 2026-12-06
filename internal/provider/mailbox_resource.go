// Package provider: emayler_mailbox resource.
//
// API contract (openapi.yaml): POST /v1/mailboxes (Idempotency-Key required;
// body is either a full address or domain_id + local_part), GET and PATCH
// /v1/mailboxes/{id} (PATCH covers display_name, spam_threshold,
// is_catch_all), DELETE /v1/mailboxes/{id}. No password field exists here
// by design: passwords never enter Terraform state.
package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	resourceschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/float64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	emaylerclient "github.com/emayler/terraform-provider-emayler/internal/client"
)

type mailboxResource struct {
	client *emaylerclient.Client
}

// NewMailboxResource returns the emayler_mailbox resource.
func NewMailboxResource() resource.Resource {
	return &mailboxResource{}
}

var (
	_ resource.Resource                = (*mailboxResource)(nil)
	_ resource.ResourceWithImportState = (*mailboxResource)(nil)
)

type mailboxModel struct {
	ID            types.String  `tfsdk:"id"`
	Address       types.String  `tfsdk:"address"`
	DomainID      types.String  `tfsdk:"domain_id"`
	LocalPart     types.String  `tfsdk:"local_part"`
	DisplayName   types.String  `tfsdk:"display_name"`
	IsCatchAll    types.Bool    `tfsdk:"is_catch_all"`
	SpamThreshold types.Float64 `tfsdk:"spam_threshold"`
	QuotaBytes    types.Int64   `tfsdk:"quota_bytes"`
	StorageBytes  types.Int64   `tfsdk:"storage_bytes"`
	CreatedAt     types.String  `tfsdk:"created_at"`
}

func (r *mailboxResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "emayler_mailbox"
}

func (r *mailboxResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = resourceschema.Schema{
		Description: "A mailbox in Emayler. Set either address, or domain_id together with local_part. This resource has no password attribute: set and rotate mailbox passwords in Emayler, never in Terraform. Sending stays off until Emayler approves your organisation.",
		Attributes: map[string]resourceschema.Attribute{
			"id": resourceschema.StringAttribute{
				Computed:    true,
				Description: "Mailbox ID (mbx_...).",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"address": resourceschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Full mailbox address, for example you@acme.com. Either address or domain_id + local_part must be set. When both forms are given, address takes precedence.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"domain_id": resourceschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Domain ID (dom_...) the mailbox lives on. Used with local_part when address is not set.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplace(),
				},
			},
			"local_part": resourceschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Local part before the @. Used with domain_id when address is not set.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplace(),
				},
			},
			"display_name": resourceschema.StringAttribute{
				Optional:    true,
				Description: "Display name for the mailbox. Updatable in place.",
			},
			"is_catch_all": resourceschema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Whether this mailbox receives mail for unknown addresses on the domain. Updatable in place.",
				PlanModifiers: []planmodifier.Bool{
					boolplanmodifier.UseStateForUnknown(),
				},
			},
			"spam_threshold": resourceschema.Float64Attribute{
				Optional:    true,
				Computed:    true,
				Description: "Spam score above which a message is filed as spam. Updatable in place.",
				PlanModifiers: []planmodifier.Float64{
					float64planmodifier.UseStateForUnknown(),
				},
			},
			"quota_bytes": resourceschema.Int64Attribute{
				Computed:    true,
				Description: "Maximum storage in bytes for this mailbox.",
			},
			"storage_bytes": resourceschema.Int64Attribute{
				Computed:    true,
				Description: "Current storage used in bytes.",
			},
			"created_at": resourceschema.StringAttribute{
				Computed:    true,
				Description: "When the mailbox was created.",
			},
		},
	}
}

func (r *mailboxResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	r.client = c
}

func applyMailbox(m *mailboxModel, mb *emaylerclient.Mailbox) {
	m.ID = types.StringValue(mb.ID)
	m.Address = types.StringValue(mb.Address)
	m.DomainID = types.StringValue(mb.DomainID)
	m.LocalPart = types.StringValue(mb.LocalPart)
	m.DisplayName = stringPointerValue(mb.DisplayName)
	m.IsCatchAll = types.BoolValue(mb.IsCatchAll)
	m.SpamThreshold = types.Float64Value(mb.SpamThreshold)
	m.QuotaBytes = types.Int64Value(mb.QuotaBytes)
	m.StorageBytes = types.Int64Value(mb.StorageBytes)
	m.CreatedAt = types.StringValue(mb.CreatedAt)
}

func stringPtrValue(v types.String) *string {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	s := v.ValueString()
	return &s
}

func boolPtrValue(v types.Bool) *bool {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	b := v.ValueBool()
	return &b
}

func float64PtrValue(v types.Float64) *float64 {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	f := v.ValueFloat64()
	return &f
}

func (r *mailboxResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan mailboxModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if r.client == nil {
		resp.Diagnostics.AddError("Emayler provider not configured", "Check the provider block.")
		return
	}

	address := ""
	if !plan.Address.IsNull() && !plan.Address.IsUnknown() {
		address = plan.Address.ValueString()
	}
	domainID := ""
	if !plan.DomainID.IsNull() && !plan.DomainID.IsUnknown() {
		domainID = plan.DomainID.ValueString()
	}
	localPart := ""
	if !plan.LocalPart.IsNull() && !plan.LocalPart.IsUnknown() {
		localPart = plan.LocalPart.ValueString()
	}

	createReq := emaylerclient.CreateMailboxRequest{
		Address:     address,
		DomainID:    domainID,
		LocalPart:   localPart,
		DisplayName: stringPtrValue(plan.DisplayName),
	}

	var idempotencyKey string
	if address != "" {
		idempotencyKey = emaylerclient.IdempotencyKey("emayler_mailbox", address)
	} else if domainID != "" && localPart != "" {
		idempotencyKey = emaylerclient.IdempotencyKey("emayler_mailbox", domainID, localPart)
	} else {
		resp.Diagnostics.AddError(
			"Mailbox address is required",
			"Set address, or set both domain_id and local_part. For example: address = \"you@acme.com\".",
		)
		return
	}
	if createReq.Address != "" {
		createReq.DomainID = ""
		createReq.LocalPart = ""
	}

	// Stable key from the mailbox identity: a retried create reuses the same
	// Idempotency-Key, so the API cannot create the mailbox twice.
	created, err := r.client.CreateMailbox(ctx, createReq, idempotencyKey)
	if err != nil {
		resp.Diagnostics.AddError("Creating Emayler mailbox failed", err.Error())
		return
	}

	// The create response carries only id and address. Read the full mailbox
	// back so domain_id, local_part, quota, and flags match the API.
	full, err := r.client.GetMailbox(ctx, created.ID)
	if err != nil {
		resp.Diagnostics.AddError("Reading created Emayler mailbox failed", err.Error())
		return
	}

	applyMailbox(&plan, full)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *mailboxResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state mailboxModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if r.client == nil {
		resp.Diagnostics.AddError("Emayler provider not configured", "Check the provider block.")
		return
	}

	got, err := r.client.GetMailbox(ctx, state.ID.ValueString())
	if emaylerclient.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Reading Emayler mailbox failed", err.Error())
		return
	}

	applyMailbox(&state, got)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *mailboxResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan mailboxModel
	var state mailboxModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if r.client == nil {
		resp.Diagnostics.AddError("Emayler provider not configured", "Check the provider block.")
		return
	}

	patch := emaylerclient.PatchMailboxRequest{
		DisplayName:   stringPtrValue(plan.DisplayName),
		SpamThreshold: float64PtrValue(plan.SpamThreshold),
		IsCatchAll:    boolPtrValue(plan.IsCatchAll),
	}

	if patch.DisplayName == nil && patch.SpamThreshold == nil && patch.IsCatchAll == nil {
		merged := state
		merged.DisplayName = plan.DisplayName
		merged.IsCatchAll = plan.IsCatchAll
		merged.SpamThreshold = plan.SpamThreshold
		resp.Diagnostics.Append(resp.State.Set(ctx, &merged)...)
		return
	}

	updated, err := r.client.UpdateMailbox(ctx, state.ID.ValueString(), patch)
	if err != nil {
		resp.Diagnostics.AddError("Updating Emayler mailbox failed", err.Error())
		return
	}

	applyMailbox(&plan, updated)
	// Keep identity fields stable across the patch.
	plan.DomainID = state.DomainID
	plan.LocalPart = state.LocalPart
	plan.Address = state.Address
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *mailboxResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state mailboxModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if r.client == nil {
		resp.Diagnostics.AddError("Emayler provider not configured", "Check the provider block.")
		return
	}

	err := r.client.DeleteMailbox(ctx, state.ID.ValueString())
	if emaylerclient.IsNotFound(err) {
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Deleting Emayler mailbox failed", err.Error())
	}
}

func (r *mailboxResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
