package domain

import "encoding/json"

func decodeEnum(raw []byte, values ...string) (string, error) {
	var value string
	if json.Unmarshal(raw, &value) != nil || !oneOf(value, values...) {
		return "", ErrInvalidJSON
	}
	return value, nil
}
func (v *Protocol) UnmarshalJSON(raw []byte) error {
	s, e := decodeEnum(raw, string(Chat), string(Responses), string(Messages), string(Gemini))
	if e == nil {
		*v = Protocol(s)
	}
	return e
}
func (v *Adapter) UnmarshalJSON(raw []byte) error {
	s, e := decodeEnum(raw, string(NewAPI), string(Sub2API), string(Compatible))
	if e == nil {
		*v = Adapter(s)
	}
	return e
}
func (v *RoutingStrategy) UnmarshalJSON(raw []byte) error {
	s, e := decodeEnum(raw, string(RoundRobin), string(Weighted), string(Priority))
	if e == nil {
		*v = RoutingStrategy(s)
	}
	return e
}
func (v *AttemptMode) UnmarshalJSON(raw []byte) error {
	s, e := decodeEnum(raw, string(Limited), string(All))
	if e == nil {
		*v = AttemptMode(s)
	}
	return e
}
func (v *BillingType) UnmarshalJSON(raw []byte) error {
	s, e := decodeEnum(raw, string(TokenBilling), string(RequestBilling))
	if e == nil {
		*v = BillingType(s)
	}
	return e
}
