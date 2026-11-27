package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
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
	return s.MutateDraft(ctx, req.DraftRevision, func(c *domain.BusinessConfig) ([]domain.AuditEvent, error) {
		ci := findChannel(c, req.ChannelID)
		if ci < 0 {
			return nil, domain.Invalid("channel_id", "not_found")
		}
		if err := req.ModelInput.Validate(c.Channels[ci]); err != nil {
			return nil, err
		}
		index := findModel(c, id)
		if id != "" && index < 0 {
			return nil, domain.ErrNotFound
		}
		for _, m := range c.Models {
			if m.PublicName == req.PublicName && m.ID != id {
				return nil, domain.Invalid("public_name", "duplicate")
			}
		}
		allowed := map[string]bool{}
		if index >= 0 && c.Models[index].ChannelID == req.ChannelID {
			for _, r := range c.Models[index].Routes {
				allowed[r.ID] = true
			}
		}
		routes := append([]domain.TargetRoute{}, req.Routes...)
		for i := range routes {
			if routes[i].ID == "" {
				routes[i].ID = newID("target_")
			} else if !allowed[routes[i].ID] {
				return nil, domain.Invalid("target_route_id", "foreign_or_unknown")
			}
		}
		if id == "" {
			if len(c.Models) >= domain.MaxModels {
				return nil, domain.Invalid("models", "too_many")
			}
			id = newID("model_")
			index = len(c.Models)
			c.Models = append(c.Models, domain.Model{})
		}
		c.Models[index] = domain.Model{ID: id, PublicName: req.PublicName, ChannelID: req.ChannelID, Protocols: req.Protocols, RoutingStrategy: req.RoutingStrategy, Routes: routes}
		pi := findPrice(c, id)
		if pi < 0 {
			pi = len(c.Prices)
			c.Prices = append(c.Prices, domain.Price{ModelID: id, BillingType: domain.TokenBilling})
		}
		events := []domain.AuditEvent{{Action: domain.AuditModel, EntityID: id}}
		if req.Price != nil {
			price := domain.PriceFromInput(id, *req.Price)
			if err := price.ValidateDraft(); err != nil {
				return nil, err
			}
			c.Prices[pi] = price
			events = append(events, domain.AuditEvent{Action: domain.AuditPrice, EntityID: id})
		}
		return events, nil
	})
}
func (s *SQLStore) DeleteModel(ctx context.Context, id string, rev domain.DraftRevision) (domain.Draft, error) {
	return s.MutateDraft(ctx, rev, func(c *domain.BusinessConfig) ([]domain.AuditEvent, error) {
		i := findModel(c, id)
		if i < 0 {
			return nil, domain.ErrNotFound
		}
		c.Models = append(c.Models[:i], c.Models[i+1:]...)
		if p := findPrice(c, id); p >= 0 {
			c.Prices = append(c.Prices[:p], c.Prices[p+1:]...)
		}
		return []domain.AuditEvent{{Action: domain.AuditModel, EntityID: id}, {Action: domain.AuditPrice, EntityID: id}}, nil
	})
}
func (s *SQLStore) Models(ctx context.Context, channel, query string, limit, offset int, expected domain.DraftRevision) (domain.ModelPage, error) {
	page := domain.ModelPage{Items: []domain.ModelRow{}}
	if limit < 1 || limit > 100 || offset < 0 {
		return page, domain.Invalid("pagination", "invalid")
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
	query = strings.ToLower(query)
	for _, m := range c.Models {
		match := strings.Contains(strings.ToLower(m.PublicName), query)
		for _, r := range m.Routes {
			match = match || strings.Contains(strings.ToLower(r.DownstreamName), query)
		}
		if channel != "" && m.ChannelID != channel || !match {
			continue
		}
		page.Total++
		if page.Total <= offset || len(page.Items) == limit {
			continue
		}
		price := prices[m.ID]
		row := domain.ModelRow{Model: m, Price: price, Published: reflect.DeepEqual(m, liveModels[m.ID]) && reflect.DeepEqual(price, livePrices[m.ID]), PublishErrors: []domain.FieldError{}}
		if err := price.ValidatePublish(); err != nil {
			if e, ok := err.(*domain.ValidationError); ok {
				row.PublishErrors = e.Fields
			}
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
