package main

import "reflect"

func routingType(t reflect.Type) bool {
	return t.PkgPath() == "github.com/halfisnine/prism-gate/internal/domain" && (t.Name() == "RoutingPolicy" || t.Name() == "RoutingLimit" || t.Name() == "RoutingTriggers")
}
func routingLimitSchema() any {
	return map[string]any{"oneOf": []any{
		map[string]any{"type": "object", "additionalProperties": false, "required": []string{"mode", "max"}, "properties": map[string]any{"mode": map[string]any{"const": "limited"}, "max": map[string]any{"type": "integer", "minimum": 1, "maximum": 100000}}},
		map[string]any{"type": "object", "additionalProperties": false, "required": []string{"mode"}, "properties": map[string]any{"mode": map[string]any{"const": "all"}}},
	}}
}
func (g *generator) routingPolicySchema(t reflect.Type) any {
	base := g.underlying(t).(map[string]any)
	props := base["properties"].(map[string]any)
	props["mode"] = map[string]any{"const": "failover"}
	props["total_seconds"] = map[string]any{"type": "integer", "minimum": 1, "description": "Bounded by max_request_duration_seconds from server capabilities."}
	props["max_channels"] = map[string]any{"allOf": []any{g.schema(t.Field(1).Type), map[string]any{"properties": map[string]any{"max": map[string]any{"maximum": 200}}}}}
	base["required"] = []string{"mode", "max_channels", "max_keys_per_channel", "max_calls", "total_seconds", "triggers"}
	return map[string]any{"oneOf": []any{
		map[string]any{"type": "object", "additionalProperties": false, "required": []string{"mode"}, "properties": map[string]any{"mode": map[string]any{"const": "legacy"}}}, base,
	}}
}
