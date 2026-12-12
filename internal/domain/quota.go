package domain

import (
	"regexp"
	"regexp/syntax"
	"strconv"
	"strings"
)

// Configured classification is separate from final response rewriting. All
// configured conditions are ANDed; codes/statuses within a list are alternatives.
type QuotaRule struct {
	Name            string   `json:"name,omitempty"`
	Preset          bool     `json:"preset,omitempty"`
	IgnoreCase      bool     `json:"ignore_case,omitempty"`
	PositiveCapture string   `json:"positive_capture,omitempty"`
	ID              string   `json:"id"`
	Enabled         bool     `json:"enabled"`
	Statuses        []int    `json:"statuses,omitempty"`
	Codes           []string `json:"codes,omitempty"`
	Message         string   `json:"message"`
	Regex           bool     `json:"regex"`
	Reason          string   `json:"reason"`
}
type CompiledQuotaRule struct {
	Origin  string
	Rule    QuotaRule
	Pattern *regexp.Regexp
}

func CompileQuotaRules(rules []QuotaRule) ([]CompiledQuotaRule, error) {
	if len(rules) > 32 {
		return nil, Invalid("quota_rules", "too_many")
	}
	out := make([]CompiledQuotaRule, 0, len(rules))
	seen := map[string]bool{}
	for _, r := range rules {
		if (r.Name != "" && !ValidName(r.Name, 80)) || !ValidID(r.ID) || seen[r.ID] || (r.Message != "" && len(r.Message) < 12) || len(r.Message) > 256 || strings.TrimSpace(r.Message) != r.Message || len(r.Codes) > 8 || len(r.Statuses) > 8 {
			return nil, Invalid("quota_rules", "invalid")
		}
		// An explicitly configured business code can be the quota evidence.
		// HTTP status alone must never authorize automatic Key disablement.
		if r.Message == "" && len(r.Codes) == 0 {
			return nil, Invalid("quota_rules", "missing_evidence")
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
		if (!r.Regex || r.Message == "") && r.PositiveCapture != "" {
			return nil, Invalid("quota_rules", "invalid_capture")
		}
		if r.Regex && r.Message != "" {
			// Anchored, bounded RE2 with a meaningful literal prefix. Disallow broad
			// catch-alls such as quota/balance or .* and all executable expressions.
			if !strings.HasPrefix(r.Message, "^") {
				return nil, Invalid("quota_rules", "unanchored_regex")
			}
			expression := r.Message
			if r.IgnoreCase {
				expression = "(?i)" + expression
			}
			tree, parseErr := syntax.Parse(expression, syntax.Perl)
			if parseErr != nil || regexCost(tree) > 256 {
				return nil, Invalid("quota_rules", "complex_regex")
			}
			pattern, err := regexp.Compile(expression)
			if err != nil {
				return nil, Invalid("quota_rules", "invalid_regex")
			}
			if mandatoryLiteralBytes(tree) < 12 {
				return nil, Invalid("quota_rules", "broad_regex")
			}
			if r.PositiveCapture != "" && pattern.SubexpIndex(r.PositiveCapture) < 1 {
				return nil, Invalid("quota_rules", "invalid_capture")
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

// A literal must occur on every matching path, not merely in an optional branch.
func mandatoryLiteralBytes(r *syntax.Regexp) int {
	switch r.Op {
	case syntax.OpLiteral:
		return len(string(r.Rune))
	case syntax.OpCapture, syntax.OpPlus:
		return mandatoryLiteralBytes(r.Sub[0])
	case syntax.OpRepeat:
		if r.Min > 0 {
			return mandatoryLiteralBytes(r.Sub[0])
		}
	case syntax.OpConcat:
		n := 0
		for _, sub := range r.Sub {
			if v := mandatoryLiteralBytes(sub); v > n {
				n = v
			}
		}
		return n
	case syntax.OpAlternate:
		n := 256
		for _, sub := range r.Sub {
			if v := mandatoryLiteralBytes(sub); v < n {
				n = v
			}
		}
		return n
	}
	return 0
}

func (c CompiledQuotaRule) MatchesMessage(message string) bool {
	// Codes/statuses have already been checked by the adapter. Empty messages
	// only skip this condition for a valid code-constrained rule.
	if c.Rule.Message == "" {
		return len(c.Rule.Codes) > 0 && c.Rule.PositiveCapture == ""
	}
	if c.Rule.IgnoreCase {
		message = strings.ToLower(message)
	}
	if c.Pattern == nil {
		expected := c.Rule.Message
		if c.Rule.IgnoreCase {
			expected = strings.ToLower(expected)
		}
		return message == expected
	}
	if c.Rule.PositiveCapture == "" {
		return c.Pattern.MatchString(message)
	}
	values := c.Pattern.FindStringSubmatch(message)
	if len(values) == 0 {
		return false
	}
	n, err := strconv.ParseInt(values[c.Pattern.SubexpIndex(c.Rule.PositiveCapture)], 10, 64)
	return err == nil && n > 0
}
