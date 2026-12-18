package httpapi

import (
	"context"
	"github.com/halfisnine/prism-gate/internal/domain"
	"reflect"
	"testing"
)

func TestLiveBatchRenameAtomicSwapPreservationCAS(t *testing.T) {
	f := entitySetup(t)
	var d domain.Draft
	f.call("POST", "channels", domain.ChannelWrite{DraftRevision: f.draft().Revision, ChannelInput: channelInput()}, 200, &d)
	ch := d.Config.Channels[0].ID
	a, b := f.model(ch, "rename-A"), f.model(ch, "rename-B")
	f.model(ch, "untouched")
	f.publish()
	before := f.live()
	versions, audits := f.count("config_versions"), f.count("operation_audits")
	request := func(items ...domain.ModelRename) domain.BatchRenameRequest {
		return domain.BatchRenameRequest{DraftRevision: before.Revision, Items: items}
	}
	for _, tc := range []struct {
		req    domain.BatchRenameRequest
		status int
	}{
		{request(), 422},
		{request(domain.ModelRename{ModelID: a.ID, PublicName: "next"}, domain.ModelRename{ModelID: a.ID, PublicName: "again"}), 422},
		{request(domain.ModelRename{ModelID: a.ID, PublicName: "next"}, domain.ModelRename{ModelID: "missing", PublicName: "absent"}), 404},
		{request(domain.ModelRename{ModelID: a.ID, PublicName: "rename-B"}), 422},
		{request(domain.ModelRename{ModelID: a.ID, PublicName: " "}), 422},
		{request(domain.ModelRename{ModelID: a.ID, PublicName: "with\nnewline"}), 422},
		{domain.BatchRenameRequest{DraftRevision: before.Revision - 1, Items: []domain.ModelRename{{ModelID: a.ID, PublicName: "next"}}}, 409},
	} {
		f.call("POST", "live/models/batch-rename", tc.req, tc.status, nil)
		if !reflect.DeepEqual(before, f.live()) || versions != f.count("config_versions") || audits != f.count("operation_audits") {
			t.Fatal("invalid rename partially wrote")
		}
	}
	var after domain.Draft
	f.call("POST", "live/models/batch-rename", request(domain.ModelRename{ModelID: a.ID, PublicName: b.PublicName}, domain.ModelRename{ModelID: b.ID, PublicName: a.PublicName}), 200, &after)
	expected := before.Config
	expected.Models = append([]domain.Model(nil), before.Config.Models...)
	expected.Models[0].PublicName = b.PublicName
	expected.Models[1].PublicName = a.PublicName
	if !reflect.DeepEqual(expected, after.Config) || after.Revision != before.Revision+1 || f.count("config_versions") != versions+1 || f.count("operation_audits") != audits+3 {
		t.Fatal("rename changed fields other than public name, or audit/version count")
	}
	raw, e := f.repo.VersionConfig(context.Background(), domain.VersionID(before.Revision))
	if e != nil {
		t.Fatal(e)
	}
	old, e := domain.DecodeConfig([]byte(raw))
	if e != nil || !reflect.DeepEqual(old, before.Config) {
		t.Fatal("history changed", e)
	}
	f.call("POST", "live/models/batch-rename", request(domain.ModelRename{ModelID: a.ID, PublicName: "stale"}), 409, nil)
	f.call("POST", "live/models/batch-rename", domain.BatchRenameRequest{DraftRevision: after.Revision, Items: []domain.ModelRename{{ModelID: a.ID, PublicName: b.PublicName}}}, 200, nil)
	if !reflect.DeepEqual(after, f.live()) || f.count("config_versions") != versions+1 || f.count("operation_audits") != audits+3 {
		t.Fatal("no-op created new version/audit")
	}
}
