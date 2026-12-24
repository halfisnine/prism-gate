package domain

import (
	"net/url"
	"strings"
)

const MaxChannels = 200
const MaxImportItems = 1000
const MaxCredentialBytes = 8192

type ChannelInput struct {
	QuotaMode          *string            `json:"quota_mode,omitempty"`
	HeaderSet          *map[string]string `json:"header_set,omitempty"`
	HeaderRemove       *[]string          `json:"header_remove,omitempty"`
	IPRewrite          *IPInput           `json:"ip_rewrite,omitempty"`
	Name               string             `json:"name"`
	Adapter            Adapter            `json:"adapter"`
	BaseURL            string             `json:"base_url"`
	Enabled            bool               `json:"enabled"`
	Protocols          []Protocol         `json:"protocols"`
	AttemptPolicy      *AttemptPolicy     `json:"attempt_policy,omitempty"`
	Timeouts           TimeoutOverrides   `json:"timeouts"`
	ErrorRules         []ErrorRule        `json:"error_rules"`
	QuotaRules         []QuotaRule        `json:"quota_rules,omitzero"`
	QuotaErrorResponse *QuotaResponse     `json:"quota_error_response,omitempty"`
}
type ChannelWrite struct {
	DraftRevision DraftRevision `json:"draft_revision"`
	ChannelInput
	InitialKeys []InitialKeyInput `json:"initial_keys,omitempty"`
}

// InitialKeyInput is accepted only when creating a channel. Credentials are
// encrypted in the same transaction and never included in configuration JSON.
type InitialKeyInput struct {
	Credential string `json:"credential"`
	Name       string `json:"name,omitempty"`
	Note       string `json:"note,omitempty"`
}
type BatchDeleteRequest struct {
	DraftRevision DraftRevision `json:"draft_revision"`
	IDs           []string      `json:"ids"`
}
type RevisionRequest struct {
	DraftRevision DraftRevision `json:"draft_revision"`
}
type KeyImport struct {
	DraftRevision DraftRevision `json:"draft_revision"`
	ChannelID     string        `json:"channel_id"`
	Format        string        `json:"format"`
	Content       string        `json:"content"`
	Name          string        `json:"name,omitempty"`
	Note          string        `json:"note,omitempty"`
}
type ImportItem struct {
	Line   int    `json:"line"`
	Status string `json:"status"`
	KeyID  string `json:"key_id,omitempty"`
	Code   string `json:"code,omitempty"`
}
type ImportResult struct {
	DraftRevision DraftRevision `json:"draft_revision"`
	Items         []ImportItem  `json:"items"`
	Created       int           `json:"created"`
	Duplicate     int           `json:"duplicate"`
	Invalid       int           `json:"invalid"`
}
type KeyEdit struct {
	DraftRevision DraftRevision `json:"draft_revision"`
	Name          string        `json:"name"`
	Note          string        `json:"note"`
}
type KeyReplace struct {
	KeyEdit
	Credential string `json:"credential"`
}
type RetirementResult struct {
	DraftRevision          DraftRevision `json:"draft_revision"`
	KeyID                  string        `json:"key_id"`
	ActiveReference        bool          `json:"active_reference"`
	VersionReferences      int           `json:"version_references"`
	ConversationReferences *int          `json:"conversation_references"`
	SecretsRetained        bool          `json:"secrets_retained"`
}
type ReplacementResult struct {
	DraftRevision DraftRevision    `json:"draft_revision"`
	NewKeyID      string           `json:"new_key_id"`
	Retired       RetirementResult `json:"retired"`
}
type KeyView struct {
	PreventAutoDisable   bool          `json:"prevent_auto_disable"`
	BoundIP              string        `json:"bound_ip"`
	IPRewriteEnabled     bool          `json:"ip_rewrite_enabled"`
	DisabledReason       string        `json:"disabled_reason"`
	StateUpdatedAt       string        `json:"state_updated_at"`
	ID                   string        `json:"id"`
	ChannelID            string        `json:"channel_id"`
	Name                 string        `json:"name"`
	Note                 string        `json:"note"`
	CredentialConfigured bool          `json:"credential_configured"`
	Enabled              bool          `json:"enabled"`
	StateRevision        StateRevision `json:"state_revision"`
	DraftMember          bool          `json:"draft_member"`
	PublishedMember      bool          `json:"published_member"`
}
type KeyPage struct {
	Items         []KeyView     `json:"items"`
	NextCursor    *string       `json:"next_cursor"`
	DraftRevision DraftRevision `json:"draft_revision"`
}
type ChannelPage struct {
	Items         []Channel     `json:"items"`
	NextCursor    *string       `json:"next_cursor"`
	DraftRevision DraftRevision `json:"draft_revision"`
}

