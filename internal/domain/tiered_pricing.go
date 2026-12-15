package domain

import "fmt"

const MaxPriceTiers = 32
const MaxTierTokens int64 = 2147483647

// TieredQuote selects a whole-request price, rather than charging only the
// excess tokens at a higher rate. Upper bounds include the boundary token.
type TieredQuote struct {
	Basis string      `json:"basis"`
	Tiers []QuoteTier `json:"tiers"`
}

type QuoteTier struct {
	UpTo *int64 `json:"up_to"`
	QuoteAmounts
	FreeConfirmed bool `json:"free_confirmed"`
}

func (q QuoteAmounts) Empty() bool {
	return q.Input == nil && q.Output == nil && q.CacheRead == nil && q.CacheWrite == nil && q.CacheWrite1h == nil && q.CacheWrite12h == nil && q.AudioInput == nil && q.AudioOutput == nil && q.PerRequest == nil
}

func (q *TieredQuote) Validate(publish bool) error {
	if q == nil {
		return nil
	}
	if q.Basis != "context_length" && q.Basis != "input_tokens" {
		return Invalid("tiered.basis", "invalid")
	}
	if len(q.Tiers) < 2 || len(q.Tiers) > MaxPriceTiers {
		return Invalid("tiered.tiers", "invalid_count")
	}
	previous := int64(-1)
	for i, tier := range q.Tiers {
		field := fmt.Sprintf("tiered.tiers.%d", i)
		if i == len(q.Tiers)-1 {
			if tier.UpTo != nil {
				return Invalid(field+".up_to", "last_tier_must_be_unbounded")
			}
		} else {
			if tier.UpTo == nil || *tier.UpTo <= previous || *tier.UpTo > MaxTierTokens {
				return Invalid(field+".up_to", "invalid_or_unordered_boundary")
			}
			previous = *tier.UpTo
		}
		if tier.PerRequest != nil {
			return Invalid(field, "request_price_not_applicable")
		}
		p := Price{BillingType: TokenBilling, Input: tier.Input, Output: tier.Output, CacheRead: tier.CacheRead, CacheWrite: tier.CacheWrite, CacheWrite1h: tier.CacheWrite1h, CacheWrite12h: tier.CacheWrite12h, CacheWriteMode: tier.CacheWriteMode, AudioInput: tier.AudioInput, AudioOutput: tier.AudioOutput, FreeConfirmed: tier.FreeConfirmed}
		var err error
		if publish {
			err = p.ValidatePublish()
		} else {
			err = p.ValidateDraft()
		}
		if err != nil {
			return Invalid(field, err.Error())
		}
	}
	return nil
}

// At accepts integer usage including zero. A valid quote covers every value.
func (q TieredQuote) At(tokens int64) QuoteAmounts {
	for _, tier := range q.Tiers {
		if tier.UpTo == nil || tokens <= *tier.UpTo {
			return tier.QuoteAmounts
		}
	}
	return QuoteAmounts{}
}
