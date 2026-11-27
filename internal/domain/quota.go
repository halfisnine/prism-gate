package domain

import (
	"regexp"
	"regexp/syntax"
	"strings"
)

// Supplemental classification is separate from final response rewriting. All
// configured conditions are ANDed; codes/statuses within a list are alternatives.
type QuotaRule struct {
	ID       string   `json:"id"`
	Enabled  bool     `json:"enabled"`
	Statuses []int    `json:"statuses,omitempty"`
	Codes    []string `json:"codes,omitempty"`
	Message  string   `json:"message"`
	Regex    bool     `json:"regex"`
	Reason   string   `json:"reason"`
}
type CompiledQuotaRule struct {
	Rule    QuotaRule
	Pattern *regexp.Regexp
}

func CompileQuotaRules(rules []QuotaRule) ([]CompiledQuotaRule, error) {
	if len(rules) > 16 {
		return nil, Invalid("quota_rules", "too_many")
	}
	out := make([]CompiledQuotaRule, 0, len(rules))
	seen := map[string]bool{}
	for _, r := range rules {
		if !ValidID(r.ID) || seen[r.ID] || len(r.Message) < 12 || len(r.Message) > 256 || strings.TrimSpace(r.Message) != r.Message || len(r.Codes) > 8 || len(r.Statuses) > 8 {
			return nil, Invalid("quota_rules", "invalid")
		}
		if r.Reason != "balance" && r.Reason != "key_quota" && r.Reason != "preconsume" {
			return nil, Invalid("quota_rules", "invalid_reason")
		}
		seen[r.ID] = true
		for _, c := range r.Codes {
			if !ValidName(c, 128) {
				return nil, Invalid("quota_rules", "invalid_code")
			}
		}
		for _, s := range r.Statuses {
			if s != 200 && (s < 400 || s > 599) {
				return nil, Invalid("quota_rules", "invalid_status")
			}
		}
		c := CompiledQuotaRule{Rule: r}
		if r.Regex {
			// Anchored, bounded RE2 with a meaningful literal prefix. Disallow broad
			// catch-alls such as quota/balance or .* and all executable expressions.
			if !strings.HasPrefix(r.Message, "^") {
				return nil, Invalid("quota_rules", "unanchored_regex")
			}
			tree, parseErr := syntax.Parse(r.Message, syntax.Perl)
			if parseErr != nil || regexCost(tree) > 256 {
				return nil, Invalid("quota_rules", "complex_regex")
			}
			pattern, err := regexp.Compile(r.Message)
			if err != nil {
				return nil, Invalid("quota_rules", "invalid_regex")
			}
			prefix, _ := pattern.LiteralPrefix()
			if len(prefix) < 12 {
				return nil, Invalid("quota_rules", "broad_regex")
			}
			c.Pattern = pattern
		}
		out = append(out, c)
	}
	return out, nil
}

// Bound expansion before compiling counted repetition into a regexp program.
func regexCost(r *syntax.Regexp) int {
	if r == nil {
		return 257
	}
	n := 1 + len(r.Rune)
	for _, s := range r.Sub {
		n += regexCost(s)
		if n > 256 {
			return 257
		}
	}
	if r.Op == syntax.OpRepeat {
		factor := r.Max
		if factor < 0 {
			factor = r.Min + 1
		}
		if factor > 16 {
			return 257
		}
		n *= factor + 1
	}
	return n
}
