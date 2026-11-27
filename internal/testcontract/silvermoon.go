// Package testcontract contains the fixed silvermoon type2 price parser contract.
// Test-only import: never imported by the runtime. Original selection provenance
// is recorded in silvermoon-source.json. The selected parser body is verbatim.
package testcontract

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
)

type upstreamResult struct {
	Name string
	Data map[string]any
	Err  string
}

var common = struct {
	Unmarshal func([]byte, any) error
	LogText   func(string, ...any) string
}{json.Unmarshal, fmt.Sprintf}
var logger = struct{ LogWarn func(context.Context, string) }{func(context.Context, string) {}}
var billing_setting = struct{ BillingModeTieredExpr, BillingModeField, BillingExprField string }{"tiered_expr", "billing_mode", "billing_expr"}

func valueMap(v any) map[string]any {
	switch m := v.(type) {
	case map[string]any:
		return m
	case map[string]float64:
		r := map[string]any{}
		for k, v := range m {
			r[k] = v
		}
		return r
	case map[string]string:
		r := map[string]any{}
		for k, v := range m {
			r[k] = v
		}
		return r
	}
	return nil
}
func ParseSilvermoonPricing(data []byte) (map[string]any, error) {
	body := struct{ Data json.RawMessage }{data}
	c := struct{ Request *http.Request }{httptestRequest()}
	chItem := struct{ Name string }{"PrismGate"}
	uniqueName := "PrismGate"
	ch := make(chan upstreamResult, 1)
	run := func() {
		var pricingItems []struct {
			ModelName            string   `json:"model_name"`
			QuotaType            int      `json:"quota_type"`
			ModelRatio           *float64 `json:"model_ratio"`
			ModelPrice           *float64 `json:"model_price"`
			CompletionRatio      *float64 `json:"completion_ratio"`
			CacheRatio           *float64 `json:"cache_ratio"`
			CreateCacheRatio     *float64 `json:"create_cache_ratio"`
			ImageRatio           *float64 `json:"image_ratio"`
			AudioRatio           *float64 `json:"audio_ratio"`
			AudioCompletionRatio *float64 `json:"audio_completion_ratio"`
			BillingMode          string   `json:"billing_mode"`
			BillingExpr          string   `json:"billing_expr"`
		}
		if err := common.Unmarshal(body.Data, &pricingItems); err != nil {
			logger.LogWarn(c.Request.Context(), common.LogText("unrecognized data format from %s: %s", chItem.Name, err.Error()))
			ch <- upstreamResult{Name: uniqueName, Err: "failed to parse the upstream response"}
			return
		}

		modelRatioMap := make(map[string]float64)
		completionRatioMap := make(map[string]float64)
		cacheRatioMap := make(map[string]float64)
		createCacheRatioMap := make(map[string]float64)
		imageRatioMap := make(map[string]float64)
		audioRatioMap := make(map[string]float64)
		audioCompletionRatioMap := make(map[string]float64)
		modelPriceMap := make(map[string]float64)
		billingModeMap := make(map[string]string)
		billingExprMap := make(map[string]string)

		for _, item := range pricingItems {
			if item.ModelName == "" {
				continue
			}
			if item.BillingMode == billing_setting.BillingModeTieredExpr {
				billingModeMap[item.ModelName] = billing_setting.BillingModeTieredExpr
				billingExprMap[item.ModelName] = item.BillingExpr
				continue
			}
			if item.QuotaType == 1 {
				if item.ModelPrice != nil {
					modelPriceMap[item.ModelName] = *item.ModelPrice
				}
			} else {
				if item.ModelRatio != nil {
					modelRatioMap[item.ModelName] = *item.ModelRatio
				}
				if item.CompletionRatio != nil {
					completionRatioMap[item.ModelName] = *item.CompletionRatio
				}
			}
			if item.CacheRatio != nil {
				cacheRatioMap[item.ModelName] = *item.CacheRatio
			}
			if item.CreateCacheRatio != nil {
				createCacheRatioMap[item.ModelName] = *item.CreateCacheRatio
			}
			if item.ImageRatio != nil {
				imageRatioMap[item.ModelName] = *item.ImageRatio
			}
			if item.AudioRatio != nil {
				audioRatioMap[item.ModelName] = *item.AudioRatio
			}
			if item.AudioCompletionRatio != nil {
				audioCompletionRatioMap[item.ModelName] = *item.AudioCompletionRatio
			}
		}

		converted := make(map[string]any)

		if len(modelRatioMap) > 0 {
			ratioAny := make(map[string]any, len(modelRatioMap))
			for k, v := range modelRatioMap {
				ratioAny[k] = v
			}
			converted["model_ratio"] = ratioAny
		}

		if len(completionRatioMap) > 0 {
			compAny := make(map[string]any, len(completionRatioMap))
			for k, v := range completionRatioMap {
				compAny[k] = v
			}
			converted["completion_ratio"] = compAny
		}
		if len(cacheRatioMap) > 0 {
			converted["cache_ratio"] = valueMap(cacheRatioMap)
		}
		if len(createCacheRatioMap) > 0 {
			converted["create_cache_ratio"] = valueMap(createCacheRatioMap)
		}
		if len(imageRatioMap) > 0 {
			converted["image_ratio"] = valueMap(imageRatioMap)
		}
		if len(audioRatioMap) > 0 {
			converted["audio_ratio"] = valueMap(audioRatioMap)
		}
		if len(audioCompletionRatioMap) > 0 {
			converted["audio_completion_ratio"] = valueMap(audioCompletionRatioMap)
		}

		if len(modelPriceMap) > 0 {
			priceAny := make(map[string]any, len(modelPriceMap))
			for k, v := range modelPriceMap {
				priceAny[k] = v
			}
			converted["model_price"] = priceAny
		}
		if len(billingModeMap) > 0 {
			converted[billing_setting.BillingModeField] = valueMap(billingModeMap)
		}
		if len(billingExprMap) > 0 {
			converted[billing_setting.BillingExprField] = valueMap(billingExprMap)
		}

		ch <- upstreamResult{Name: uniqueName, Data: converted}
	}
	run()
	result := <-ch
	if result.Err != "" {
		return nil, errors.New(result.Err)
	}
	return result.Data, nil
}
func httptestRequest() *http.Request {
	r, _ := http.NewRequest("GET", "http://contract.invalid", nil)
	return r
}
