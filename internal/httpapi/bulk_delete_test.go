package httpapi

import (
	"context"
	"github.com/halfisnine/prism-gate/internal/domain"
	"reflect"
	"testing"
)

func TestLiveBulkDeleteAtomicCascadeAndRetention(t *testing.T) {
	f := entitySetup(t)
	chs := []string{}
	for _, name := range []string{"bulk-a", "bulk-b", "keep"} {
		in := channelInput()
		in.Name = name
		var d domain.Draft
		f.call("POST", "channels", domain.ChannelWrite{DraftRevision: f.draft().Revision, ChannelInput: in}, 200, &d)
		ch := d.Config.Channels[len(d.Config.Channels)-1].ID
		chs = append(chs, ch)
		f.importKey(ch, "single", "bulk-local-key-"+name)
	}
	m := f.model(chs[0], "shared-model")
	f.model(chs[1], "detached-model")
	f.model(chs[2], "keep-model")
	in := m.Input()
	in.ChannelID, in.RoutingStrategy, in.Routes = "", "", nil
	in.ChannelBindings = m.Bindings()
	in.ChannelBindings = append(in.ChannelBindings, domain.ModelChannel{ChannelID: chs[2], Enabled: true, Weight: 9, RoutingStrategy: domain.RoundRobin, Routes: []domain.TargetRoute{{DownstreamName: "keep", Enabled: true, Weight: 5}}})
	f.call("PATCH", "models/"+m.ID, domain.ModelWrite{DraftRevision: f.draft().Revision, ModelInput: in}, 200, nil)
	pub := f.publish()
	before := f.live()
	versions, audits, secrets := f.count("config_versions"), f.count("operation_audits"), f.count("key_secrets")
	for _, tc := range []struct {
		ids    []string
		status int
	}{{nil, 422}, {[]string{chs[0], chs[0]}, 422}, {[]string{chs[0], "missing"}, 404}} {
		f.call("POST", "live/channels/batch-delete", domain.BatchDeleteRequest{DraftRevision: before.Revision, IDs: tc.ids}, tc.status, nil)
		if !reflect.DeepEqual(f.live(), before) || f.count("config_versions") != versions || f.count("operation_audits") != audits {
			t.Fatal("invalid batch partially committed")
		}
	}
	f.call("POST", "live/channels/batch-delete", domain.BatchDeleteRequest{DraftRevision: before.Revision - 1, IDs: chs[:2]}, 409, nil)
	var after domain.Draft
	f.call("POST", "live/channels/batch-delete", domain.BatchDeleteRequest{DraftRevision: before.Revision, IDs: chs[:2]}, 200, &after)
	if f.count("config_versions") != versions+1 || len(after.Config.Channels) != 1 || len(after.Config.Keys) != 1 || len(after.Config.Models) != 3 || !reflect.DeepEqual(after.Config.Prices, before.Config.Prices) || f.count("key_secrets") != secrets {
		t.Fatal("batch cascade or historical key retention failed")
	}
	if !reflect.DeepEqual(after.Config.Models[0].Bindings(), before.Config.Models[0].Bindings()[1:]) || len(after.Config.Models[1].Bindings()) != 0 || !after.Config.Models[1].RoutingIncomplete {
		t.Fatal("surviving/detached model changed")
	}
	raw, err := f.repo.VersionConfig(context.Background(), pub.VersionID)
	if err != nil {
		t.Fatal(err)
	}
	old, err := domain.DecodeConfig([]byte(raw))
	if err != nil || !reflect.DeepEqual(old, before.Config) {
		t.Fatal("history changed", err)
	}
	ids := []string{after.Config.Models[0].ID, after.Config.Models[1].ID}
	versionCount := f.count("config_versions")
	f.call("POST", "live/models/batch-delete", domain.BatchDeleteRequest{DraftRevision: after.Revision, IDs: ids}, 200, nil)
	last := f.live()
	if f.count("config_versions") != versionCount+1 || len(last.Config.Models) != 1 || len(last.Config.Prices) != 1 || !reflect.DeepEqual(last.Config.Channels, after.Config.Channels) || !reflect.DeepEqual(last.Config.Keys, after.Config.Keys) {
		t.Fatal("model bulk delete changed unrelated channels/keys")
	}
	f.call("POST", "live/models/batch-delete", domain.BatchDeleteRequest{DraftRevision: after.Revision, IDs: ids}, 409, nil)
}
