package store

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/halfisnine/prism-gate/internal/domain"
	"github.com/halfisnine/prism-gate/internal/snapshot"
)

func TestAuditNamesSurviveRenameDeletionAndLegacyReads(t *testing.T) {
	for _, backend := range []string{"sqlite", "postgres"} {
		for _, mode := range []string{"draft", "immediate"} {
			t.Run(backend+"/"+mode, func(t *testing.T) {
				ctx := context.Background()
				var s *SQLStore
				if backend == "postgres" {
					path, master, identity := postgresFixture(t)
					s = openTestPostgres(t, path, master, identity)
				} else {
					var err error
					s, err = OpenSQLite(ctx, t.TempDir())
					if err != nil {
						t.Fatal(err)
					}
					defer s.Close()
				}
				manager := snapshot.New(s, 64<<20, 3600)
				edit := func() (context.Context, func()) {
					if mode == "draft" {
						return ctx, func() {}
					}
					prepare, release, err := manager.BeginEdit(ctx)
					if err != nil {
						t.Fatal(err)
					}
					return WithImmediate(ctx, 3600, prepare), release
				}
				input := domain.ChannelInput{Name: "原渠道", Adapter: domain.NewAPI, BaseURL: "http://example.test", Enabled: true, Protocols: []domain.Protocol{domain.Chat}}
				cx, done := edit()
				d, err := s.WriteChannel(cx, "", domain.ChannelWrite{DraftRevision: 1, ChannelInput: input, InitialKeys: []domain.InitialKeyInput{{Credential: "audit-local-test-key", Name: "原 Key"}}}, 3600)
				done()
				if err != nil {
					t.Fatal(err)
				}
				ch, key := d.Config.Channels[0].ID, d.Config.Keys[0].ID
				state, err := s.ReadState(ctx, key)
				if err != nil {
					t.Fatal(err)
				}
				if _, err = s.ChangeState(ctx, key, state.Revision, false, "manual", false); err != nil {
					t.Fatal(err)
				}
				cx, done = edit()
				d, err = s.EditKey(cx, key, domain.KeyEdit{DraftRevision: d.Revision, Name: "新 Key"})
				done()
				if err != nil {
					t.Fatal(err)
				}
				input.Name = "新渠道"
				cx, done = edit()
				d, err = s.WriteChannel(cx, ch, domain.ChannelWrite{DraftRevision: d.Revision, ChannelInput: input}, 3600)
				done()
				if err != nil {
					t.Fatal(err)
				}
				cx, done = edit()
				_, err = s.DeleteChannel(cx, ch, d.Revision)
				done()
				if err != nil {
					t.Fatal(err)
				}
				page, err := s.Audits(ctx, domain.PageQuery{Limit: 100})
				if err != nil {
					t.Fatal(err)
				}
				var oldState domain.AuditRecord
				seen := map[domain.AuditAction]bool{}
				for _, a := range page.Items {
					want := map[domain.AuditAction]string{domain.AuditChannelCreate: "原渠道", domain.AuditChannelUpdate: "新渠道", domain.AuditChannelDelete: "新渠道", domain.AuditKeyUpdate: "新 Key", domain.AuditDisable: "原 Key"}[a.Action]
					if want != "" {
						seen[a.Action] = true
						if a.EntityName != want {
							t.Fatalf("%s name=%q want=%q", a.Action, a.EntityName, want)
						}
					}
					if a.Action == domain.AuditDisable {
						oldState = a
					}
				}
				if len(seen) != 5 {
					t.Fatal("missing named mutation or state audit", seen)
				}
				// An old state event has no version or name; historical publication
				// evidence can resolve it only for the immediate/publication case.
				oldState.EntityName = ""
				raw, _ := json.Marshal(oldState.AuditEvent)
				if _, err = s.config.ExecContext(ctx, `UPDATE operation_audits SET event_json=? WHERE id=?`, string(raw), oldState.ID); err != nil {
					t.Fatal(err)
				}
				page, err = s.Audits(ctx, domain.PageQuery{Limit: 100})
				if err != nil {
					t.Fatal(err)
				}
				for _, a := range page.Items {
					if a.ID == oldState.ID {
						want := ""
						if mode == "immediate" {
							want = "原 Key"
						}
						if a.EntityName != want {
							t.Fatal("legacy audit borrowed renamed/deleted entity", a.EntityName, want)
						}
					}
				}
				var preserved string
				if err = s.config.QueryRowContext(ctx, `SELECT event_json FROM operation_audits WHERE id=?`, oldState.ID).Scan(&preserved); err != nil || preserved != string(raw) {
					t.Fatal("legacy read rewrote original audit", err)
				}
			})
		}
	}
}
