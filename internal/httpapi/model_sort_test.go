package httpapi

import (
	"net/url"
	"reflect"
	"testing"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func TestModelNameSortBeforePaginationAndReadOnly(t *testing.T) {
	f := entitySetup(t)
	channel := f.channel()
	names := []string{"z-model", "gpt-4", "GPT-4", "gemini-3", "中文模型"}
	for _, name := range names {
		f.model(channel, name)
	}
	before := f.draft()
	readAll := func(order, query string) []string {
		t.Helper()
		params := url.Values{"limit": {"2"}, "channel_id": {channel}, "query": {query}}
		if order != "" {
			params.Set("sort", order)
		}
		var result []string
		for {
			var page domain.ModelPage
			f.call("GET", "models?"+params.Encode(), nil, 200, &page)
			for _, row := range page.Items {
				result = append(result, row.PublicName)
			}
			if page.NextCursor == nil {
				if page.Total != len(result) {
					t.Fatal("incomplete sorted pagination", page.Total, result)
				}
				return result
			}
			params.Set("cursor", *page.NextCursor)
		}
	}
	ascending := []string{"gemini-3", "GPT-4", "gpt-4", "z-model", "中文模型"}
	descending := []string{"中文模型", "z-model", "gpt-4", "GPT-4", "gemini-3"}
	for _, test := range []struct {
		order, query string
		want         []string
	}{
		{"", "", names},
		{"name_asc", "", ascending},
		{"name_desc", "", descending},
		{"name_asc", "gpt", []string{"GPT-4", "gpt-4"}},
		{"name_desc", "gpt", []string{"gpt-4", "GPT-4"}},
		{"", "", names},
	} {
		if got := readAll(test.order, test.query); !reflect.DeepEqual(got, test.want) {
			t.Fatal(test.order, test.query, got, test.want)
		}
	}
	var page domain.ModelPage
	f.call("GET", "models?sort=name_asc&channel_id=missing-channel", nil, 200, &page)
	if page.Total != 0 || len(page.Items) != 0 {
		t.Fatal("channel filter escaped sorting", page)
	}
	for _, query := range []string{"sort=invalid", "sort=name_asc&sort=name_desc"} {
		f.call("GET", "models?"+query, nil, 400, nil)
	}
	if after := f.draft(); !reflect.DeepEqual(before, after) {
		t.Fatal("read-only sorting changed configuration")
	}
	f.call("GET", "models?sort=name_asc&limit=2", nil, 200, &page)
	cursor := *page.NextCursor
	f.model(channel, "new-model")
	f.call("GET", "models?sort=name_asc&cursor="+cursor, nil, 409, nil)
}
