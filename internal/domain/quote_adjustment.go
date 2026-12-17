package domain

import (
	"math/big"
	"strings"
)

// Nil retains legacy multiplication. Additions apply to each available source
// amount before weighting; absent amounts stay absent. [] fields means all.
type QuoteAdjustment struct {
	Mode   string   `json:"mode"`
	Amount string   `json:"amount,omitempty"`
	Fields []string `json:"fields,omitempty"`
}

var QuoteAmountFields = []string{"input", "output", "cache_read", "cache_write", "audio_input", "audio_output", "cache_write_1h", "cache_write_12h", "per_request"}

func (a *QuoteAdjustment) Validate() error {
	if a == nil {
		return nil
	}
	if a.Mode != "multiply" && a.Mode != "add" {
		return Invalid("quote_adjustment", "invalid_mode")
	}
	if a.Mode == "multiply" {
		if a.Amount != "" || len(a.Fields) > 0 {
			return Invalid("quote_adjustment", "unexpected_fields")
		}
		return nil
	}
	if _, e := a.delta(); e != nil {
		return e
	}
	seen := map[string]bool{}
	for _, f := range a.Fields {
		ok := false
		for _, allowed := range QuoteAmountFields {
			if f == allowed {
				ok = true
				break
			}
		}
		if !ok || seen[f] {
			return Invalid("quote_adjustment", "invalid_fields")
		}
		seen[f] = true
	}
	return nil
}
func (a *QuoteAdjustment) delta() (*big.Rat, error) {
	value := a.Amount
	negative := strings.HasPrefix(value, "-")
	if strings.HasPrefix(value, "+") || negative {
		value = value[1:]
	}
	amount, e := ParseMoney(value)
	if e != nil {
		return nil, Invalid("quote_adjustment", "invalid_amount")
	}
	v := MoneyRat(amount)
	if negative {
		v.Neg(v)
	}
	return v, nil
}
func AdjustQuoteAmount(value Money, factor Money, a *QuoteAdjustment, field string) (*big.Rat, error) {
	if e := a.Validate(); e != nil {
		return nil, e
	}
	result := MoneyRat(value)
	if a == nil || a.Mode == "multiply" {
		result.Mul(result, MoneyRat(factor))
	} else {
		selected := len(a.Fields) == 0
		for _, f := range a.Fields {
			if f == field {
				selected = true
			}
		}
		if selected {
			delta, _ := a.delta()
			result.Add(result, delta)
		}
	}
	if result.Sign() < 0 {
		return nil, Invalid("quote_adjustment", "negative_result")
	}
	// Reject a source overflow even if its later weighted contribution is small.
	if result.Cmp(MoneyRat(Money(9223372036854775807))) > 0 {
		return nil, Invalid("quote_adjustment", "overflow")
	}
	return result, nil
}
