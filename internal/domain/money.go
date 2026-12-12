package domain

import (
	"encoding/json"
	"errors"
	"math"
	"math/big"
	"strconv"
	"strings"
)

// Money stores decimal amounts in billionths; the containing DTO defines units. JSON always uses a decimal string, never a float.
// Inputs with more than nine fractional digits are rejected. Arithmetic rounds
// half up to the nearest billionth; overflow is an error, not saturation.
type Money int64

const MoneyScale int64 = 1_000_000_000

var ErrMoney = errors.New("amount must be a non-negative decimal string with at most nine decimal places and fit int64 billionths")

func ParseMoney(value string) (Money, error) {
	if value == "" || len(value) > 20 {
		return 0, ErrMoney
	}
	whole, fraction, dot := strings.Cut(value, ".")
	if whole == "" || (len(whole) > 1 && whole[0] == '0') || (dot && (fraction == "" || len(fraction) > 9)) {
		return 0, ErrMoney
	}
	for _, part := range []string{whole, fraction} {
		for _, c := range part {
			if c < '0' || c > '9' {
				return 0, ErrMoney
			}
		}
	}
	raw := whole + fraction + strings.Repeat("0", 9-len(fraction))
	raw = strings.TrimLeft(raw, "0")
	if raw == "" {
		return 0, nil
	}
	units, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, ErrMoney
	}
	return Money(units), nil
}
func (m Money) String() string {
	whole := int64(m) / MoneyScale
	fraction := int64(m) % MoneyScale
	if fraction == 0 {
		return strconv.FormatInt(whole, 10)
	}
	tail := strconv.FormatInt(fraction+MoneyScale, 10)[1:]
	return strconv.FormatInt(whole, 10) + "." + strings.TrimRight(tail, "0")
}
func (m Money) MarshalJSON() ([]byte, error) {
	if m < 0 {
		return nil, ErrMoney
	}
	return json.Marshal(m.String())
}
func (m *Money) UnmarshalJSON(raw []byte) error {
	var value string
	if len(raw) == 0 || raw[0] != '"' {
		return ErrMoney
	}
	if json.Unmarshal(raw, &value) != nil {
		return ErrMoney
	}
	parsed, err := ParseMoney(value)
	if err != nil {
		return err
	}
	*m = parsed
	return nil
}
func (m Money) Add(other Money) (Money, error) {
	if m < 0 || other < 0 || int64(m) > math.MaxInt64-int64(other) {
		return 0, ErrMoney
	}
	return m + other, nil
}
func (m Money) Multiply(factor Money) (Money, error) {
	if m < 0 || factor < 0 {
		return 0, ErrMoney
	}
	product := new(big.Int).Mul(big.NewInt(int64(m)), big.NewInt(int64(factor)))
	q, r := new(big.Int), new(big.Int)
	q.QuoRem(product, big.NewInt(MoneyScale), r)
	if new(big.Int).Lsh(r, 1).Cmp(big.NewInt(MoneyScale)) >= 0 {
		q.Add(q, big.NewInt(1))
	}
	if !q.IsInt64() {
		return 0, ErrMoney
	}
	return Money(q.Int64()), nil
}
