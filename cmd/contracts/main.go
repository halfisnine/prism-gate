// Command contracts generates JSON Schema and TypeScript from the Go DTOs.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/halfisnine/prism-gate/internal/domain"
	"github.com/halfisnine/prism-gate/internal/finalerror"
)

type generator struct {
	definitions map[string]any
	types       map[string]reflect.Type
}

var moneyType = reflect.TypeOf(domain.Money(0))
var timeType = reflect.TypeOf(time.Time{})
var enums = map[reflect.Type][]any{
	reflect.TypeOf(domain.Protocol("")):        {domain.Chat, domain.Responses, domain.Messages, domain.Gemini},
	reflect.TypeOf(domain.Adapter("")):         {domain.NewAPI, domain.Sub2API, domain.Compatible},
	reflect.TypeOf(domain.RoutingStrategy("")): {domain.RoundRobin, domain.Weighted, domain.Priority},
	reflect.TypeOf(domain.AttemptMode("")):     {domain.Limited, domain.All},
	reflect.TypeOf(domain.BillingType("")):     {domain.TokenBilling, domain.RequestBilling},
	reflect.TypeOf(domain.AuditAction("")):     {domain.AuditAdminLogin, domain.AuditDiscard, domain.AuditPublish, domain.AuditEnable, domain.AuditDisable, domain.AuditKeyProtection, domain.AuditImport, domain.AuditRebind, domain.AuditChannelCreate, domain.AuditChannelUpdate, domain.AuditChannelDelete, domain.AuditKeyRetire, domain.AuditKeyUpdate, domain.AuditSettings, domain.AuditModel, domain.AuditPrice, domain.AuditRollback, domain.AuditMaintenance, domain.AuditRotate, domain.AuditCollect},
}

