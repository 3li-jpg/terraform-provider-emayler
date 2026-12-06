// Package client is a small HTTP client for the Emayler API.
//
// It speaks only the public REST contract in openapi.yaml: bearer API-key
// auth, Idempotency-Key on creates, and problem-details errors. The API key
// lives only in this client, in memory, for the lifetime of the provider
// process. It is never written to Terraform state.
package client

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DefaultBaseURL is the public Emayler API origin.
const DefaultBaseURL = "https://api.emayler.com"

// Client talks to one Emayler organisation with one API key.
type Client struct {
	baseURL string
	apiKey  string
	http    *http.Client
}

// New builds a client. An empty base URL falls back to DefaultBaseURL. The
// API key is required; callers should source it from config or the
// EMAYLER_API_KEY environment variable, never from Terraform state.
func New(baseURL, apiKey string) (*Client, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	if strings.TrimSpace(apiKey) == "" {
		return nil, errors.New("no API key configured: set api_key on the provider or the EMAYLER_API_KEY environment variable")
	}
	return &Client{
		baseURL: baseURL,
		apiKey:  apiKey,
		http:    &http.Client{Timeout: 30 * time.Second},
	}, nil
}

// BaseURL returns the API origin in use.
func (c *Client) BaseURL() string {
	return c.baseURL
}

// IdempotencyKey derives a stable idempotency key from a resource's natural
// identity (for example its domain name or mailbox address). Retries of the
// same create therefore reuse the same key, so the API cannot create the
// resource twice. The key is a hash of public identifiers only; it contains
// no secret.
func IdempotencyKey(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x1f")))
	return hex.EncodeToString(sum[:])
}

// APIError is a problem-details error returned by the Emayler API.
type APIError struct {
	StatusCode int
	Code       string
	Detail     string
}

func (e *APIError) Error() string {
	if e.Code != "" {
		return fmt.Sprintf("emayler api error %d (%s): %s", e.StatusCode, e.Code, e.Detail)
	}
	return fmt.Sprintf("emayler api error %d: %s", e.StatusCode, e.Detail)
}

// IsNotFound reports whether err is a 404 problem response.
func IsNotFound(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound
}

type problem struct {
	Code   string `json:"code"`
	Detail string `json:"detail"`
	Title  string `json:"title"`
}

func (c *Client) do(ctx context.Context, method, path string, body any, idempotencyKey string) ([]byte, error) {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("encoding request: %w", err)
		}
		reader = bytes.NewReader(raw)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return nil, fmt.Errorf("building request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if idempotencyKey != "" {
		req.Header.Set("Idempotency-Key", idempotencyKey)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("calling emayler api: %w", err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("reading response: %w", err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		apiErr := &APIError{StatusCode: resp.StatusCode, Detail: strings.TrimSpace(string(data))}
		var p problem
		if json.Unmarshal(data, &p) == nil {
			if p.Detail != "" {
				apiErr.Detail = p.Detail
			}
			apiErr.Code = p.Code
		}
		return nil, apiErr
	}
	return data, nil
}

func decode[T any](data []byte) (*T, error) {
	var out T
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("decoding response: %w", err)
	}
	return &out, nil
}

// Domain mirrors the Domain schema in openapi.yaml.
type Domain struct {
	ID                string      `json:"id"`
	OrgID             string      `json:"org_id"`
	Name              string      `json:"name"`
	Status            string      `json:"status"`
	DKIMSelector      *string     `json:"dkim_selector"`
	ProvidedByEmayler bool        `json:"provided_by_emayler"`
	Verification      string      `json:"verification"`
	VerifiedAt        *string     `json:"verified_at"`
	DNSRecords        []DnsRecord `json:"dns_records"`
	CreatedAt         string      `json:"created_at"`
}

// DnsRecord mirrors the DnsRecord schema in openapi.yaml.
type DnsRecord struct {
	Type          string  `json:"type"`
	Name          string  `json:"name"`
	Value         string  `json:"value"`
	Priority      *int64  `json:"priority"`
	ObservedValue *string `json:"observed_value"`
	OK            bool    `json:"ok"`
	LastCheckedAt string  `json:"last_checked_at"`
}

// CreateDomain creates a domain pending DNS verification.
// POST /v1/domains with an Idempotency-Key header.
func (c *Client) CreateDomain(ctx context.Context, name, idempotencyKey string) (*Domain, error) {
	data, err := c.do(ctx, http.MethodPost, "/v1/domains", map[string]string{"name": name}, idempotencyKey)
	if err != nil {
		return nil, err
	}
	return decode[Domain](data)
}

// GetDomain fetches one domain. GET /v1/domains/{id}
func (c *Client) GetDomain(ctx context.Context, id string) (*Domain, error) {
	data, err := c.do(ctx, http.MethodGet, "/v1/domains/"+url.PathEscape(id), nil, "")
	if err != nil {
		return nil, err
	}
	return decode[Domain](data)
}

// DeleteDomain soft-deletes a domain.
// DELETE /v1/domains/{id}?confirm=<name>. The confirm value must exactly
// equal the domain name, per the API contract.
func (c *Client) DeleteDomain(ctx context.Context, id, confirmName string) error {
	path := "/v1/domains/" + url.PathEscape(id) + "?confirm=" + url.QueryEscape(confirmName)
	_, err := c.do(ctx, http.MethodDelete, path, nil, "")
	return err
}

