package httpapi

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/halfisnine/prism-gate/internal/bootstrap"
	"github.com/halfisnine/prism-gate/internal/domain"
	"github.com/halfisnine/prism-gate/internal/store"
)

type entityFixture struct {
	t          *testing.T
	repo       *store.SQLite
	db         *sql.DB
	server     *Server
	http       *httptest.Server
	dir, admin string
}

func entitySetup(t *testing.T) *entityFixture {
	t.Helper()
	dir := t.TempDir()
	repo, err := store.OpenSQLite(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(dir, "config.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	c := bootstrap.Defaults()
	c.Storage.DataDir = dir
	c.Auth.AdminKey = strings.Repeat("admin", 8)
	c.Auth.UpstreamKeys = []bootstrap.UpstreamKey{{ID: "upstream-a", Value: strings.Repeat("upstream-a", 4)}, {ID: "upstream-b", Value: strings.Repeat("upstream-b", 4)}}
	s := New(c, repo, fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("test")}}, "test")
	f := &entityFixture{t: t, repo: repo, db: db, server: s, http: httptest.NewServer(s.Handler()), dir: dir, admin: c.Auth.AdminKey}
	t.Cleanup(func() { f.http.Close(); s.Close(); db.Close(); repo.Close() })
	return f
}
func (f *entityFixture) call(method, path string, input any, want int, dst any) string {
	f.t.Helper()
	var raw []byte
	var err error
	if input != nil {
		raw, err = json.Marshal(input)
		if err != nil {
			f.t.Fatal(err)
		}
	}
	req, err := http.NewRequest(method, f.http.URL+"/api/admin/"+path, bytes.NewReader(raw))
	if err != nil {
		f.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+f.admin)
	res, err := f.http.Client().Do(req)
	if err != nil {
		f.t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		f.t.Fatal(err)
	}
	if res.StatusCode != want {
		f.t.Fatalf("%s %s: got %d want %d: %s", method, path, res.StatusCode, want, body)
	}
	if dst != nil {
		var envelope struct {
			Data json.RawMessage `json:"data"`
		}
		if err = json.Unmarshal(body, &envelope); err != nil {
			f.t.Fatal(err)
		}
		if err = json.Unmarshal(envelope.Data, dst); err != nil {
			f.t.Fatal(err)
		}
	}
	return string(body)
}
func channelInput() domain.ChannelInput {
	return domain.ChannelInput{Name: "测试渠道", Adapter: domain.NewAPI, BaseURL: "https://downstream.example/api", Enabled: true, Protocols: []domain.Protocol{domain.Chat, domain.Messages}, Timeouts: domain.TimeoutOverrides{}, ErrorRules: []domain.ErrorRule{}}
}
func (f *entityFixture) draft() domain.Draft {
	f.t.Helper()
	d, e := f.repo.Draft(context.Background())
	if e != nil {
		f.t.Fatal(e)
	}
	return d
}
func (f *entityFixture) channel() string {
	f.t.Helper()
	var d domain.Draft
	f.call("POST", "channels", domain.ChannelWrite{DraftRevision: f.draft().Revision, ChannelInput: channelInput()}, 200, &d)
	return d.Config.Channels[len(d.Config.Channels)-1].ID
}
func (f *entityFixture) importKey(ch, format, content string) domain.ImportResult {
	f.t.Helper()
	var r domain.ImportResult
	f.call("POST", "keys/import", domain.KeyImport{DraftRevision: f.draft().Revision, ChannelID: ch, Format: format, Content: content}, 200, &r)
	return r
}
func (f *entityFixture) exec(query string, args ...any) {
	f.t.Helper()
	if _, err := f.db.Exec(query, args...); err != nil {
		f.t.Fatal(err)
	}
}
func (f *entityFixture) count(table string) int {
	f.t.Helper()
	var n int
	if err := f.db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}