func (g *generator) schema(t reflect.Type) any {
	if t.Kind() == reflect.Pointer {
		if routingType(t.Elem()) {
			return g.schema(t.Elem())
		}
		return map[string]any{"anyOf": []any{g.schema(t.Elem()), map[string]any{"type": "null"}}}
	}
	if t == timeType {
		return map[string]any{"type": "string", "format": "date-time"}
	}
	if t.Name() != "" && t.PkgPath() != "" {
		name := t.Name()
		if _, ok := g.definitions[name]; !ok {
			g.definitions[name] = nil
			g.types[name] = t
			var schema any
			switch {
			case t == moneyType:
				schema = map[string]any{"type": "string", "pattern": domain.MoneyJSONPattern(), "maxLength": 20, "description": "Decimal units in billionths; maximum 9223372036.854775807. Reject excess precision; arithmetic rounds half up. JSON numbers are forbidden."}
			case enums[t] != nil:
				schema = map[string]any{"type": "string", "enum": enums[t]}
			case t.Name() == "DraftRevision" || t.Name() == "StateRevision" || t.Name() == "VersionID":
				schema = map[string]any{"type": "integer", "minimum": 1, "maximum": domain.MaxRevision}
			case t.Name() == "RoutingPolicy":
				schema = g.routingPolicySchema(t)
			case t.Name() == "RoutingLimit":
				schema = routingLimitSchema()
			default:
				schema = g.underlying(t)
			}
			g.definitions[name] = schema
		}
		return map[string]any{"$ref": "#/$defs/" + name}
	}
	return g.underlying(t)
}
func (g *generator) underlying(t reflect.Type) any {
	switch t.Kind() {
	case reflect.Interface:
		return map[string]any{}
	case reflect.String:
		return map[string]any{"type": "string"}
	case reflect.Bool:
		return map[string]any{"type": "boolean"}
	case reflect.Int, reflect.Int64, reflect.Uint64:
		return map[string]any{"type": "integer"}
	case reflect.Float64:
		return map[string]any{"type": "number"}
	case reflect.Slice:
		return map[string]any{"type": "array", "items": g.schema(t.Elem())}
	case reflect.Map:
		return map[string]any{"type": "object", "additionalProperties": g.schema(t.Elem())}
	case reflect.Struct:
		props := map[string]any{}
		required := []string{}
		g.fields(t, func(f reflect.StructField, name string, optional bool) {
			props[name] = g.schema(f.Type)
			if name == "legacy_association_id" {
				props[name] = map[string]any{"type": "string", "readOnly": true, "description": "Server-derived association identity for legacy single-channel models; absent for canonical channel_bindings. Not accepted in ModelWrite."}
			}
			if name == "model_discovery_cache_minutes" {
				props[name] = map[string]any{"anyOf": []any{map[string]any{"type": "integer", "minimum": 1, "maximum": 1440}, map[string]any{"type": "null"}}, "default": 20, "description": "Browser-session channel model discovery cache lifetime in minutes. Omitted/null uses 20."}
			}
			if name == "request_log_retention_days" {
				props[name] = map[string]any{"anyOf": []any{map[string]any{"type": "integer", "minimum": 1, "maximum": domain.MaxRequestLogRetentionDays}, map[string]any{"type": "null"}}, "default": domain.DefaultRequestLogRetentionDays, "description": "Request logs, failure snapshots and persistent diagnostics retention in days. Omitted/null in stored config uses 7; settings PATCH omission/null preserves current value. Active policy applies dynamically to reads and bounded cleanup; deleted records cannot be restored by extending it."}
			}
			if name == "target_failover_statuses" {
				props[name] = map[string]any{"anyOf": []any{map[string]any{"type": "array", "maxItems": 200, "items": map[string]any{"type": "integer", "minimum": 400, "maximum": 599}}, map[string]any{"type": "null"}}, "description": "Omitted/null uses 429,500,502,503,504; [] disables HTTP target switching. Duplicate statuses are normalized."}
			}
			if name == "channel_strategy" || name == "routing_strategy" && t.Name() != "ModelChannel" {
				props[name] = map[string]any{"type": "string", "enum": []string{"round_robin", "weighted"}}
			}

			if !optional {
				required = append(required, name)
			}
		})
		return map[string]any{"type": "object", "additionalProperties": false, "properties": props, "required": required}
	default:
		panic("unsupported contract type " + t.String())
	}
}
func (g *generator) fields(t reflect.Type, emit func(reflect.StructField, string, bool)) {
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if f.Anonymous {
			g.fields(f.Type, emit)
			continue
		}
		tag := strings.Split(f.Tag.Get("json"), ",")
		if tag[0] == "" || tag[0] == "-" {
			continue
		}
		emit(f, tag[0], len(tag) > 1 && (tag[1] == "omitempty" || tag[1] == "omitzero"))
	}
}
func (g *generator) ts(t reflect.Type) string {
	if t.Kind() == reflect.Pointer {
		if routingType(t.Elem()) {
			return g.ts(t.Elem())
		}
		return g.ts(t.Elem()) + " | null"
	}
	if t == timeType {
		return "string"
	}
	if t.Name() != "" && t.PkgPath() != "" {
		return t.Name()
	}
	return g.tsUnderlying(t)
}
func (g *generator) tsUnderlying(t reflect.Type) string {
	switch t.Kind() {
	case reflect.Interface:
		return "unknown"
	case reflect.String:
		return "string"
	case reflect.Bool:
		return "boolean"
	case reflect.Int, reflect.Int64, reflect.Uint64, reflect.Float64:
		return "number"
	case reflect.Slice:
		return "Array<" + g.ts(t.Elem()) + ">"
	case reflect.Map:
		return "Record<string, " + g.ts(t.Elem()) + ">"
	case reflect.Struct:
		var b strings.Builder
		b.WriteString("{\n")
		g.fields(t, func(f reflect.StructField, name string, optional bool) {
			suffix := ""
			if optional {
				suffix = "?"
			}
			fmt.Fprintf(&b, "  %s%s: %s;\n", name, suffix, g.ts(f.Type))
		})
		b.WriteString("}")
		return b.String()
	default:
		panic("unsupported TypeScript type")
	}
}
func generated() map[string][]byte {
	g := &generator{definitions: map[string]any{}, types: map[string]reflect.Type{}}
	for _, v := range []any{domain.KeyProtectionWrite{}, domain.DiagnosticPreviewResult{}, domain.Diagnostic{}, domain.QualitySourceWrite{}, domain.QualityFetchRequest{}, domain.QualityDetailTestRequest{}, domain.QualitySnapshot{}, domain.QualityDetail{}, domain.MappingBatchRequest{}, domain.MappingBatchResult{}, domain.FormalBatchRequest{}, domain.PricingExportWrite{}, domain.FormalQuote{}, domain.PricingSourceWrite{}, domain.PricingHeadersView{}, domain.PricingFetchRequest{}, domain.PricingResult{}, domain.ReferenceWrite{}, domain.ReferenceResult{}, domain.QuotaDefaultsRequest{}, domain.QuotaPreviewRequest{}, domain.QuotaPreviewResult{}, domain.OperationsStatus{}, domain.ResourceCollection{}, domain.VersionLifetime{}, domain.IPReservation{}, domain.DiscoveryRequest{}, domain.DiscoveryResult{}, domain.ModelProbeConfig{}, domain.ModelProbeRequest{}, domain.ProbeRequest{}, domain.ProbeResult{}, domain.LogPage{}, domain.LogDetail{}, domain.FailureSnapshot{}, domain.LogOverview{}, finalerror.Error{}, finalerror.Result{}, finalerror.PreviewRequest{}, domain.Draft{}, domain.ReleasePage{}, domain.AuditPage{}, domain.SettingsPatch{}, domain.PriceChange{}, domain.ModelWrite{}, domain.ModelPage{}, domain.PricesWrite{}, domain.BatchPriceRequest{}, domain.BatchPriceResult{}, domain.IPInput{}, domain.KeyState{}, domain.StateWrite{}, domain.StateResults{}, domain.PublishRequest{}, domain.DiscardRequest{}, domain.PublicationResult{}, domain.DraftDifference{}, domain.ChannelWrite{}, domain.ChannelPage{}, domain.RevisionRequest{}, domain.BatchDeleteRequest{}, domain.BatchRenameRequest{}, domain.KeyImport{}, domain.ImportResult{}, domain.KeyEdit{}, domain.KeyReplace{}, domain.RetirementResult{}, domain.ReplacementResult{}, domain.KeyPage{}, domain.ValidationError{}} {
		g.schema(reflect.TypeOf(v))
	}
	schema, _ := json.MarshalIndent(map[string]any{"$schema": "https://json-schema.org/draft/2020-12/schema", "$defs": g.definitions}, "", "  ")
	var b strings.Builder
	b.WriteString("// Generated by go run ./cmd/contracts. Do not edit.\n")
	names := []string{}
	for name := range g.types {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		t := g.types[name]
		var body string
		switch {
		case t == moneyType:
			body = "string"
		case enums[t] != nil:
			parts := []string{}
			for _, v := range enums[t] {
				raw, _ := json.Marshal(v)
				parts = append(parts, string(raw))
			}
			body = strings.Join(parts, " | ")
		default:
			body = g.tsUnderlying(t)
		}
		fmt.Fprintf(&b, "export type %s = %s;\n", name, body)
	}
	return map[string][]byte{"docs/business.schema.json": append(schema, '\n'), "web/src/contracts.ts": []byte(b.String())}
}
func main() {
	check := flag.Bool("check", false, "verify generated files without writing")
	flag.Parse()
	for path, data := range generated() {
		if *check {
			existing, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(existing, data) {
				fmt.Fprintln(os.Stderr, "stale contract:", path)
				os.Exit(1)
			}
		} else if err := os.WriteFile(path, data, 0644); err != nil {
			panic(err)
		}
	}
}
