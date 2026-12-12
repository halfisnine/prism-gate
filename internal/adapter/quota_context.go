package adapter

import (
	"context"
	"github.com/halfisnine/prism-gate/internal/domain"
)

type quotaContextKey struct{}

func WithQuotaRules(ctx context.Context, rules []domain.CompiledQuotaRule) context.Context {
	return context.WithValue(ctx, quotaContextKey{}, rules)
}
func quotaRulesFor(ctx context.Context, ch domain.Channel) []domain.CompiledQuotaRule {
	if rules, ok := ctx.Value(quotaContextKey{}).([]domain.CompiledQuotaRule); ok {
		return rules
	}
	rules, _ := domain.CompileEffectiveQuotaRules(ch, domain.Settings{})
	return rules
}