func TestChannelManagementValidationAndDraftIsolation(t *testing.T) {
	f := entitySetup(t)
	for _, u := range []string{"ftp://example.com", "https://u:pw@example.com", "https://example.com?KEY=x", "https://example.com?access_token=x", "https://example.com?%61pi_key=x", "https://example.com?bad=%GG", "https://example.com?signature=abc", "https://example.com?sig=abc", "https://example.com?client_id=abc", "https://example.com?X-Amz-Credential=abc", "https://example.com?X-Amz-Signature=abc", "https://example.com?%73ig=abc", "https://", "https://example.com/#fragment"} {
		c := channelInput()
		c.BaseURL = u
		f.call("POST", "channels", domain.ChannelWrite{DraftRevision: 1, ChannelInput: c}, 422, nil)
	}
	if f.draft().Revision != 1 || f.count("operation_audits") != 0 {
		t.Fatal("invalid channel mutated storage")
	}
	ch := f.channel()
	second := f.channel()
	var page domain.ChannelPage
	f.call("GET", "channels?limit=1", nil, 200, &page)
	if len(page.Items) != 1 || page.NextCursor == nil {
		t.Fatal("missing bounded channel page")
	}
	cursor := *page.NextCursor
	f.call("GET", "channels?limit=1&cursor="+cursor, nil, 200, &page)
	if len(page.Items) != 1 || page.Items[0].ID != second || page.NextCursor != nil {
		t.Fatal("invalid last page")
	}
	active := f.draft().Config
	raw, _ := json.Marshal(active)
	f.exec(`UPDATE config_versions SET config_json=? WHERE id=1`, string(raw))
	c := channelInput()
	c.Enabled = false
	c.AttemptPolicy = &domain.AttemptPolicy{Mode: domain.All}
	v := 42
	c.Timeouts.First = &v
	var d domain.Draft
	f.call("PATCH", "channels/"+ch, domain.ChannelWrite{DraftRevision: f.draft().Revision, ChannelInput: c}, 200, &d)
	if d.Config.Channels[0].Enabled || d.Config.Channels[0].Timeouts.Resolve(d.Config.Settings.Timeouts).Total != 900 || d.Config.Channels[0].Timeouts.Resolve(d.Config.Settings.Timeouts).First != 42 {
		t.Fatal("inheritance/disable failed")
	}
	var persisted string
	f.db.QueryRow(`SELECT config_json FROM config_versions WHERE id=1`).Scan(&persisted)
	if persisted != string(raw) {
		t.Fatal("draft changed active config")
	}
	f.call("GET", "channels?limit=1&cursor="+cursor, nil, 409, nil)
	f.call("PATCH", "channels/"+ch, domain.ChannelWrite{DraftRevision: d.Revision - 1, ChannelInput: c}, 409, nil)
	for _, seconds := range []int{-1, 0, 3601} {
		c.Timeouts.Total = &seconds
		f.call("PATCH", "channels/"+ch, domain.ChannelWrite{DraftRevision: f.draft().Revision, ChannelInput: c}, 422, nil)
	}
	c.Timeouts.Total = nil
	c.AttemptPolicy.MaxAttempts = 3
	f.call("PATCH", "channels/"+ch, domain.ChannelWrite{DraftRevision: f.draft().Revision, ChannelInput: c}, 422, nil)
	c.AttemptPolicy = &domain.AttemptPolicy{Mode: domain.Limited, MaxAttempts: 3}
	c.ErrorRules = []domain.ErrorRule{{ID: "rule", Name: "规则", Enabled: true, Source: "downstream", Match: domain.ErrorMatch{Statuses: []int{403}}, Response: domain.RuleResponse{Message: "暂时不可用"}}}
	f.call("PATCH", "channels/"+ch, domain.ChannelWrite{DraftRevision: f.draft().Revision, ChannelInput: c}, 200, &d)
	if len(d.Config.Channels[0].ErrorRules) != 1 {
		t.Fatal("rules not persisted")
	}
	f.call("DELETE", "channels/"+second, domain.RevisionRequest{DraftRevision: d.Revision}, 200, nil)
	f.importKey(ch, "single", "test-private-channel-key")
	f.call("DELETE", "channels/"+ch, domain.RevisionRequest{DraftRevision: f.draft().Revision}, 200, nil)
	f.call("GET", "capabilities", nil, 200, nil)
}
func TestKeyImportEncryptionReplacementAndRetirement(t *testing.T) {
	f := entitySetup(t)
	ch := f.channel()
	other := f.channel()
	secret := "test-private-credential-unique-A"
	secondSecret := "test-private-credential-unique-B"
	imported := f.importKey(ch, "lines", secret+"\n"+secret+"\nbad key\n"+secondSecret+"\n")
	if imported.Created != 2 || imported.Duplicate != 1 || imported.Invalid != 1 || len(imported.Items) != 4 {
		t.Fatalf("unexpected import summary: %+v", imported)
	}

	var auditPage domain.AuditPage
	f.call("GET", "audits?limit=100", nil, 200, &auditPage)
	foundSummary, foundKey := false, false
	for _, a := range auditPage.Items {
		if a.Action == domain.AuditImport && a.EntityID == ch && a.Details.Created == 2 && a.Details.Duplicate == 1 && a.Details.Invalid == 1 && a.DraftRevision == imported.DraftRevision {
			foundSummary = true
		}
		if a.Action == domain.AuditImport && a.EntityID == imported.Items[0].KeyID && a.Details.Created == 1 {
			foundKey = true
		}
	}
	if !foundSummary || !foundKey {
		t.Fatal("real import producer did not audit counts and entities")
	}
	id := imported.Items[0].KeyID
	file := f.importKey(other, "file", secret+"\r\n")
	if file.Created != 1 {
		t.Fatal("cross-channel incorrectly deduplicated")
	}
	if f.importKey(ch, "single", secret).Duplicate != 1 {
		t.Fatal("single import duplicate missing")
	}
	plain, err := f.repo.ResolveSecret(context.Background(), id, ch)
	if err != nil || plain != secret {
		t.Fatal("cannot decrypt saved secret")
	}
	if _, err = f.repo.ResolveSecret(context.Background(), id, other); err == nil {
		t.Fatal("cross-channel credential access")
	}
	active := f.draft().Config
	activeRaw, _ := json.Marshal(active)
	f.exec(`UPDATE config_versions SET config_json=? WHERE id=1`, string(activeRaw))
	var keys domain.KeyPage
	body := f.call("GET", "keys?channel_id="+ch+"&limit=1", nil, 200, &keys)
	if strings.Contains(body, secret) || len(keys.Items) != 1 || keys.NextCursor == nil || !keys.Items[0].PublishedMember || !keys.Items[0].DraftMember || !keys.Items[0].Enabled {
		t.Fatal("invalid key list or leaked secret")
	}
	f.call("GET", "keys?channel_id="+ch+"&limit=1&cursor="+*keys.NextCursor, nil, 200, &keys)
	if keys.NextCursor != nil || len(keys.Items) != 1 {
		t.Fatal("key pagination incorrect")
	}
	f.call("PATCH", "keys/"+id, domain.KeyEdit{DraftRevision: f.draft().Revision, Name: "新名称", Note: "备注"}, 200, nil)
	f.call("POST", "keys/"+id+"/replace", domain.KeyReplace{KeyEdit: domain.KeyEdit{DraftRevision: f.draft().Revision}, Credential: secondSecret}, 422, nil)
	replacementSecret := "test-private-replacement-credential"
	var replaced domain.ReplacementResult
	f.call("POST", "keys/"+id+"/replace", domain.KeyReplace{KeyEdit: domain.KeyEdit{DraftRevision: f.draft().Revision, Name: "替换项"}, Credential: replacementSecret}, 200, &replaced)
	if replaced.NewKeyID == id || !replaced.Retired.ActiveReference || replaced.Retired.VersionReferences != 1 || replaced.Retired.ConversationReferences != nil || !replaced.Retired.SecretsRetained {
		t.Fatal("replacement lost identity/impact")
	}
	plain, err = f.repo.ResolveSecret(context.Background(), id, ch)
	if err != nil || plain != secret {
		t.Fatal("replacement overwrote old credential")
	}
	var enabled bool
	var revision int
	f.db.QueryRow(`SELECT enabled,revision FROM key_states WHERE key_id=?`, id).Scan(&enabled, &revision)
	if !enabled || revision != 1 {
		t.Fatal("replacement changed old runtime state")
	}
	var retired domain.RetirementResult
	f.call("DELETE", "keys/"+replaced.NewKeyID, domain.RevisionRequest{DraftRevision: f.draft().Revision}, 200, &retired)
	if retired.ActiveReference || !retired.SecretsRetained {
		t.Fatal("retirement impact incorrect")
	}
	if _, err = f.repo.ResolveSecret(context.Background(), replaced.NewKeyID, ch); err != nil {
		t.Fatal("retirement deleted secret")
	}
	auditBody := f.call("GET", "audits?limit=100", nil, 200, nil)
	draftBody := f.call("GET", "draft", nil, 200, nil)
	for _, v := range []string{secret, secondSecret, replacementSecret} {
		if strings.Contains(auditBody+draftBody, v) {
			t.Fatal("credential exposed in management data")
		}
	}
	var current string
	f.db.QueryRow(`SELECT config_json FROM config_versions WHERE id=1`).Scan(&current)
	if current != string(activeRaw) {
		t.Fatal("key writes changed active config")
	}
	// Check actual database/WAL bytes, not just the public DTO.
	entries, _ := os.ReadDir(f.dir)
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "config.sqlite") {
			raw, err := os.ReadFile(filepath.Join(f.dir, entry.Name()))
			if err != nil {
				t.Fatal(err)
			}
			for _, v := range []string{secret, secondSecret, replacementSecret} {
				if bytes.Contains(raw, []byte(v)) {
					t.Fatal("plaintext credential persisted")
				}
			}
		}
	}
}
func TestManagementAuditFailureRollsBackRealProducers(t *testing.T) {
	f := entitySetup(t)
	ch := f.channel()
	empty := f.channel()
	key := f.importKey(ch, "single", "original-key-credential").Items[0].KeyID
	f.exec(`CREATE TRIGGER reject_audit BEFORE INSERT ON operation_audits BEGIN SELECT RAISE(ABORT,'test audit failure'); END`)
	for _, op := range []string{"channel_create", "channel_update", "channel_delete", "import", "retire", "replace", "edit"} {
		t.Run(op, func(t *testing.T) {
			d := f.draft()
			before, _ := json.Marshal(d)
			counts := []int{f.count("key_secrets"), f.count("key_states"), f.count("operation_audits")}
			switch op {
			case "channel_create":
				f.call("POST", "channels", domain.ChannelWrite{DraftRevision: d.Revision, ChannelInput: channelInput()}, 503, nil)
			case "channel_update":
				c := channelInput()
				c.Name = "changed"
				f.call("PATCH", "channels/"+ch, domain.ChannelWrite{DraftRevision: d.Revision, ChannelInput: c}, 503, nil)
			case "channel_delete":
				f.call("DELETE", "channels/"+empty, domain.RevisionRequest{DraftRevision: d.Revision}, 503, nil)
			case "import":
				f.call("POST", "keys/import", domain.KeyImport{DraftRevision: d.Revision, ChannelID: ch, Format: "lines", Content: "new-key-one\nnew-key-two"}, 503, nil)
			case "retire":
				f.call("DELETE", "keys/"+key, domain.RevisionRequest{DraftRevision: d.Revision}, 503, nil)
			case "replace":
				f.call("POST", "keys/"+key+"/replace", domain.KeyReplace{KeyEdit: domain.KeyEdit{DraftRevision: d.Revision}, Credential: "replacement-key"}, 503, nil)
			case "edit":
				f.call("PATCH", "keys/"+key, domain.KeyEdit{DraftRevision: d.Revision, Name: "changed"}, 503, nil)
			}
			after, _ := json.Marshal(f.draft())
			if !bytes.Equal(before, after) {
				t.Fatal("audit failure left draft changes")
			}
			for i, table := range []string{"key_secrets", "key_states", "operation_audits"} {
				if f.count(table) != counts[i] {
					t.Fatal("audit failure left partial rows: " + table)
				}
			}
		})
	}
}
func TestManagementImportLimitsAndConcurrency(t *testing.T) {
	f := entitySetup(t)
	ch := f.channel()
	f.call("POST", "keys/import", domain.KeyImport{DraftRevision: f.draft().Revision, ChannelID: ch, Format: "lines", Content: strings.Repeat("x\n", 1001)}, 422, nil)
	f.call("POST", "keys/import", domain.KeyImport{DraftRevision: f.draft().Revision, ChannelID: ch, Format: "single", Content: strings.Repeat("x", (1<<20)+1)}, 413, nil)
	f.server.managementSlots <- struct{}{}
	f.server.managementSlots <- struct{}{}
	f.call("POST", "keys/import", domain.KeyImport{DraftRevision: f.draft().Revision, ChannelID: ch, Format: "single", Content: "would-be-valid-key"}, 429, nil)
	<-f.server.managementSlots
	<-f.server.managementSlots
	if f.count("key_secrets") != 0 {
		t.Fatal("rejected import persisted")
	}
	f.call("POST", "keys/import", domain.KeyImport{DraftRevision: 1, ChannelID: ch, Format: "single", Content: "stale-revision-key"}, 409, nil)
	f.call("POST", "keys/import", domain.KeyImport{DraftRevision: f.draft().Revision, ChannelID: "missing", Format: "single", Content: "missing-channel-key"}, 422, nil)
}
