package adapter

import (
	"math"
	"math/big"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"text/scanner"

	"github.com/halfisnine/prism-gate/internal/domain"
)

var tierCondition = regexp.MustCompile(`^\s*(len|p)\s*(<=|<|>=|>)\s*([0-9]+)\s*$`)

type expressionTier struct {
	low, high int64
	prices    expressionPrices
}

type expressionSchedule struct {
	basis string
	tiers []expressionTier
}

// splitTierConditional only recognizes delimiters. Leaf arithmetic is still
// parsed by the existing bounded whitelist; no source expression is executed.
func splitTierConditional(raw string) (condition, yes, no string, ok bool) {
	var s scanner.Scanner
	s.Init(strings.NewReader(raw))
	s.Mode = scanner.ScanIdents | scanner.ScanInts | scanner.ScanFloats | scanner.ScanStrings
	bad := false
	s.Error = func(*scanner.Scanner, string) { bad = true }
	depth, nested, question, colon, count := 0, 0, -1, -1, 0
	for token := s.Scan(); token != scanner.EOF; token = s.Scan() {
		count++
		if count > 1024 {
			return
		}
		switch token {
		case '(':
			depth++
			if depth > 16 {
				return
			}
		case ')':
			depth--
			if depth < 0 {
				return
			}
		case '?':
			if depth == 0 {
				if question < 0 {
					question = s.Position.Offset
				} else {
					nested++
				}
			}
		case ':':
			if depth == 0 && question >= 0 {
				if nested > 0 {
					nested--
				} else if colon < 0 {
					colon = s.Position.Offset
				}
			}
		}
	}
	if bad || depth != 0 || question < 0 || colon < 0 {
		return
	}
	return raw[:question], raw[question+1 : colon], raw[colon+1:], true
}

func parseTieredPricingExpression(raw string) (expressionSchedule, error) {
	out := expressionSchedule{}
	if len(raw) == 0 || len(raw) > 8192 {
		return out, errPricingExpression
	}
	var walk func(string, int64, int64, int) error
	walk = func(text string, low, high int64, depth int) error {
		if depth > 16 || len(out.tiers) >= domain.MaxPriceTiers {
			return errPricingExpression
		}
		if leaf, err := parsePricingExpression(strings.TrimSpace(text)); err == nil {
			if leaf.billing != domain.TokenBilling {
				return errPricingExpression
			}
			out.tiers = append(out.tiers, expressionTier{low, high, leaf})
			return nil
		}
		condition, yes, no, ok := splitTierConditional(text)
		if !ok {
			return errPricingExpression
		}
		m := tierCondition.FindStringSubmatch(condition)
		if m == nil {
			return errPricingExpression
		}
		basis := "context_length"
		if m[1] == "p" {
			basis = "input_tokens"
		}
		if out.basis != "" && out.basis != basis {
			return errPricingExpression
		}
		out.basis = basis
		n, err := strconv.ParseInt(m[3], 10, 64)
		if err != nil || n > domain.MaxTierTokens {
			return errPricingExpression
		}
		less := m[2] == "<" || m[2] == "<="
		if m[2] == "<" || m[2] == ">=" {
			n--
		}
		if n < low || n >= high {
			return errPricingExpression
		}
		if !less {
			yes, no = no, yes
		}
		if err = walk(yes, low, n, depth+1); err != nil {
			return err
		}
		return walk(no, n+1, high, depth+1)
	}
	if err := walk(raw, 0, math.MaxInt64, 0); err != nil || out.basis == "" || len(out.tiers) < 2 {
		return expressionSchedule{}, errPricingExpression
	}
	sort.Slice(out.tiers, func(i, j int) bool { return out.tiers[i].low < out.tiers[j].low })
	return out, nil
}

func convertTierExpression(schedule expressionSchedule, source domain.PricingSource, ratio *big.Rat) (actual, page *domain.TieredQuote, err error) {
	actual = &domain.TieredQuote{Basis: schedule.basis}
	page = &domain.TieredQuote{Basis: schedule.basis}
	factor := new(big.Rat).Mul(ratio, domain.MoneyRat(source.DisplayMultiplier))
	for _, tier := range schedule.tiers {
		a, b := domain.QuoteTier{}, domain.QuoteTier{}
		a.CacheWriteMode, b.CacheWriteMode = "duration", "duration"
		if tier.high != math.MaxInt64 {
			n := tier.high
			a.UpTo, b.UpTo = &n, &n
		}
		ad := []**domain.Money{&a.Input, &a.Output, &a.CacheRead, &a.CacheWrite, &a.AudioInput, &a.AudioOutput, &a.CacheWrite1h, &a.CacheWrite12h}
		bd := []**domain.Money{&b.Input, &b.Output, &b.CacheRead, &b.CacheWrite, &b.AudioInput, &b.AudioOutput, &b.CacheWrite1h, &b.CacheWrite12h}
		for i, key := range []string{"input", "output", "cache_read", "cache_write", "audio_input", "audio_output", "cache_write_1h", "cache_write_12h"} {
			if v, ok := tier.prices.values[key]; ok {
				v = new(big.Rat).Mul(v, factor)
				pv, e := checkedPlazaMoney(v)
				if e != nil {
					return nil, nil, e
				}
				av, e := checkedPlazaMoney(new(big.Rat).Quo(v, domain.MoneyRat(source.UnitsPerCNY)))
				if e != nil {
					return nil, nil, e
				}
				*ad[i], *bd[i] = &av, &pv
			}
		}
		actual.Tiers = append(actual.Tiers, a)
		page.Tiers = append(page.Tiers, b)
	}
	return actual, page, actual.Validate(false)
}
