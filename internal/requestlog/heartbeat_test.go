package requestlog

import (
	"context"
	"testing"
	"time"

	"github.com/halfisnine/prism-gate/internal/adapter"
	"github.com/halfisnine/prism-gate/internal/domain"
	"github.com/halfisnine/prism-gate/internal/gateway"
	"github.com/halfisnine/prism-gate/internal/store"
)

func TestHeartbeatHTTP200FailureAndBusinessStatePersist(t *testing.T) {
	ctx := context.Background()
	repo, err := store.OpenSQLite(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	logger := New(repo, 1<<20)
	id := "0123456789abcdef0123456789abcdef"
	m := gateway.Metadata{RequestID: id, StartedAt: time.Now(), Protocol: domain.Chat, StateRevision: 1, Stream: true, Committed: true, Accepted: true, Status: 200, Reason: "routing_exhausted", Attempts: 1, Version: 1, RoutingPolicy: domain.DefaultRoutingPolicy()}
	a := m
	a.Status = 503
	logger.Attempt(gateway.Attempt{Metadata: a, StartedAt: m.StartedAt, Classification: adapter.Classification{Category: "temporary_unavailable"}})
	logger.Request(m)
	historyID := "1123456789abcdef0123456789abcdef"
	logger.Submit(domain.LogEvent{Request: &domain.LogRequest{ID: historyID, Protocol: domain.Chat, StartedAt: time.Now().UTC().Format(time.RFC3339Nano), Stream: true, ResponseCommitted: true, Status: 200, Result: "error"}}, nil)
	closeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	logger.Close(closeCtx)
	detail, err := repo.LogDetail(ctx, id, 0, 20)
	if err != nil || detail.Request.Status != 200 || detail.Request.Result != "error" || !detail.Request.ResponseCommitted || detail.Request.BusinessStarted == nil || *detail.Request.BusinessStarted || len(detail.Attempts) != 1 {
		t.Fatal(detail, err)
	}
	attempt := detail.Attempts[0]
	if attempt.Status != 503 || attempt.BusinessStarted == nil || *attempt.BusinessStarted || !attempt.ResponseCommitted {
		t.Fatal(attempt)
	}
	history, err := repo.LogDetail(ctx, historyID, 0, 20)
	if err != nil || history.Request.BusinessStarted != nil {
		t.Fatal(history, err)
	}
}
