package domain

import (
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// ChangeSummary describes business changes. Internal identity churn stays in JSON.
func ChangeSummary(before, after BusinessConfig) string {
	parts := []string{}
	for _, c := range SemanticChanges(before, after) {
		text := c.Action + c.Section + "「" + c.Name + "」"
		if c.Action == "修改" {
			text += "：" + strings.Join(c.Fields, "、")
		}
		parts = append(parts, text)
	}
	summary := strings.Join(parts, "；")
	if summary == "" {
		summary = "恢复历史配置"
	}
	if len(summary) > 960 {
		summary = summary[:960]
		for !utf8.ValidString(summary) {
			summary = summary[:len(summary)-1]
		}
		summary += "…"
	}
	return summary
}
func SemanticChanges(before, after BusinessConfig) []ConfigDifference {
	// Normalize legacy single-channel models to the same business shape and map
	// associations/targets by stable identity; reordering must not look like edits.
	normalize := func(c BusinessConfig) BusinessConfig {
		c.Channels = append([]Channel{}, c.Channels...)
		c.Models = append([]Model{}, c.Models...)
		for i := range c.Channels {
			c.Channels[i].RouteIdentityID = ""
		}
		for i := range c.Models {
			m := &c.Models[i]
			m.ChannelBindings = append([]ModelChannel{}, m.Bindings()...)
			m.ChannelID = ""
			m.Routes = nil
			m.RoutingStrategy = ""
			if m.ChannelStrategy == "" {
				m.ChannelStrategy = RoundRobin
			}
			sort.Slice(m.ChannelBindings, func(i, j int) bool { return m.ChannelBindings[i].ID < m.ChannelBindings[j].ID })
			for j := range m.ChannelBindings {
				b := &m.ChannelBindings[j]
				b.Routes = append([]TargetRoute{}, b.Routes...)
				if b.RoutingStrategy != Priority {
					sort.Slice(b.Routes, func(i, j int) bool { return b.Routes[i].ID < b.Routes[j].ID })
				}
			}
		}
		return c
	}
	changes := DifferencesWithValues(normalize(before), normalize(after))
	labels := map[string]string{"quality_source": "渠道质量来源", "hours": "统计范围（小时）", "auth": "来源认证", "name": "名称", "display_name": "显示名称", "public_name": "对外模型名", "base_url": "服务地址", "adapter": "接入方式", "enabled": "启用状态", "protocols": "支持协议", "channel_bindings": "渠道与目标路由", "routing_policy": "故障切换与预算", "input_usd_per_million": "输入报价", "output_usd_per_million": "输出报价", "cache_read_usd_per_million": "缓存读取报价", "cache_write_usd_per_million": "普通缓存写入报价", "cache_write_1h_usd_per_million": "1小时缓存写入报价", "cache_write_12h_usd_per_million": "12小时缓存写入报价", "cache_write_mode": "缓存写定价方式", "audio_input_usd_per_million": "音频输入报价", "audio_output_usd_per_million": "音频输出报价", "request_usd": "按次报价", "billing_type": "计费方式", "free_confirmed": "免费确认", "header_set": "附加请求头", "header_remove": "移除请求头", "ip_rewrite": "IP声明与绑定", "timeouts": "超时", "attempt_policy": "欠费重试", "error_rules": "最终错误消息", "quota_rules": "欠费识别", "quota_mode": "欠费识别方式", "global_quota_rules": "全局欠费识别", "quota_error_response": "欠费最终消息", "settings": "全局策略", "routes": "目标路由", "downstream_name": "目标模型", "channel_id": "渠道", "channel_strategy": "渠道调度", "routing_strategy": "目标调度", "target_failover_statuses": "目标切换状态码", "remove_output_token_limit": "移除输出Token上限", "target_priority": "目标优先级", "weight": "权重", "mode": "模式", "max_channels": "最多渠道数", "max_keys_per_channel": "每渠道最多Key", "max_calls": "最多调用数", "total_seconds": "总时长（秒）", "triggers": "切换条件", "total_seconds_override": "总时长", "total": "请求总时长（秒）", "connect": "连接超时（秒）", "first_byte": "首字节超时（秒）", "usd_per_request": "按次报价"}
	names := map[string]string{}
	for _, c := range before.Channels {
		names[c.ID] = c.Name
	}
	for _, c := range after.Channels {
		names[c.ID] = c.Name
	}
	for _, c := range after.Models {
		names[c.ID] = c.PublicName
	}
	for i := range changes {
		d := &changes[i]
		d.Values = expandBusinessValues(d.Values, labels, names)
		if d.Name == "settings" {
			d.Name = "系统设置"
		}
		for j, f := range d.Fields {
			if label := labels[f]; label != "" {
				d.Fields[j] = label
			}
		}
	}
	return changes
}

// expandBusinessValues turns nested objects into short field/value changes. Array
// members use stable IDs rather than positions, so one route edit stays one edit.
func expandBusinessValues(values []FieldDifference, labels map[string]string, names map[string]string) []FieldDifference {
	out := []FieldDifference{}
	type leaf struct{ label, value string }
	var flatten func(any, string, string, map[string]leaf)
	label := func(k string) string {
		if s := labels[k]; s != "" {
			return s
		}
		return k
	}
	flatten = func(v any, key, path string, dst map[string]leaf) {
		switch x := v.(type) {
		case map[string]any:
			for k, value := range x {
				if k == "id" || k == "association_id" || k == "target_route_id" || k == "route_identity_id" {
					continue
				}
				flatten(value, key+"/"+k, path+" · "+label(k), dst)
			}
		case []any:
			objects := len(x) > 0
			for _, item := range x {
				m, ok := item.(map[string]any)
				if !ok {
					objects = false
					break
				}
				id, _ := m["id"].(string)
				if id == "" {
					id, _ = m["target_route_id"].(string)
					if id == "" {
						id, _ = m["association_id"].(string)
					}
				}
				if id == "" {
					objects = false
					break
				}
			}
			if objects {
				for i, item := range x {
					m := item.(map[string]any)
					id, _ := m["id"].(string)
					if id == "" {
						id, _ = m["target_route_id"].(string)
						if id == "" {
							id, _ = m["association_id"].(string)
						}
					}
					name := id
					for _, f := range []string{"channel_id", "downstream_name", "name"} {
						if s, ok := m[f].(string); ok && s != "" {
							name = s
							if n := names[s]; n != "" {
								name = n
							}
						}
					}
					if key == "routes" || strings.HasSuffix(key, "/routes") {
						dst[key+"/"+id+"/target_priority"] = leaf{path + " · " + name + " · 目标顺序", strconv.Itoa(i + 1)}
					}
					flatten(m, key+"/"+id, path+" · "+name, dst)
				}
			} else {
				raw, _ := json.Marshal(x)
				dst[key] = leaf{path, string(raw)}
			}
		default:
			raw, _ := json.Marshal(v)
			text := string(raw)
			if s, ok := v.(string); ok {
				if name := names[s]; name != "" {
					text = name
				} else {
					text = s
				}
			}
			if b, ok := v.(bool); ok {
				if b {
					text = "是"
				} else {
					text = "否"
				}
			}
			dst[key] = leaf{path, text}
		}
	}
	for _, field := range values {
		if field.BeforeTruncated || field.AfterTruncated {
			field.Field = label(field.Field)
			out = append(out, field)
			continue
		}
		old, new := map[string]leaf{}, map[string]leaf{}
		if field.Before != nil {
			var v any
			if json.Unmarshal([]byte(*field.Before), &v) == nil {
				flatten(v, field.Field, label(field.Field), old)
			}
		}
		if field.After != nil {
			var v any
			if json.Unmarshal([]byte(*field.After), &v) == nil {
				flatten(v, field.Field, label(field.Field), new)
			}
		}
		keys := map[string]bool{}
		for k := range old {
			keys[k] = true
		}
		for k := range new {
			keys[k] = true
		}
		ordered := []string{}
		for k := range keys {
			ordered = append(ordered, k)
		}
		sort.Strings(ordered)
		for _, k := range ordered {
			a, aok := old[k]
			b, bok := new[k]
			if aok && bok && a.value == b.value {
				continue
			}
			d := FieldDifference{Field: b.label}
			if !bok {
				d.Field = a.label
			}
			if aok {
				value := a.value
				d.Before = &value
			}
			if bok {
				value := b.value
				d.After = &value
			}
			out = append(out, d)
			if len(out) >= 64 {
				return out
			}
		}
	}
	return out
}
