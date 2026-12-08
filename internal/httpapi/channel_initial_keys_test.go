package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func TestChannelInitialKeysAtomicCASAndSecrets(t *testing.T) {
	for _, backend := range []string{"sqlite", "postgres-two-nodes"} {
		t.Run(backend, func(t *testing.T) {
			var a, b *entityFixture
			if backend == "sqlite" {
				a = entitySetup(t)
				b = a
			} else {
				a, b = failoverPGNodes(t)
			}
			before := a.live()
			req := domain.ChannelWrite{DraftRevision: before.Revision, ChannelInput: channelInput(), InitialKeys: []domain.InitialKeyInput{{Credential: "initial-secret-one", Name: "first", Note: "note"}, {Credential: "initial-secret-two"}, {Credential: "initial-secret-one"}}}
			invalid := req
			invalid.InitialKeys = []domain.InitialKeyInput{{Credential: "valid-secret"}, {Credential: "invalid key"}}
			a.call("POST", "live/channels", invalid, 422, nil)
			if !reflect.DeepEqual(a.live(), before) {
				t.Fatal("invalid creation partially saved")
			}
			if a.db != nil {
				// Fail after the first encrypted insert, proving rollback includes side tables.
				_, err := a.db.Exec(`CREATE TRIGGER reject_second_initial BEFORE INSERT ON key_secrets WHEN (SELECT COUNT(*) FROM key_secrets)>0 BEGIN SELECT RAISE(ABORT,'injected initial key failure'); END`)
				if err != nil {
					t.Fatal(err)
				}
				a.call("POST", "live/channels", req, 503, nil)
				if !reflect.DeepEqual(a.live(), before) {
					t.Fatal("failed secret insert saved channel")
				}
				for _, table := range []string{"key_secrets", "key_states", "key_labels"} {
					var count int
					if err := a.db.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&count); err != nil || count != 0 {
						t.Fatal("orphaned initial keys", table, count, err)
					}
				}
				if _, err := a.db.Exec(`DROP TRIGGER reject_second_initial`); err != nil {
					t.Fatal(err)
				}
			}
			// Two nodes attempt channel+keys at the same active version.
			statuses := make(chan int, 2)
			for _, node := range []*entityFixture{a, b} {
				go func(node *entityFixture) {
					raw, _ := json.Marshal(req)
					r, _ := http.NewRequest("POST", node.http.URL+"/api/admin/live/channels", bytes.NewReader(raw))
					r.Header.Set("Authorization", "Bearer "+node.admin)
					res, err := node.http.Client().Do(r)
					if err != nil {
						statuses <- 0
						return
					}
					io.Copy(io.Discard, res.Body)
					res.Body.Close()
					statuses <- res.StatusCode
				}(node)
			}
			x, y := <-statuses, <-statuses
			if !((x == 200 && y == 409) || (x == 409 && y == 200)) {
				t.Fatal("CAS result", x, y)
			}
			after := b.live()
			if len(after.Config.Channels) != 1 || len(after.Config.Keys) != 2 {
				t.Fatal("duplicate or missing creation")
			}
			for i, key := range after.Config.Keys {
				secret, err := b.repo.ResolveSecret(context.Background(), key.ID, key.ChannelID)
				if err != nil || secret != req.InitialKeys[i].Credential {
					t.Fatal("initial secret cannot be decrypted")
				}
			}
			raw, _ := json.Marshal(after.Config)
			if strings.Contains(string(raw), "initial-secret") {
				t.Fatal("credential leaked into config")
			}
			req.DraftRevision = after.Revision
			a.call("PATCH", "live/channels/"+after.Config.Channels[0].ID, req, 422, nil)
			if !reflect.DeepEqual(a.live(), after) {
				t.Fatal("editing with initial keys changed config")
			}
		})
	}
}
