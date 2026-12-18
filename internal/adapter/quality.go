package adapter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/halfisnine/prism-gate/internal/domain"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const MaxQualityBytes = 2 << 20

func (c *ToolClient) FetchQuality(ctx context.Context, src domain.QualitySource, h map[string]string, hours int, model string) ([]byte, error) {
	if e := src.Validate(); e != nil {
		return nil, e
	}
	if !domain.ValidQualityHours(hours) {
		return nil, errors.New("质量查询范围无效")
	}
	if e := domain.ValidatePricingHeaders(h); e != nil {
		return nil, e
	}
	u, _ := url.Parse(src.URL)
	if model != "" {
		u.Path = strings.TrimSuffix(u.Path, "/summary")
	}
	q := u.Query()
	q.Set("hours", strconv.Itoa(hours))
	if model != "" {
		q.Set("model", model)
	}
	u.RawQuery = q.Encode()
	req, _ := http.NewRequestWithContext(ctx, "GET", u.String(), nil)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", domain.BrowserUserAgent)
	for k, v := range h {
		req.Header.Set(k, v)
	}
	resp, e := c.client.Do(req)
	if e != nil {
		return nil, errors.New("质量请求未完成，请检查地址、网络或认证")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("质量接口返回 HTTP %d，请检查来源地址或认证", resp.StatusCode)
	}
	raw, e := io.ReadAll(io.LimitReader(resp.Body, MaxQualityBytes+1))
	if e != nil || len(raw) > MaxQualityBytes {
		return nil, errors.New("质量响应读取失败或超过2MiB")
	}
	return raw, nil
}
func validMetrics(m domain.QualityMetrics) bool {
	for _, v := range []*float64{m.SuccessRate, m.AvgLatencyMS, m.AvgTPS, m.AvgTTFTMS} {
		if v != nil && (math.IsNaN(*v) || math.IsInf(*v, 0) || *v < 0 || *v > 1e12) {
			return false
		}
	}
	return m.SuccessRate == nil || *m.SuccessRate <= 100
}
func validPoints(p []domain.QualityPoint) bool {
	if len(p) > 10000 {
		return false
	}
	for _, v := range p {
		if v.TS <= 0 || v.TS > 253402300799 || !validMetrics(v.QualityMetrics) {
			return false
		}
	}
	return true
}
func qualityData(raw []byte, dst any) error {
	if len(raw) > MaxQualityBytes {
		return errors.New("质量响应超过2MiB")
	}
	var doc struct {
		Success bool            `json:"success"`
		Data    json.RawMessage `json:"data"`
	}
	if json.Unmarshal(raw, &doc) != nil || !doc.Success || len(doc.Data) == 0 || string(doc.Data) == "null" || json.Unmarshal(doc.Data, dst) != nil {
		return errors.New("质量接口格式无效或未返回成功")
	}
	return nil
}
func ParseQualitySummary(raw []byte, hours int) (domain.QualityResult, error) {
	var out domain.QualityResult
	var d struct {
		Models      []domain.QualityModel            `json:"models"`
		WindowStart *int64                           `json:"window_start"`
		WindowEnd   *int64                           `json:"window_end"`
		Recent      map[string][]domain.QualityPoint `json:"recent_success_series"`
	}
	if e := qualityData(raw, &d); e != nil {
		return out, e
	}
	if !domain.ValidQualityHours(hours) || d.Models == nil || len(d.Models) > 10000 {
		return out, errors.New("质量模型列表或范围无效")
	}
	if (d.WindowStart != nil && (*d.WindowStart <= 0 || *d.WindowStart > 253402300799)) || (d.WindowEnd != nil && (*d.WindowEnd <= 0 || *d.WindowEnd > 253402300799)) || (d.WindowStart != nil && d.WindowEnd != nil && *d.WindowStart > *d.WindowEnd) {
		return out, errors.New("质量时间范围无效")
	}
	seen := map[string]bool{}
	for i := range d.Models {
		m := &d.Models[i]
		if m.ModelName == "" || len(m.ModelName) > 512 || strings.ContainsAny(m.ModelName, "\r\n\x00") || seen[m.ModelName] || !validMetrics(m.QualityMetrics) {
			return out, errors.New("质量模型或指标无效")
		}
		seen[m.ModelName] = true
		if len(m.RecentSuccessSeries) == 0 {
			m.RecentSuccessSeries = d.Recent[m.ModelName]
		}
		if len(m.RecentSuccessRates) > 10000 || !validPoints(m.RecentSuccessSeries) {
			return out, errors.New("最近质量指标无效")
		}
		for _, v := range m.RecentSuccessRates {
			if v != nil && (!validMetrics(domain.QualityMetrics{SuccessRate: v})) {
				return out, errors.New("最近成功率无效")
			}
		}
	}
	return domain.QualityResult{Models: d.Models, Hours: hours, FetchedAt: time.Now().UTC().Format(time.RFC3339), WindowStart: d.WindowStart, WindowEnd: d.WindowEnd}, nil
}
func ParseQualityDetail(raw []byte, model string, hours int) (domain.QualityDetail, error) {
	var out domain.QualityDetail
	if e := qualityData(raw, &out); e != nil {
		return out, e
	}
	if out.ModelName != model || len(out.Groups) > 200 || !validPoints(out.Series) || (out.Summary != nil && !validMetrics(*out.Summary)) {
		return out, errors.New("质量明细模型或指标无效")
	}
	seen := map[string]bool{}
	for _, g := range out.Groups {
		if g.Group == "" || len(g.Group) > 256 || seen[g.Group] || !validMetrics(g.QualityMetrics) || !validPoints(g.Series) {
			return out, errors.New("质量分组指标无效")
		}
		seen[g.Group] = true
	}
	if out.Groups == nil {
		out.Groups = []domain.QualityGroup{}
	}
	out.Hours = hours
	out.FetchedAt = time.Now().UTC().Format(time.RFC3339)
	return out, nil
}