// Mailbox mirrors the Mailbox schema in openapi.yaml.
type Mailbox struct {
	ID            string  `json:"id"`
	DomainID      string  `json:"domain_id"`
	LocalPart     string  `json:"local_part"`
	Address       string  `json:"address"`
	DisplayName   *string `json:"display_name"`
	IsCatchAll    bool    `json:"is_catch_all"`
	QuotaBytes    int64   `json:"quota_bytes"`
	StorageBytes  int64   `json:"storage_bytes"`
	SpamThreshold float64 `json:"spam_threshold"`
	ArchivedAt    *string `json:"archived_at"`
	CreatedAt     string  `json:"created_at"`
}

// CreateMailboxRequest mirrors CreateMailboxRequest in openapi.yaml. Send
// either Address, or DomainID together with LocalPart. There is deliberately
// no password field: mailbox passwords are never accepted or stored here.
type CreateMailboxRequest struct {
	Address     string  `json:"address,omitempty"`
	DomainID    string  `json:"domain_id,omitempty"`
	LocalPart   string  `json:"local_part,omitempty"`
	DisplayName *string `json:"display_name,omitempty"`
}

// CreateMailboxResponse mirrors CreateMailboxResponse in openapi.yaml.
type CreateMailboxResponse struct {
	ID             string  `json:"id"`
	Address        string  `json:"address"`
	AssigneeUserID *string `json:"assignee_user_id"`
	IdentityID     *string `json:"identity_id"`
	InviteStatus   string  `json:"invite_status"`
}

// PatchMailboxRequest mirrors PatchMailboxRequest in openapi.yaml.
type PatchMailboxRequest struct {
	DisplayName   *string  `json:"display_name,omitempty"`
	SpamThreshold *float64 `json:"spam_threshold,omitempty"`
	IsCatchAll    *bool    `json:"is_catch_all,omitempty"`
}

// CreateMailbox creates a mailbox.
// POST /v1/mailboxes with an Idempotency-Key header.
func (c *Client) CreateMailbox(ctx context.Context, req CreateMailboxRequest, idempotencyKey string) (*CreateMailboxResponse, error) {
	data, err := c.do(ctx, http.MethodPost, "/v1/mailboxes", req, idempotencyKey)
	if err != nil {
		return nil, err
	}
	return decode[CreateMailboxResponse](data)
}

// GetMailbox fetches one mailbox. GET /v1/mailboxes/{id}
func (c *Client) GetMailbox(ctx context.Context, id string) (*Mailbox, error) {
	data, err := c.do(ctx, http.MethodGet, "/v1/mailboxes/"+url.PathEscape(id), nil, "")
	if err != nil {
		return nil, err
	}
	return decode[Mailbox](data)
}

// UpdateMailbox patches display_name, spam_threshold, and is_catch_all.
// PATCH /v1/mailboxes/{id}
func (c *Client) UpdateMailbox(ctx context.Context, id string, req PatchMailboxRequest) (*Mailbox, error) {
	data, err := c.do(ctx, http.MethodPatch, "/v1/mailboxes/"+url.PathEscape(id), req, "")
	if err != nil {
		return nil, err
	}
	return decode[Mailbox](data)
}

// DeleteMailbox deletes a mailbox. DELETE /v1/mailboxes/{id}
func (c *Client) DeleteMailbox(ctx context.Context, id string) error {
	_, err := c.do(ctx, http.MethodDelete, "/v1/mailboxes/"+url.PathEscape(id), nil, "")
	return err
}

// Alias mirrors the Alias schema in openapi.yaml.
type Alias struct {
	ID        string `json:"id"`
	MailboxID string `json:"mailbox_id"`
	Address   string `json:"address"`
	CreatedAt string `json:"created_at"`
}

// ListAliases lists the aliases delivering to a mailbox, ordered by address.
// GET /v1/mailboxes/{id}/aliases returns a bare array.
func (c *Client) ListAliases(ctx context.Context, mailboxID string) ([]Alias, error) {
	data, err := c.do(ctx, http.MethodGet, "/v1/mailboxes/"+url.PathEscape(mailboxID)+"/aliases", nil, "")
	if err != nil {
		return nil, err
	}
	var out []Alias
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("decoding response: %w", err)
	}
	return out, nil
}

// GetAlias finds one alias by ID within a mailbox's alias list. The API has
// no single-alias GET, so this filters the list endpoint.
func (c *Client) GetAlias(ctx context.Context, mailboxID, aliasID string) (*Alias, bool, error) {
	aliases, err := c.ListAliases(ctx, mailboxID)
	if err != nil {
		return nil, false, err
	}
	for i := range aliases {
		if aliases[i].ID == aliasID {
			return &aliases[i], true, nil
		}
	}
	return nil, false, nil
}

// CreateAlias adds an alias to a mailbox.
// POST /v1/mailboxes/{id}/aliases with an Idempotency-Key header.
func (c *Client) CreateAlias(ctx context.Context, mailboxID, address, idempotencyKey string) (*Alias, error) {
	path := "/v1/mailboxes/" + url.PathEscape(mailboxID) + "/aliases"
	data, err := c.do(ctx, http.MethodPost, path, map[string]string{"address": address}, idempotencyKey)
	if err != nil {
		return nil, err
	}
	return decode[Alias](data)
}

// DeleteAlias removes an alias from a mailbox.
// DELETE /v1/mailboxes/{id}/aliases/{aliasId}
func (c *Client) DeleteAlias(ctx context.Context, mailboxID, aliasID string) error {
	path := "/v1/mailboxes/" + url.PathEscape(mailboxID) + "/aliases/" + url.PathEscape(aliasID)
	_, err := c.do(ctx, http.MethodDelete, path, nil, "")
	return err
}
