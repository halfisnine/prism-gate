package domain

import (
	"encoding/json"
	"reflect"
	"sort"
	"strings"
	"unicode/utf8"
)

type PublishRequest struct {
	ExpectedDraftRevision DraftRevision `json:"expected_draft_revision"`
	ExpectedActiveVersion VersionID     `json:"expected_active_version"`
	SourceVersion         VersionID     `json:"source_version,omitempty"`
	Note                  string        `json:"note"`
}
type DiscardRequest struct {
	ExpectedDraftRevision DraftRevision `json:"expected_draft_revision"`
	ExpectedActiveVersion VersionID     `json:"expected_active_version"`
}
type PublicationResult struct {
	VersionID     VersionID `json:"version_id"`
	SourceVersion VersionID `json:"source_version,omitempty"`
	Draft         Draft     `json:"draft"`
}
type FieldDifference struct {
	Field           string  `json:"field"`
	Before          *string `json:"before"`
	After           *string `json:"after"`
	BeforeTruncated bool    `json:"before_truncated"`
	AfterTruncated  bool    `json:"after_truncated"`
}
type ConfigDifference struct {
	Values  []FieldDifference `json:"values,omitempty"`
	Section string            `json:"section"`
	ID      string            `json:"id"`
	Name    string            `json:"name"`
	Action  string            `json:"action"`
	Fields  []string          `json:"fields"`
}
type DraftDifference struct {
	DraftRevision DraftRevision      `json:"draft_revision"`
	ActiveVersion VersionID          `json:"active_version"`
	Changes       []ConfigDifference `json:"changes"`
}

func ValidateConfig(c BusinessConfig, maxSeconds int) error {
	_, err := ValidateConfigWithQuota(c, maxSeconds)
	return err
}

// ValidateConfigWithQuota returns the validated global patterns for reuse by the
// snapshot. They are compiled once per adapter, independent of channel count.
func ValidateConfigWithQuota(c BusinessConfig, maxSeconds int) (map[Adapter][]CompiledQuotaRule, error) {
	var global map[Adapter][]CompiledQuotaRule
	err := validateConfig(c, maxSeconds, &global)
	return global, err
}

