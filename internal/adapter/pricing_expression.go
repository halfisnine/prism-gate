package adapter

import (
	"encoding/json"
	"errors"
	"math/big"
	"strings"
	"text/scanner"

	"github.com/halfisnine/prism-gate/internal/domain"
)

// This is a bounded recognizer for constant prices, not an expression engine.
// Unknown syntax must never fall back to stale legacy prices on the same row.
var errPricingExpression = errors.New("计费表达式含阶梯、条件、额外维度或不同缓存写价格，无法折算为固定报价，请手动定价")

type expressionPrices struct {
	billing domain.BillingType
	values  map[string]*big.Rat
}
type priceLinear struct {
	constant *big.Rat
	terms    map[string]*big.Rat
	scaled   bool
}
type priceParser struct {
	scanner scanner.Scanner
	token   rune
	text    string
	count   int
	depth   int
	err     bool
}

func (p *priceParser) next() {
	p.count++
	if p.count > 512 {
		p.err, p.token = true, scanner.EOF
		return
	}
	p.token = p.scanner.Scan()
	p.text = p.scanner.TokenText()
}
func (p *priceParser) take(token rune) bool {
	if p.token != token || p.err {
		p.err = true
		return false
	}
	p.next()
	return true
}
func scalarPrice(v *big.Rat) priceLinear {
	return priceLinear{constant: v, terms: map[string]*big.Rat{}}
}
func (p *priceParser) atom() priceLinear {
	p.depth++
	defer func() { p.depth-- }()
	if p.depth > 16 || p.err {
		p.err = true
		return scalarPrice(new(big.Rat))
	}
	if p.token == '(' {
		p.next()
		v := p.sum()
		p.take(')')
		return v
	}
	if p.token == scanner.Int || p.token == scanner.Float {
		integer := p.token == scanner.Int
		v, err := pricingNumber(json.RawMessage(p.text))
		p.next()
		if err == nil {
			if integer && !v.Num().IsInt64() {
				p.err = true
			}
			return scalarPrice(v)
		}
	} else if p.token == scanner.Ident {
		name := p.text
		p.next()
		switch name {
		case "p", "c", "cr", "cc", "cc1h", "cc12h", "ai", "ao":
			return priceLinear{constant: new(big.Rat), terms: map[string]*big.Rat{name: big.NewRat(1, 1)}}
		}
	}
	p.err = true
	return scalarPrice(new(big.Rat))
}
func (p *priceParser) product() priceLinear {
	v := p.atom()
	for p.token == '*' && !p.err {
		p.next()
		w := p.atom()
		// expr evaluates integer-only arithmetic with machine-sized integers.
		// Do not fold constant subexpressions into a different, exact amount.
		if len(v.terms) == 0 && len(w.terms) == 0 {
			p.err = true
			break
		}
		if len(v.terms) != 0 && len(w.terms) != 0 {
			p.err = true
			break
		}
		if len(w.terms) != 0 {
			v, w = w, v
		}
		// A second scaling could overflow expr's floating-point intermediate
		// even if later factors bring the exact rational back into range.
		if v.scaled {
			p.err = true
			break
		}
		v.scaled = true
		v.constant.Mul(v.constant, w.constant)
		for _, coefficient := range v.terms {
			coefficient.Mul(coefficient, w.constant)
		}
		p.bound(v)
	}
	return v
}
func (p *priceParser) sum() priceLinear {
	v := p.product()
	for p.token == '+' && !p.err {
		p.next()
		w := p.product()
		if len(v.terms) == 0 && len(w.terms) == 0 {
			p.err = true
			break
		}
		v.scaled = v.scaled || w.scaled
		v.constant.Add(v.constant, w.constant)
		for name, coefficient := range w.terms {
			if previous, ok := v.terms[name]; ok {
				previous.Add(previous, coefficient)
			} else {
				v.terms[name] = coefficient
			}
		}
		p.bound(v)
	}
	return v
}
func (p *priceParser) bound(v priceLinear) {
	for _, n := range append([]*big.Rat{v.constant}, mapPriceValues(v.terms)...) {
		if n.Num().BitLen() > 4096 || n.Denom().BitLen() > 4096 {
			p.err = true
		}
	}
}
func mapPriceValues(m map[string]*big.Rat) []*big.Rat {
	values := make([]*big.Rat, 0, len(m))
	for _, n := range m {
		values = append(values, n)
	}
	return values
}

func parsePricingExpression(expr string) (expressionPrices, error) {
	if len(expr) == 0 || len(expr) > 8192 {
		return expressionPrices{}, errPricingExpression
	}
	p := &priceParser{}
	p.scanner.Init(strings.NewReader(expr))
	p.scanner.Mode = scanner.ScanIdents | scanner.ScanInts | scanner.ScanFloats | scanner.ScanStrings
	p.scanner.Error = func(_ *scanner.Scanner, _ string) { p.err = true }
	p.next()
	tier := p.token == scanner.Ident && p.text == "tier"
	if tier {
		p.next()
		p.take('(')
		p.take(scanner.String)
		p.take(',')
	}
	result := expressionPrices{billing: domain.TokenBilling}
	if p.token == scanner.Ident && p.text == "fixed" {
		p.next()
		p.take('(')
		v := p.sum()
		p.take(')')
		if len(v.terms) != 0 {
			p.err = true
		}
		result.billing = domain.RequestBilling
		result.values = map[string]*big.Rat{"per_request": v.constant}
	} else {
		v := p.sum()
		if len(v.terms) == 0 || v.constant.Sign() != 0 {
			p.err = true
		}
		result.values = map[string]*big.Rat{"input": new(big.Rat), "output": new(big.Rat)}
		for variable, field := range map[string]string{"p": "input", "c": "output", "cr": "cache_read", "cc": "cache_write", "ai": "audio_input", "ao": "audio_output"} {
			if coefficient, ok := v.terms[variable]; ok {
				result.values[field] = coefficient
			}
		}
		for _, variable := range []string{"cc1h", "cc12h"} {
			if coefficient, ok := v.terms[variable]; ok {
				standard, exists := v.terms["cc"]
				if !exists || coefficient.Cmp(standard) != 0 {
					p.err = true
				}
			}
		}
	}
	if tier {
		p.take(')')
	}
	if p.err || p.token != scanner.EOF {
		return expressionPrices{}, errPricingExpression
	}
	return result, nil
}