func Invalid(field, code string) error {
	return &ValidationError{Fields: []FieldError{{Field: field, Code: code}}}
}
func ValidCredential(value string) bool {
	if len(value) < 1 || len(value) > MaxCredentialBytes {
		return false
	}
	for _, c := range []byte(value) {
		if c < 33 || c > 126 {
			return false
		}
	}
	return true
}
func (c ChannelInput) Validate(settings Settings, maxSeconds int) error {
	if _, err := CompileGlobalQuotaRules(settings.GlobalQuotaRules); err != nil {
		return err
	}
	return c.validateWithKnownGlobalQuota(settings, maxSeconds)
}

func (c ChannelInput) validateWithKnownGlobalQuota(settings Settings, maxSeconds int) error {
	if !ValidName(c.Name, 128) {
		return Invalid("name", "invalid")
	}
	if c.Adapter != NewAPI && c.Adapter != Sub2API && c.Adapter != Compatible {
		return Invalid("adapter", "invalid")
	}
	u, err := url.Parse(c.BaseURL)
	if err != nil || len(c.BaseURL) > 2048 || u == nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.Opaque != "" {
		return Invalid("base_url", "invalid")
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return Invalid("base_url", "invalid_query")
	}
	for k := range query {
		if credentialQueryName(k) {
			return Invalid("base_url", "credential_query")
		}
	}
	if strings.ContainsAny(c.BaseURL, "\r\n\t ") {
		return Invalid("base_url", "invalid")
	}
	if len(c.Protocols) == 0 || len(c.Protocols) > 4 {
		return Invalid("protocols", "invalid")
	}
	seen := map[Protocol]bool{}
	for _, p := range c.Protocols {
		if (p != Chat && p != Responses && p != Messages && p != Gemini) || seen[p] {
			return Invalid("protocols", "invalid")
		}
		seen[p] = true
	}
	if c.AttemptPolicy != nil {
		settings.AttemptPolicy = *c.AttemptPolicy
	}
	settings.Timeouts = c.Timeouts.Resolve(settings.Timeouts)
	if err := ValidateChannelErrorRules(c.ErrorRules); err != nil {
		return err
	}
	if err := settings.validateWithoutGlobalQuota(maxSeconds); err != nil {
		return err
	}
	if c.QuotaMode != nil && !ValidQuotaMode(*c.QuotaMode) {
		return Invalid("quota_mode", "invalid")
	}
	if _, err := CompileQuotaRules(c.QuotaRules); err != nil {
		return err
	}
	if q := c.QuotaErrorResponse; q != nil && q.Enabled && (!ValidName(q.Message, 1024)) {
		return Invalid("quota_error_response", "invalid")
	}
	if c.QuotaErrorResponse != nil && len(c.QuotaErrorResponse.Message) > 1024 {
		return Invalid("quota_error_response", "too_long")
	}
	return nil
}
func (o TimeoutOverrides) Resolve(t Timeouts) Timeouts {
	if o.Connect != nil {
		t.Connect = *o.Connect
	}
	if o.First != nil {
		t.First = *o.First
	}
	if o.Idle != nil {
		t.Idle = *o.Idle
	}
	if o.Total != nil {
		t.Total = *o.Total
	}
	return t
}
func (c ChannelInput) Apply(dst *Channel) {
	if c.QuotaMode != nil {
		dst.QuotaMode = *c.QuotaMode
	}
	if c.QuotaRules != nil {
		dst.QuotaRules = c.QuotaRules
	} else if dst.Name == "" {
		dst.QuotaRules = DefaultQuotaRules(c.Adapter)
	}
	dst.Name = c.Name
	dst.Adapter = c.Adapter
	dst.BaseURL = c.BaseURL
	dst.Enabled = c.Enabled
	dst.Protocols = c.Protocols
	dst.AttemptPolicy = c.AttemptPolicy
	dst.Timeouts = c.Timeouts
	dst.ErrorRules = c.ErrorRules
	dst.QuotaErrorResponse = c.QuotaErrorResponse
	if dst.ErrorRules == nil {
		dst.ErrorRules = []ErrorRule{}
	}
}

// Base URLs are versioned configuration, so common bearer, OAuth and signed-URL
// credential fields belong in dedicated secret storage, never query parameters.
func credentialQueryName(name string) bool {
	name = strings.ToLower(strings.ReplaceAll(name, "-", "_"))
	for _, marker := range []string{"key", "token", "auth", "secret", "password", "signature", "credential", "passwd", "bearer"} {
		if strings.Contains(name, marker) {
			return true
		}
	}
	switch name {
	case "sig", "client_id", "clientid", "pwd", "jwt", "hmac", "session", "session_id", "sessionid", "ticket", "code":
		return true
	}
	return false
}
