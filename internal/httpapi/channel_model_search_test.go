package httpapi

import (
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func TestChannelModelSearchBeforePaginationAndWithinBinding(t *testing.T) {
	f := entitySetup(t)
	live := func() domain.Draft { var d domain.Draft; f.call("GET", "live/draft", nil, 200, &d); return d }
	ids := []string{}
	for i, name := range []string{"Alpha", "Beta", "Gamma", "Empty"} {
		in := channelInput()
		in.Name = name
		in.Protocols = []domain.Protocol{domain.Chat}
		if i == 1 {
			in.Adapter = domain.Sub2API
		}
		var d domain.Draft
		f.call("POST", "live/channels", domain.ChannelWrite{DraftRevision: live().Revision, ChannelInput: in}, 200, &d)
		ids = append(ids, d.Config.Channels[len(d.Config.Channels)-1].ID)
	}
	binding := func(channel, name string, enabled bool) domain.ModelChannel {
		routes := []domain.TargetRoute{{DownstreamName: name, Enabled: enabled, Weight: 1}}
		if !enabled {
			routes = append(routes, domain.TargetRoute{DownstreamName: "enabled-backup", Enabled: true, Weight: 1})
		}
		return domain.ModelChannel{ChannelID: channel, Enabled: enabled, Weight: 1, RoutingStrategy: domain.RoundRobin, Routes: routes}
	}
	for _, model := range []domain.ModelInput{
		{PublicName: "Public-Gemini", Protocols: []domain.Protocol{domain.Chat}, RoutingPolicy: domain.LegacyRoutingPolicy(), ChannelBindings: []domain.ModelChannel{binding(ids[0], "native-alpha", true), binding(ids[1], "Only-B", false)}},
		{PublicName: "public-other", Protocols: []domain.Protocol{domain.Chat}, RoutingPolicy: domain.LegacyRoutingPolicy(), ChannelBindings: []domain.ModelChannel{binding(ids[2], "Shared-Native", true)}},
		{PublicName: "public-third", Protocols: []domain.Protocol{domain.Chat}, RoutingPolicy: domain.LegacyRoutingPolicy(), ChannelBindings: []domain.ModelChannel{binding(ids[0], "Shared-Native", true)}},
	} {
		f.call("POST", "live/models", domain.ModelWrite{DraftRevision: live().Revision, ModelInput: model}, 200, nil)
	}
	before, audits := live(), f.count("operation_audits")
	for _, tc := range []struct {
		query string
		want  []string
	}{
		{"model_query=PUBLIC-gemini", []string{ids[0], ids[1]}},
		{"model_query=only-b", []string{ids[1]}},
		{"model_query=%20NATIVE-alpha%20", []string{ids[0]}},
		{"model_query=Public-Gemini&query=beta", []string{ids[1]}},
		{"model_query=Public-Gemini&adapter=newapi", []string{ids[0]}},
		{"model_query=Public-Gemini&adapter=sub2api", []string{ids[1]}},
		{"model_query=missing", []string{}},
		{"model_query=%20%20", ids},
	} {
		var page domain.ChannelPage
		f.call("GET", "live/channels?"+tc.query, nil, 200, &page)
		got := []string{}
		for _, ch := range page.Items {
			got = append(got, ch.ID)
		}
		if !reflect.DeepEqual(got, tc.want) || page.DraftRevision != before.Revision {
			t.Fatal(tc.query, got, tc.want, page.DraftRevision)
		}
	}
	var first, last domain.ChannelPage
	f.call("GET", "live/channels?limit=1&model_query=shared", nil, 200, &first)
	if len(first.Items) != 1 || first.Items[0].ID != ids[0] || first.NextCursor == nil {
		t.Fatal(first)
	}
	f.call("GET", "live/channels?limit=1&model_query=shared&cursor="+*first.NextCursor, nil, 200, &last)
	if len(last.Items) != 1 || last.Items[0].ID != ids[2] || last.NextCursor != nil {
		t.Fatal(last)
	}
	for _, query := range []string{"model_query=a&model_query=b", "adapter=newapi&adapter=newapi", "adapter=missing", "model_query=%FF", "model_query=" + url.QueryEscape(strings.Repeat("x", 257))} {
		f.call("GET", "live/channels?"+query, nil, 400, nil)
	}
	if after := live(); !reflect.DeepEqual(after, before) || f.count("operation_audits") != audits {
		t.Fatal("search mutated configuration or audit history")
	}
	f.call("POST", "live/channels", domain.ChannelWrite{DraftRevision: before.Revision, ChannelInput: channelInput()}, 200, nil)
	f.call("GET", "live/channels?limit=1&model_query=shared&cursor="+*first.NextCursor, nil, 409, nil)
}
