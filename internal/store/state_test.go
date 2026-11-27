package store

import (
	"context"
	"errors"
	"github.com/halfisnine/prism-gate/internal/domain"
	"github.com/halfisnine/prism-gate/internal/keystate"
	"testing"
	"time"
)

func TestStateDatabasePoolWaitHonorsDeadline(t *testing.T) {
	s, err := OpenSQLite(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	tx, err := s.config.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err = s.ChangeState(ctx, "key_a", 1, false, "manual", false)
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > time.Second {
		t.Fatal("database pool wait ignored deadline", err, time.Since(start))
	}
}

func TestPersistentLateQuotaCannotOverrideManualRecovery(t *testing.T) {
	ctx := context.Background()
	s, err := OpenSQLite(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	req := domain.ChannelWrite{DraftRevision: 1, ChannelInput: domain.ChannelInput{Name: "state", Adapter: domain.NewAPI, BaseURL: "https://example.test", Enabled: true, Protocols: []domain.Protocol{domain.Chat}, Timeouts: domain.TimeoutOverrides{}}}
	d, err := s.WriteChannel(ctx, "", req, 3600)
	if err != nil {
		t.Fatal(err)
	}
	imported, err := s.ImportKeys(ctx, domain.KeyImport{DraftRevision: d.Revision, ChannelID: d.Config.Channels[0].ID, Format: "single", Content: "persistent-state-credential"})
	if err != nil {
		t.Fatal(err)
	}
	id := imported.Items[0].KeyID
	svc := keystate.New(s)
	initial, err := svc.Read(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	readDone := make(chan struct{})
	deliver := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		close(readDone)
		<-deliver
		_, e := svc.Change(ctx, id, initial.Revision, false, "late quota", true)
		done <- e
	}()
	<-readDone
	if _, err = svc.Change(ctx, id, 1, false, "quota", true); err != nil {
		t.Fatal(err)
	}
	if _, err = svc.Change(ctx, id, 2, true, "", false); err != nil {
		t.Fatal(err)
	}
	close(deliver)
	if err = <-done; !errors.Is(err, domain.ErrConflict) {
		t.Fatal(err)
	}
	stored, err := s.ReadState(ctx, id)
	cached, allowed := svc.Cached(id)
	if err != nil || !allowed || cached != stored || !stored.Enabled || stored.Revision != 3 {
		t.Fatal(stored, cached, allowed, err)
	}
	var count int
	if err = s.config.QueryRow(`SELECT COUNT(*) FROM operation_audits WHERE json_extract(event_json,'$.action') IN ('key.enable','key.disable')`).Scan(&count); err != nil || count != 2 {
		t.Fatal("late event created state audit", count, err)
	}
}
