package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
	"sort"
	"strconv"
	"strings"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func findModel(c *domain.BusinessConfig, id string) int {
	for i, m := range c.Models {
		if m.ID == id {
			return i
		}
	}
	return -1
}
func findPrice(c *domain.BusinessConfig, id string) int {
	for i, p := range c.Prices {
		if p.ModelID == id {
			return i
		}
	}
	return -1
}
func (s *SQLStore) WriteModel(ctx context.Context, id string, req domain.ModelWrite) (domain.Draft, error) {
	return s.MutateDraft(ctx, req.DraftRevision, func(c *domain.BusinessConfig) ([]domain.AuditEvent, error) { return writeModelConfig(c, id, req) })
}
func writeModelConfig(c *domain.BusinessConfig, id string, req domain.ModelWrite) ([]domain.AuditEvent, error) {
	if req.MappingOnly && (req.Price != nil || req.PricingEnabled != nil) {
		return nil, domain.Invalid("mapping_only", "pricing_fields_forbidden")
	}
	if req.AppendOnly {
		if id != "" {
			return nil, domain.Invalid("append_only", "create_only")
		}
		for i, model := range c.Models {
			if model.PublicName == req.PublicName {
				return appendModelChannels(c, i, req.ModelInput)
			}
		}
	}
	index := findModel(c, id)
	req.ModelInput = req.ModelInput.WithIncompleteRouting(index >= 0 && c.Models[index].RoutingIncomplete)
	if err := req.ModelInput.ValidateChannels(c.Channels); err != nil {
		return nil, err
	}
	if id != "" && index < 0 {
		return nil, domain.ErrNotFound
	}
	for _, m := range c.Models {
		if m.PublicName == req.PublicName && m.ID != id {
			return nil, domain.Invalid("public_name", "duplicate")
		}
	}
	policy := req.RoutingPolicy.Clone()
	if policy == nil {
		policy = domain.DefaultRoutingPolicy()
		if index >= 0 {
			policy = c.Models[index].RoutingPolicy.Clone()
			if policy == nil {
				policy = domain.LegacyRoutingPolicy()
			}
		}
	}
	if err := policy.Validate(0); err != nil {
		return nil, err
	}
	wasCanonical := index >= 0 && len(c.Models[index].ChannelBindings) > 0
	old := map[string]domain.ModelChannel{}
	if index >= 0 {
		for _, b := range c.Models[index].Bindings() {
			old[b.ChannelID] = b
		}
	}
	bindings := append([]domain.ModelChannel{}, req.ChannelBindings...)
	if len(bindings) == 0 {
		if index >= 0 && len(c.Models[index].Bindings()) > 1 {
			return nil, domain.Invalid("channel_bindings", "required_for_multi_channel_model")
		}
		if req.ChannelID != "" || len(req.Routes) != 0 {
			bindings = []domain.ModelChannel{{ChannelID: req.ChannelID, Enabled: true, Weight: 1, RoutingStrategy: req.RoutingStrategy, Routes: req.Routes}}
		}
	}
	for bi := range bindings {
		b := &bindings[bi]
		*b = b.Clone()
		b.NormalizeTargetStatuses()
		if b.RoutingStrategy == domain.Priority && policy.Mode != "failover" {
			return nil, domain.Invalid("routing_strategy", "priority_requires_failover")
		}
		previous := old[b.ChannelID]
		if b.ID == "" {
			if len(req.ChannelBindings) == 0 && previous.ID != "" {
				b.ID = previous.ID
			} else {
				b.ID = newID("assoc_")
			}
		} else if b.ID != previous.ID {
			return nil, domain.Invalid("association_id", "foreign_or_unknown")
		}
		allowed := map[string]bool{}
		if previous.ID == b.ID {
			for _, r := range previous.Routes {
				allowed[r.ID] = true
			}
		}
		b.Routes = append([]domain.TargetRoute{}, b.Routes...)
		for i := range b.Routes {
			if b.Routes[i].ID == "" {
				b.Routes[i].ID = newID("target_")
			} else if !allowed[b.Routes[i].ID] {
				return nil, domain.Invalid("target_route_id", "foreign_or_unknown")
			}
		}
	}
	displayName := ""
	if index >= 0 {
		displayName = c.Models[index].DisplayName
	}
	if req.DisplayName != nil {
		displayName = *req.DisplayName
	}
	if id == "" {
		if len(c.Models) >= domain.MaxModels {
			return nil, domain.Invalid("models", "too_many")
		}
		id = newID("model_")
		index = len(c.Models)
		c.Models = append(c.Models, domain.Model{})
	}
	var reference *domain.ReferencePricing
	if index < len(c.Models) {
		reference = c.Models[index].ReferencePricing
	}
	pending := c.Models[index].RepricingRequired
	c.Models[index] = domain.Model{RepricingRequired: pending, ReferencePricing: reference, DisplayName: displayName, RoutingPolicy: policy, ID: id, PublicName: req.PublicName, Protocols: req.Protocols, ChannelBindings: bindings, ChannelStrategy: req.ChannelStrategy, Routes: []domain.TargetRoute{}}
	if c.Models[index].ChannelStrategy == "" {
		c.Models[index].ChannelStrategy = domain.RoundRobin
	}
	if len(req.ChannelBindings) == 0 && !wasCanonical && len(bindings) != 0 {
		// Keep the legacy shape for old single-channel API clients and fixtures.
		c.Models[index].ChannelBindings = nil
		c.Models[index].ChannelStrategy = ""
		c.Models[index].ChannelID = bindings[0].ChannelID
		c.Models[index].RoutingStrategy = bindings[0].RoutingStrategy
		c.Models[index].Routes = bindings[0].Routes
	}
	c.Models[index].RoutingIncomplete = !c.Models[index].RoutingComplete(c.Channels)
	domain.PruneReferenceTargets(&c.Models[index])
	c.SchemaVersion = 7
	pi := findPrice(c, id)
	events := []domain.AuditEvent{{Action: domain.AuditModel, EntityID: id}}
	if req.PricingEnabled != nil && !*req.PricingEnabled {
		if req.Price != nil {
			return nil, domain.Invalid("price", "pricing_disabled")
		}
		if pi >= 0 {
			c.Prices = append(c.Prices[:pi], c.Prices[pi+1:]...)
			events = append(events, domain.AuditEvent{Action: domain.AuditPrice, EntityID: id})
		}
	} else if req.Price != nil {
		price := domain.PriceFromInput(id, *req.Price)
		if pi >= 0 {
			previous := c.Prices[pi]
			evidence := previous.ReferenceEvidence
			previous.ReferenceEvidence = nil
			if equalJSON(previous, price) {
				price.ReferenceEvidence = evidence
			}
		}
		if err := price.ValidateDraft(); err != nil {
			return nil, err
		}
		if pi < 0 {
			c.Prices = append(c.Prices, price)
		} else {
			c.Prices[pi] = price
		}
		events = append(events, domain.AuditEvent{Action: domain.AuditPrice, EntityID: id})
	} else if req.PricingEnabled != nil && *req.PricingEnabled && pi < 0 {
		return nil, domain.Invalid("price", "required_when_enabled")
	}
	return events, nil
}

