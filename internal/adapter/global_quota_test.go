package adapter

import (
	"context"
	"github.com/halfisnine/prism-gate/internal/domain"
	"testing"
)

func TestGlobalQuotaPrecedenceIsolationAndProbeContext(t *testing.T) {
	local := domain.QuotaRule{ID: "same", Enabled: true, Codes: []string{"wallet_empty"}, Reason: "key_quota"}
	global := local
	global.Reason = "balance"
	settings := domain.Settings{GlobalQuotaRules: map[domain.Adapter][]domain.QuotaRule{domain.NewAPI: {global}}}
	ch := domain.Channel{Adapter: domain.NewAPI, QuotaMode: "inherit", QuotaRules: []domain.QuotaRule{local}}
	body := []byte(`{"error":{"code":"wallet_empty"}}`)
	check := func(want string) {
		t.Helper()
		rules, err := domain.CompileEffectiveQuotaRules(ch, settings)
		if err != nil {
			t.Fatal(err)
		}
		got := Classify(ch.Adapter, 403, body, rules)
		if got.RuleID != want {
			t.Fatalf("want %s got %+v", want, got)
		}
	}
	check("channel.same")
	ch.QuotaRules[0].Enabled = false
	check("global.same")
	for _, mode := range []string{"local", "", "disabled"} {
		ch.QuotaMode = mode
		check("")
	}
	ch.QuotaMode = "inherit"
	ch.Adapter = domain.Sub2API
	check("")
	ch.Adapter = domain.NewAPI
	settings.GlobalQuotaRules[domain.NewAPI][0].Enabled = false
	check("")
	settings.GlobalQuotaRules[domain.NewAPI] = nil
	check("")
	global.Enabled = true
	settings.GlobalQuotaRules[domain.NewAPI] = []domain.QuotaRule{global}
	rules, _ := domain.CompileEffectiveQuotaRules(ch, settings)
	ctx := WithQuotaRules(context.Background(), rules)
	if got := Classify(ch.Adapter, 403, body, quotaRulesFor(ctx, ch)); got.RuleID != "global.same" {
		t.Fatal(got)
	}
	// An explicitly empty set must suppress local rules in a disabled probe.
	ch.QuotaRules[0].Enabled = true
	if got := Classify(ch.Adapter, 403, body, quotaRulesFor(WithQuotaRules(ctx, nil), ch)); got.Category == "quota_insufficient" {
		t.Fatal("disabled context fell back", got)
	}
	for _, body := range []string{`{"error":{"code":"wallet_empty"}`, `{"error":{"code":"wallet_empty","message":"no active subscription"}}`} {
		if got := Classify(ch.Adapter, 403, []byte(body), rules); got.Category == "quota_insufficient" {
			t.Fatal("evidence guard bypassed")
		}
	}
}
