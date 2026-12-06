// Package provider: emayler_domain resource.
//
// API contract (openapi.yaml): POST /v1/domains (Idempotency-Key required),
// GET /v1/domains/{id}, DELETE /v1/domains/{id}?confirm=<name>. There is no
// domain update endpoint, so changing name replaces the resource.
package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	resourceschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	emaylerclient "github.com/emayler/terraform-provider-emayler/internal/client"
)

type domainResource struct {
	client *emaylerclient.Client
}

// NewDomainResource returns the emayler_domain resource.
func NewDomainResource() resource.Resource {
	return &domainResource{}
}

var (
	_ resource.Resource                = (*domainResource)(nil)
	_ resource.ResourceWithImportState = (*domainResource)(nil)
)

type dnsRecordModel struct {
	Type          types.String `tfsdk:"type"`
	Name          types.String `tfsdk:"name"`
	Value         types.String `tfsdk:"value"`
	Priority      types.Int64  `tfsdk:"priority"`
	ObservedValue types.String `tfsdk:"observed_value"`
	OK            types.Bool   `tfsdk:"ok"`
	LastCheckedAt types.String `tfsdk:"last_checked_at"`
}

var dnsRecordObjectType = types.ObjectType{
	AttrTypes: map[string]attr.Type{
		"type":            types.StringType,
		"name":            types.StringType,
		"value":           types.StringType,
		"priority":        types.Int64Type,
		"observed_value":  types.StringType,
		"ok":              types.BoolType,
		"last_checked_at": types.StringType,
	},
}

type domainModel struct {
	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	Status       types.String `tfsdk:"status"`
	DKIMSelector types.String `tfsdk:"dkim_selector"`
	Verification types.String `tfsdk:"verification"`
	VerifiedAt   types.String `tfsdk:"verified_at"`
	DNSRecords   types.List   `tfsdk:"dns_records"`
	CreatedAt    types.String `tfsdk:"created_at"`
}

func (r *domainResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "emayler_domain"
}