func (s *SQLStore) DeleteModel(ctx context.Context, id string, rev domain.DraftRevision) (domain.Draft, error) {
	return s.DeleteEntities(ctx, "model", domain.BatchDeleteRequest{DraftRevision: rev, IDs: []string{id}})
}
func (s *SQLStore) Models(ctx context.Context, channel, query string, limit, offset int, expected domain.DraftRevision, order string) (domain.ModelPage, error) {
	page := domain.ModelPage{Items: []domain.ModelRow{}}
	if limit < 1 || limit > 100 || offset < 0 {
		return page, domain.Invalid("pagination", "invalid")
	}
	if order != "" && order != "name_asc" && order != "name_desc" {
		return page, domain.Invalid("sort", "invalid")
	}
	tx, err := s.config.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return page, err
	}
	defer tx.Rollback()
	var raw, liveRaw string
	if err = tx.QueryRowContext(ctx, `SELECT d.revision,d.config_json,v.config_json,v.id FROM config_drafts d JOIN app_meta a ON a.id=1 JOIN config_versions v ON v.id=a.active_version_id WHERE d.id=1`).Scan(&page.DraftRevision, &raw, &liveRaw, &page.ActiveVersion); err != nil {
		return page, err
	}
	if Immediate(ctx) {
		page.DraftRevision = domain.DraftRevision(page.ActiveVersion)
		raw = liveRaw
	}
	if expected != 0 && expected != page.DraftRevision {
		return page, domain.ErrConflict
	}
	c, err := domain.DecodeConfig([]byte(raw))
	if err != nil {
		return page, err
	}
	live, err := domain.DecodeConfig([]byte(liveRaw))
	if err != nil {
		return page, err
	}
	prices, livePrices, liveModels := map[string]domain.Price{}, map[string]domain.Price{}, map[string]domain.Model{}
	for _, p := range c.Prices {
		prices[p.ModelID] = p
	}
	for _, p := range live.Prices {
		livePrices[p.ModelID] = p
	}
	for _, m := range live.Models {
		liveModels[m.ID] = m
	}
	channelNames := map[string]string{}
	for _, ch := range c.Channels {
		channelNames[ch.ID] = strings.ToLower(ch.Name)
	}
	query = strings.ToLower(query)
	// Only reorder this request's decoded configuration, never the saved model
	// order used by existing clients. Sort before slicing pages so nearby names
	// remain adjacent across the full result set.
	if order != "" {
		sort.Slice(c.Models, func(i, j int) bool {
			a, b := c.Models[i], c.Models[j]
			comparison := strings.Compare(strings.ToLower(a.PublicName), strings.ToLower(b.PublicName))
			if comparison == 0 {
				comparison = strings.Compare(a.PublicName, b.PublicName)
			}
			if comparison == 0 {
				comparison = strings.Compare(a.ID, b.ID)
			}
			if order == "name_desc" {
				return comparison > 0
			}
			return comparison < 0
		})
	}
	for _, m := range c.Models {
		match := strings.Contains(strings.ToLower(m.PublicName), query) || strings.Contains(strings.ToLower(m.DisplayName), query)
		for _, b := range m.Bindings() {
			match = match || strings.Contains(channelNames[b.ChannelID], query)
			for _, r := range b.Routes {
				match = match || strings.Contains(strings.ToLower(r.DownstreamName), query)
			}
		}
		if channel != "" && !m.UsesChannel(channel) || !match {
			continue
		}
		page.Total++
		if page.Total <= offset || len(page.Items) == limit {
			continue
		}
		price, priced := prices[m.ID]
		livePrice, livePriced := livePrices[m.ID]
		published := reflect.DeepEqual(m, liveModels[m.ID]) && priced == livePriced && reflect.DeepEqual(price, livePrice)
		if !priced {
			price = domain.Price{ModelID: m.ID, BillingType: domain.TokenBilling}
		}
		row := domain.ModelRow{Model: m, Price: price, PricingEnabled: priced, Published: published, PublishErrors: []domain.FieldError{}}
		if err := price.ValidatePublish(); priced && err != nil {
			if e, ok := err.(*domain.ValidationError); ok {
				row.PublishErrors = e.Fields
			}
		}
		row.ChannelBindings = m.Bindings()
		if row.ChannelStrategy == "" {
			row.ChannelStrategy = domain.RoundRobin
		}
		page.Items = append(page.Items, row)
	}
	if offset > page.Total {
		return page, domain.Invalid("cursor", "out_of_range")
	}
	if offset+len(page.Items) < page.Total {
		cursor := strconv.FormatInt(int64(page.DraftRevision), 10) + "." + strconv.Itoa(offset+len(page.Items))
		page.NextCursor = &cursor
	}
	return page, nil
}

// EqualJSON is used for values where nil and an empty slice have distinct wire meaning.
func equalJSON(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}