func validateConfig(c BusinessConfig, maxSeconds int, global *map[Adapter][]CompiledQuotaRule) error {
	if c.SchemaVersion != 1 && c.SchemaVersion != 2 && c.SchemaVersion != 3 && c.SchemaVersion != 4 && c.SchemaVersion != 5 && c.SchemaVersion != 6 && c.SchemaVersion != 7 {
		return Invalid("schema_version", "unsupported")
	}
	raw, err := json.Marshal(c)
	if err != nil || len(raw) > MaxConfigBytes {
		return Invalid("config", "too_large")
	}
	if err = c.ValidatePricingExport(); err != nil {
		return err
	}
	*global, err = CompileGlobalQuotaRules(c.Settings.GlobalQuotaRules)
	if err != nil {
		return err
	}
	if err = c.Settings.validateWithoutGlobalQuota(maxSeconds); err != nil {
		return err
	}
	if len(c.Channels) > MaxChannels || len(c.Models) > MaxModels {
		return Invalid("config", "too_many")
	}
	channels := map[string]Channel{}
	identities := map[string]bool{}
	keys := map[string]KeyConfig{}
	models := map[string]bool{}
	names := map[string]bool{}
	routes := map[string]bool{}
	prices := map[string]bool{}
	for _, ch := range c.Channels {
		if !ValidQuotaMode(ch.QuotaMode) {
			return Invalid("quota_mode", "invalid")
		}
		if !ValidID(ch.ID) || channels[ch.ID].ID != "" || !ValidID(ch.RouteIdentityID) || identities[ch.RouteIdentityID] {
			return Invalid("channels", "duplicate_or_invalid_id")
		}
		in := ChannelInput{Name: ch.Name, Adapter: ch.Adapter, BaseURL: ch.BaseURL, Enabled: ch.Enabled, Protocols: ch.Protocols, AttemptPolicy: ch.AttemptPolicy, Timeouts: ch.Timeouts, ErrorRules: ch.ErrorRules, QuotaErrorResponse: ch.QuotaErrorResponse, QuotaRules: ch.QuotaRules}
		if err = in.validateWithKnownGlobalQuota(c.Settings, maxSeconds); err != nil {
			return err
		}
		if _, _, err = NormalizeHeaderRules(ch.HeaderSet, ch.HeaderRemove); err != nil {
			return err
		}
		ip, e := NormalizeIPInput(IPInput{Enabled: ch.IPRewrite.Enabled, Headers: ch.IPRewrite.Headers, Addresses: ch.IPRewrite.Addresses})
		if e != nil {
			return e
		}
		if !reflect.DeepEqual(ip.Addresses, ch.IPRewrite.Addresses) {
			return Invalid("ip_addresses", "not_normalized")
		}
		pool := map[string]bool{}
		for _, a := range ip.Addresses {
			pool[a] = true
		}
		used := map[string]bool{}
		for id, a := range ch.IPRewrite.Bindings {
			if !ValidID(id) || !pool[a] || used[a] {
				return Invalid("ip_bindings", "invalid_or_duplicate")
			}
			used[a] = true
		}
		if ch.PricingSource != nil {
			if e := ch.PricingSource.Validate(); e != nil {
				return e
			}
		}
		if ch.QualitySource != nil {
			if e := ch.QualitySource.Validate(); e != nil {
				return e
			}
		}
		channels[ch.ID] = ch
		identities[ch.RouteIdentityID] = true
	}
	for _, k := range c.Keys {
		if !ValidID(k.ID) || keys[k.ID].ID != "" || channels[k.ChannelID].ID == "" || !ValidID(k.SecretRef) || !validKeyName(k) {
			return Invalid("keys", "invalid_or_duplicate")
		}
		keys[k.ID] = k
	}
	for _, ch := range c.Channels {
		for id := range ch.IPRewrite.Bindings {
			if k, ok := keys[id]; ok && k.ChannelID != ch.ID {
				return Invalid("ip_bindings", "channel_mismatch")
			}
		}
	}
	associations := map[string]bool{}
	for _, m := range c.Models {
		if m.ReferencePricing != nil {
			if e := m.ReferencePricing.Validate(m); e != nil {
				return e
			}
		}
		if c.SchemaVersion >= 5 || m.RoutingPolicy != nil {
			if err := m.RoutingPolicy.Validate(maxSeconds); err != nil {
				return err
			}
		}
		if !ValidID(m.ID) || models[m.ID] || names[m.PublicName] {
			return Invalid("models", "invalid_reference_or_duplicate")
		}
		if err = m.Input().ValidateChannels(c.Channels); err != nil {
			return err
		}
		for _, b := range m.Bindings() {
			if !ValidID(b.ID) || associations[b.ID] {
				return Invalid("association_id", "duplicate_or_invalid_id")
			}
			associations[b.ID] = true
			for _, r := range b.Routes {
				if !ValidID(r.ID) || routes[r.ID] {
					return Invalid("target_route_id", "duplicate_or_invalid_id")
				}
				routes[r.ID] = true
			}
		}
		models[m.ID] = true
		names[m.PublicName] = true
	}
	for _, p := range c.Prices {
		if !models[p.ModelID] || prices[p.ModelID] {
			return Invalid("prices", "invalid_reference_or_duplicate")
		}
		if err = p.ValidatePublish(); err != nil {
			return err
		}
		prices[p.ModelID] = true
	}
	return nil
}
func validKeyName(k KeyConfig) bool {
	return ValidName(k.Name, 128) && len(k.Note) <= 1024 && utf8.ValidString(k.Note) && !strings.ContainsRune(k.Note, 0)
}
func Differences(before, after BusinessConfig) []ConfigDifference {
	return differences(before, after, false)
}
func DifferencesWithValues(before, after BusinessConfig) []ConfigDifference {
	return differences(before, after, true)
}
func differences(before, after BusinessConfig, values bool) []ConfigDifference {
	out := []ConfigDifference{}
	remaining := 128 << 10
	preview := func(value any, present bool) (*string, bool) {
		if !present {
			return nil, false
		}
		raw, _ := json.Marshal(value)
		limit := 2048
		if remaining < limit {
			limit = remaining
		}
		truncated := len(raw) > limit
		if truncated {
			for limit > 0 && !utf8.RuneStart(raw[limit]) {
				limit--
			}
			raw = raw[:limit]
		}
		remaining -= len(raw)
		text := string(raw)
		return &text, truncated
	}
	compare := func(section string, old, new map[string]map[string]any, names map[string]string) {
		ids := map[string]bool{}
		for id := range old {
			ids[id] = true
		}
		for id := range new {
			ids[id] = true
		}
		ordered := []string{}
		for id := range ids {
			ordered = append(ordered, id)
		}
		sort.Strings(ordered)
		for _, id := range ordered {
			a, aok := old[id]
			b, bok := new[id]
			delete(a, "pricing_mapping_fingerprint")
			delete(b, "pricing_mapping_fingerprint")
			delete(a, "legacy_association_id")
			delete(b, "legacy_association_id")
			if reflect.DeepEqual(a, b) {
				continue
			}
			action := "修改"
			if !aok {
				action = "新增"
			}
			if !bok {
				action = "删除"
			}
			fields := []string{}
			all := map[string]bool{}
			for k := range a {
				all[k] = true
			}
			for k := range b {
				all[k] = true
			}
			for k := range all {
				if !reflect.DeepEqual(a[k], b[k]) {
					fields = append(fields, k)
				}
			}
			sort.Strings(fields)
			item := ConfigDifference{Section: section, ID: id, Name: names[id], Action: action, Fields: fields}
			if values {
				for _, field := range fields {
					av, aok := a[field]
					bv, bok := b[field]
					before, bt := preview(av, aok)
					after, at := preview(bv, bok)
					item.Values = append(item.Values, FieldDifference{Field: field, Before: before, After: after, BeforeTruncated: bt, AfterTruncated: at})
				}
			}
			out = append(out, item)
		}
	}
	index := func(value any, idField, nameField string) (map[string]map[string]any, map[string]string) {
		raw, _ := json.Marshal(value)
		var rows []map[string]any
		_ = json.Unmarshal(raw, &rows)
		result := map[string]map[string]any{}
		names := map[string]string{}
		for _, row := range rows {
			id, _ := row[idField].(string)
			result[id] = row
			if name, _ := row[nameField].(string); name != "" {
				names[id] = name
			} else {
				names[id] = id
			}
		}
		return result, names
	}
	pairs := []struct {
		section  string
		old, new any
		id, name string
	}{{"渠道", before.Channels, after.Channels, "id", "name"}, {"Key", before.Keys, after.Keys, "id", "name"}, {"模型", before.Models, after.Models, "id", "public_name"}, {"报价", before.Prices, after.Prices, "model_id", "model_id"}, {"全局设置", []any{map[string]any{"id": "settings", "settings": before.Settings}}, []any{map[string]any{"id": "settings", "settings": after.Settings}}, "id", "id"}}
	priceNames := map[string]string{}
	for _, model := range before.Models {
		priceNames[model.ID] = model.PublicName
	}
	for _, model := range after.Models {
		priceNames[model.ID] = model.PublicName
	}
	for _, pair := range pairs {
		a, an := index(pair.old, pair.id, pair.name)
		b, bn := index(pair.new, pair.id, pair.name)
		for id, name := range bn {
			an[id] = name
		}
		if pair.section == "报价" {
			for id, name := range priceNames {
				an[id] = name
			}
		}
		compare(pair.section, a, b, an)
	}
	return out
}