func (r *domainResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = resourceschema.Schema{
		Description: "A customer domain in Emayler. Created pending DNS verification; publish the returned dns_records at your DNS provider. Sending stays off until Emayler approves your organisation.",
		Attributes: map[string]resourceschema.Attribute{
			"id": resourceschema.StringAttribute{
				Computed:    true,
				Description: "Domain ID (dom_...).",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"name": resourceschema.StringAttribute{
				Required:    true,
				Description: "Domain name, for example acme.com.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"status": resourceschema.StringAttribute{
				Computed:    true,
				Description: "Verification state: pending, verified, or degraded (DNS drifted after verification).",
			},
			"dkim_selector": resourceschema.StringAttribute{
				Computed:    true,
				Description: "DKIM selector. Null for Emayler-provided domains, which are signed with the emayler.email key.",
			},
			"verification": resourceschema.StringAttribute{
				Computed:    true,
				Description: "Verification token to place in a TXT record at your DNS provider.",
			},
			"verified_at": resourceschema.StringAttribute{
				Computed:    true,
				Description: "When the domain was verified. Null while still pending.",
			},
			"dns_records": resourceschema.ListNestedAttribute{
				Computed:    true,
				Description: "DNS records Emayler expects for this domain, with the last observed values.",
				NestedObject: resourceschema.NestedAttributeObject{
					Attributes: map[string]resourceschema.Attribute{
						"type": resourceschema.StringAttribute{
							Computed:    true,
							Description: "Record type: MX, TXT, or CNAME.",
						},
						"name": resourceschema.StringAttribute{
							Computed:    true,
							Description: "Record name.",
						},
						"value": resourceschema.StringAttribute{
							Computed:    true,
							Description: "Expected value.",
						},
						"priority": resourceschema.Int64Attribute{
							Computed:    true,
							Description: "MX priority. Null for non-MX records.",
						},
						"observed_value": resourceschema.StringAttribute{
							Computed:    true,
							Description: "Last observed DNS value, for comparison against value.",
						},
						"ok": resourceschema.BoolAttribute{
							Computed:    true,
							Description: "Whether the observed record matches the expected value.",
						},
						"last_checked_at": resourceschema.StringAttribute{
							Computed:    true,
							Description: "When the record was last checked.",
						},
					},
				},
			},
			"created_at": resourceschema.StringAttribute{
				Computed:    true,
				Description: "When the domain was created.",
			},
		},
	}
}

func (r *domainResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	r.client = c
}

func dnsRecordsToModel(ctx context.Context, records []emaylerclient.DnsRecord) (types.List, diag.Diagnostics) {
	models := make([]dnsRecordModel, 0, len(records))
	for _, record := range records {
		priority := types.Int64Null()
		if record.Priority != nil {
			priority = types.Int64Value(*record.Priority)
		}
		models = append(models, dnsRecordModel{
			Type:          types.StringValue(record.Type),
			Name:          types.StringValue(record.Name),
			Value:         types.StringValue(record.Value),
			Priority:      priority,
			ObservedValue: stringPointerValue(record.ObservedValue),
			OK:            types.BoolValue(record.OK),
			LastCheckedAt: types.StringValue(record.LastCheckedAt),
		})
	}
	return types.ListValueFrom(ctx, dnsRecordObjectType, models)
}

func applyDomain(ctx context.Context, m *domainModel, d *emaylerclient.Domain) diag.Diagnostics {
	var diags diag.Diagnostics
	m.ID = types.StringValue(d.ID)
	m.Name = types.StringValue(d.Name)
	m.Status = types.StringValue(d.Status)
	m.DKIMSelector = stringPointerValue(d.DKIMSelector)
	if d.Verification == "" {
		m.Verification = types.StringNull()
	} else {
		m.Verification = types.StringValue(d.Verification)
	}
	m.VerifiedAt = stringPointerValue(d.VerifiedAt)
	m.CreatedAt = types.StringValue(d.CreatedAt)

	list, listDiags := dnsRecordsToModel(ctx, d.DNSRecords)
	diags.Append(listDiags...)
	if !listDiags.HasError() {
		m.DNSRecords = list
	}
	return diags
}

func (r *domainResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan domainModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if r.client == nil {
		resp.Diagnostics.AddError("Emayler provider not configured", "Check the provider block.")
		return
	}

	name := plan.Name.ValueString()
	if name == "" {
		resp.Diagnostics.AddError("Domain name is required", "Set the name attribute, for example \"acme.com\".")
		return
	}

	// Stable key derived from the domain name: a retried create reuses the
	// same Idempotency-Key, so the API cannot create the domain twice.
	idempotencyKey := emaylerclient.IdempotencyKey("emayler_domain", name)
	created, err := r.client.CreateDomain(ctx, name, idempotencyKey)
	if err != nil {
		resp.Diagnostics.AddError("Creating Emayler domain failed", err.Error())
		return
	}

	resp.Diagnostics.Append(applyDomain(ctx, &plan, created)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *domainResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state domainModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if r.client == nil {
		resp.Diagnostics.AddError("Emayler provider not configured", "Check the provider block.")
		return
	}

	got, err := r.client.GetDomain(ctx, state.ID.ValueString())
	if emaylerclient.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Reading Emayler domain failed", err.Error())
		return
	}

	resp.Diagnostics.Append(applyDomain(ctx, &state, got)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *domainResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError(
		"emayler_domain does not support in-place updates",
		"The Emayler API has no domain update endpoint. Changing name replaces this resource on the next apply.",
	)
}

func (r *domainResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state domainModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if r.client == nil {
		resp.Diagnostics.AddError("Emayler provider not configured", "Check the provider block.")
		return
	}

	// The API requires confirm to exactly equal the domain name. Note the
	// API refuses deletion while mailboxes holding messages remain on the
	// domain (409); delete those mailboxes first.
	err := r.client.DeleteDomain(ctx, state.ID.ValueString(), state.Name.ValueString())
	if emaylerclient.IsNotFound(err) {
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Deleting Emayler domain failed", err.Error())
	}
}

func (r *domainResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
