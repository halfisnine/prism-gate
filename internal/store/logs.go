package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/halfisnine/prism-gate/internal/domain"
	"strconv"
	"strings"
	"time"
)

var LatencyBuckets = []int64{100, 500, 1000, 3000, 10000, 30000, 120000, 900000}

func (s *SQLStore) migrateLogs(ctx context.Context) error {
	tx, err := s.logs.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, q := range []string{
		`CREATE TABLE IF NOT EXISTS requests(id INTEGER PRIMARY KEY AUTOINCREMENT,request_id TEXT NOT NULL UNIQUE,started_at TEXT NOT NULL,model TEXT NOT NULL,protocol TEXT NOT NULL,channel_id TEXT NOT NULL,key_id TEXT NOT NULL,result TEXT NOT NULL,log_json TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS attempts(request_id TEXT NOT NULL,sequence INTEGER NOT NULL,key_id TEXT NOT NULL,log_json TEXT NOT NULL,PRIMARY KEY(request_id,sequence))`,
		`CREATE TABLE IF NOT EXISTS failure_snapshots(id TEXT PRIMARY KEY,request_id TEXT NOT NULL,snapshot_json TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS minute_stats(minute TEXT NOT NULL,channel_id TEXT NOT NULL,stats_json TEXT NOT NULL,PRIMARY KEY(minute,channel_id))`,
		`CREATE TABLE IF NOT EXISTS log_expiry(request_id TEXT PRIMARY KEY,started_at TEXT NOT NULL)`,
		`CREATE INDEX IF NOT EXISTS idx_log_expiry ON log_expiry(started_at,request_id)`,
		`CREATE TABLE IF NOT EXISTS log_budget(id INTEGER PRIMARY KEY CHECK(id=1),limit_bytes INTEGER NOT NULL,used_bytes INTEGER NOT NULL,reserved_bytes INTEGER NOT NULL)`,
		`INSERT OR IGNORE INTO log_budget VALUES(1,536870912,0,0)`,
		`CREATE TABLE IF NOT EXISTS log_expiry_migration(id INTEGER PRIMARY KEY CHECK(id=1))`,
		`CREATE TABLE IF NOT EXISTS log_health(id INTEGER PRIMARY KEY CHECK(id=1),running INTEGER NOT NULL,health_json TEXT NOT NULL)`,
		`CREATE INDEX IF NOT EXISTS idx_requests_time ON requests(started_at,id)`,
		`CREATE INDEX IF NOT EXISTS idx_requests_model ON requests(model,id)`,
		`CREATE INDEX IF NOT EXISTS idx_requests_protocol ON requests(protocol,id)`,
		`CREATE INDEX IF NOT EXISTS idx_requests_channel ON requests(channel_id,id)`,
		`CREATE INDEX IF NOT EXISTS idx_requests_result ON requests(result,id)`,
		`CREATE INDEX IF NOT EXISTS idx_attempt_key ON attempts(key_id,request_id)`,
		`CREATE INDEX IF NOT EXISTS idx_minute_channel ON minute_stats(channel_id,minute)`,
		`CREATE INDEX IF NOT EXISTS idx_snapshot_request ON failure_snapshots(request_id)`,
		`INSERT OR IGNORE INTO log_health VALUES(1,0,'{}')`,
		`PRAGMA user_version=3`,
	} {
		if tx.pg && strings.HasPrefix(q, "PRAGMA") {
			continue
		}
		if _, err = tx.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	var initialized bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM log_expiry_migration WHERE id=1)`).Scan(&initialized); err != nil {
		return err
	}
	if !initialized {
		if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO log_expiry SELECT request_id,started_at FROM requests`); err != nil {
			return err
		}
		if err = backfillOrphanLogExpiry(ctx, tx, s.now()); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO log_expiry_migration VALUES(1)`); err != nil {
			return err
		}
	}
	return tx.Commit()
}
func (s *SQLStore) StartLogs(ctx context.Context, limit int64) (domain.LogHealth, error) {
	s.logsLimit = limit
	var h domain.LogHealth
	var page int64
	if s.Shared() {
		s.logsLimit = limit
		return s.startSharedLogs(ctx)
	}
	if err := s.logs.QueryRowContext(ctx, "PRAGMA page_size").Scan(&page); err != nil {
		return h, err
	}
	pages := limit / page
	if pages < 1 {
		pages = 1
	}
	if _, err := s.logs.ExecContext(ctx, fmt.Sprintf("PRAGMA max_page_count=%d", pages)); err != nil {
		return h, err
	}
	tx, err := s.logs.BeginTx(ctx, nil)
	if err != nil {
		return h, err
	}
	defer tx.Rollback()
	var running int
	var raw string
	if err = tx.QueryRowContext(ctx, "SELECT running,health_json FROM log_health WHERE id=1").Scan(&running, &raw); err != nil {
		return h, err
	}
	if err = json.Unmarshal([]byte(raw), &h); err != nil {
		return h, err
	}
	h.UncleanShutdown = h.UncleanShutdown || running != 0
	rawBytes, _ := json.Marshal(h)
	if _, err = tx.ExecContext(ctx, "UPDATE log_health SET running=1,health_json=? WHERE id=1", string(rawBytes)); err != nil {
		return h, err
	}
	return h, tx.Commit()
}
func (s *SQLStore) FinishLogs(ctx context.Context) error {
	if s.Shared() {
		return s.finishSharedLogs(ctx)
	}
	_, err := s.logs.ExecContext(ctx, "UPDATE log_health SET running=0 WHERE id=1")
	return err
}
func addStat(dst *domain.MinuteStat, src domain.MinuteStat) {
	dst.FirstResponseMS += src.FirstResponseMS
	dst.KnownFirst += src.KnownFirst
	dst.Requests += src.Requests
	dst.Success += src.Success
	dst.Failed += src.Failed
	dst.Rejected += src.Rejected
	dst.Canceled += src.Canceled
	dst.TimedOut += src.TimedOut
	dst.Switched += src.Switched
	dst.Attempts += src.Attempts
	dst.AttemptFailed += src.AttemptFailed
	dst.DurationMS += src.DurationMS
	dst.InputTokens += src.InputTokens
	dst.OutputTokens += src.OutputTokens
	dst.KnownUsage += src.KnownUsage
	dst.KnownInput += src.KnownInput
	dst.KnownOutput += src.KnownOutput
	if len(dst.Buckets) == 0 {
		dst.Buckets = make([]int64, len(LatencyBuckets)+1)
	}
	for i, n := range src.Buckets {
		if i < len(dst.Buckets) {
			dst.Buckets[i] += n
		}
	}
}
func (s *SQLStore) WriteLogBatch(ctx context.Context, b domain.LogBatch) error {
	b.Events = s.namedLogEvents(ctx, b.Events)
	if !s.Shared() && s.logsLimit > 0 && (len(b.Events) > 0 || len(b.Snapshots) > 0) {
		n, err := s.logBudgetUsage(ctx)
		if err != nil {
			return err
		}
		if n >= s.logsLimit {
			return ErrLogBudget
		}
	}

	tx, err := s.logs.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if s.Shared() && (len(b.Events) > 0 || len(b.Snapshots) > 0) {
		raw, err := json.Marshal(b)
		if err != nil {
			return err
		}
		reserve := int64(len(raw))*2 + int64(len(b.Events)+len(b.Snapshots))*1024
		res, err := tx.ExecContext(ctx, `UPDATE log_budget SET reserved_bytes=reserved_bytes+? WHERE id=1 AND used_bytes+reserved_bytes+?<=limit_bytes`, reserve, reserve)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrLogBudget
		}
	}
	for _, e := range b.Events {
		var id, started string
		if e.Request != nil {
			id, started = e.Request.ID, e.Request.StartedAt
		}
		if e.Attempt != nil {
			id, started = e.Attempt.RequestID, e.Attempt.StartedAt
		}
		at, err := time.Parse(time.RFC3339Nano, started)
		if err != nil {
			return err
		}
		if err = recordLogExpiry(ctx, tx, id, at.UTC().Format(storedTime)); err != nil {
			return err
		}
	}
	for _, snap := range b.Snapshots {
		if err = recordLogExpiry(ctx, tx, snap.RequestID, s.now().Format(storedTime)); err != nil {
			return err
		}
	}

	stats := map[string]domain.MinuteStat{}
	snapshotIDs := map[string]bool{}
	for _, snapshot := range b.Snapshots {
		snapshotIDs[snapshot.ID] = true
	}
	captureState := func(id, state string) (string, error) {
		if state != "pending" {
			return state, nil
		}
		if snapshotIDs[id] {
			return "stored", nil
		}
		var exists bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM failure_snapshots WHERE id=?)", id).Scan(&exists); err != nil {
			return "", err
		}
		if exists {
			return "stored", nil
		}
		return "snapshot_storage_gap", nil
	}
	for _, e := range b.Events {
		var started, channel string
		delta := domain.MinuteStat{}
		if r := e.Request; r != nil {
			parsed, e := time.Parse(time.RFC3339Nano, r.StartedAt)
			if e != nil {
				return e
			}
			copyRequest := *r
			if s.cluster != nil {
				copyRequest.InstanceID = s.cluster.InstanceID
			}
			copyRequest.CaptureState, err = captureState(r.SnapshotID, r.CaptureState)
			if err != nil {
				return err
			}
			copyRequest.StartedAt = parsed.UTC().Format("2006-01-02T15:04:05.000000000Z")
			r = &copyRequest
			raw, err := json.Marshal(r)
			if err != nil {
				return err
			}
			inserted, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO requests(request_id,started_at,model,protocol,channel_id,key_id,result,log_json) VALUES(?,?,?,?,?,?,?,?)`, r.ID, r.StartedAt, r.Model, r.Protocol, r.ChannelID, r.KeyID, r.Result, string(raw))
			if err != nil {
				return err
			}
			n, _ := inserted.RowsAffected()
			if n == 0 {
				continue
			}
			if r.Source == "channel_test" || r.Source == "model_test" {
				continue
			}
			started = r.StartedAt
			channel = r.ChannelID
			if r.FirstResponseMS != nil {
				delta.FirstResponseMS = *r.FirstResponseMS
				delta.KnownFirst = 1
			}
			if r.Accepted {
				delta.Requests = 1
				delta.DurationMS = r.DurationMS
				delta.Buckets = make([]int64, len(LatencyBuckets)+1)
				i := 0
				for i < len(LatencyBuckets) && r.DurationMS > LatencyBuckets[i] {
					i++
				}
				delta.Buckets[i] = 1
			} else {
				delta.Rejected = 1
			}
			if r.Accepted {
				if r.Result == "success" {
					delta.Success = 1
					if r.Attempts > 1 {
						delta.Switched = 1
					}
				} else {
					delta.Failed = 1
				}
			}
			if r.Result == "canceled" {
				delta.Canceled = 1
			}
			if r.Result == "timeout" {
				delta.TimedOut = 1
			}
			if r.Usage.Input != nil || r.Usage.Output != nil {
				delta.KnownUsage = 1
				if r.Usage.Input != nil {
					delta.KnownInput = 1
					delta.InputTokens = *r.Usage.Input
				}
				if r.Usage.Output != nil {
					delta.KnownOutput = 1
					delta.OutputTokens = *r.Usage.Output
				}
			}
		}
		if a := e.Attempt; a != nil {
			copyAttempt := *a
			if s.cluster != nil {
				copyAttempt.InstanceID = s.cluster.InstanceID
			}
			copyAttempt.CaptureState, err = captureState(a.SnapshotID, a.CaptureState)
			if err != nil {
				return err
			}
			a = &copyAttempt
			raw, err := json.Marshal(a)
			if err != nil {
				return err
			}
			inserted, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO attempts VALUES(?,?,?,?)", a.RequestID, a.Sequence, a.KeyID, string(raw))
			if err != nil {
				return err
			}
			n, _ := inserted.RowsAffected()
			if n == 0 {
				continue
			}
			if a.Source == "channel_test" || a.Source == "model_test" {
				continue
			}
			started = a.StartedAt
			channel = a.ChannelID
			delta.Attempts = 1
			if a.Category != "success" {
				delta.AttemptFailed = 1
			}
		}
		parsed, err := time.Parse(time.RFC3339Nano, started)
		if err != nil {
			return err
		}
		minute := parsed.UTC().Truncate(time.Minute).Format(time.RFC3339)
		value := stats[minute]
		value.Minute = minute
		addStat(&value, delta)
		stats[minute] = value
		if channel != "" {
			key := minute + "|" + channel
			value := stats[key]
			value.Minute = minute
			value.ChannelID = channel
			addStat(&value, delta)
			stats[key] = value
		}
	}
	for _, snapshot := range b.Snapshots {
		raw, err := json.Marshal(snapshot)
		if err != nil {
			return err
		}
		if snapshot.PayloadBytes > 160<<10 || len(raw) > 256<<10 {
			return errors.New("snapshot payload exceeds bound")
		}
		if _, err = tx.ExecContext(ctx, "INSERT OR IGNORE INTO failure_snapshots VALUES(?,?,?)", snapshot.ID, snapshot.RequestID, string(raw)); err != nil {
			return err
		}
	}
	for _, delta := range stats {
		minute := delta.Minute
		channel := delta.ChannelID
		var raw string
		var old domain.MinuteStat
		err = tx.QueryRowContext(ctx, "SELECT stats_json FROM minute_stats WHERE minute=? AND channel_id=?", minute, channel).Scan(&raw)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err == nil {
			if err = json.Unmarshal([]byte(raw), &old); err != nil {
				return err
			}
		}
		addStat(&old, delta)
		old.Minute = minute
		old.ChannelID = channel
		encoded, _ := json.Marshal(old)
		if _, err = tx.ExecContext(ctx, "INSERT INTO minute_stats VALUES(?,?,?) ON CONFLICT(minute,channel_id) DO UPDATE SET stats_json=excluded.stats_json", minute, channel, string(encoded)); err != nil {
			return err
		}
	}
	h, _ := json.Marshal(b.Health)
	if _, err = tx.ExecContext(ctx, "UPDATE log_health SET running=1,health_json=? WHERE id=1", string(h)); err != nil {
		return err
	}
	return tx.Commit()
}
func (s *SQLStore) Logs(ctx context.Context, q domain.LogQuery) (domain.LogPage, error) {
	out := domain.LogPage{Items: []domain.LogRequest{}}
	if q.Limit < 1 || q.Limit > 100 || q.Before < 0 {
		return out, domain.Invalid("pagination", "invalid")
	}
	if q.ModelMatch != "" && q.ModelMatch != "exact" && q.ModelMatch != "prefix" {
		return out, domain.Invalid("model_match", "invalid")
	}
	days, err := s.RequestLogRetentionDays(ctx)
	if err != nil {
		return out, err
	}
	out.RetentionDays = days
	cutoff := s.now().Add(-time.Duration(days) * 24 * time.Hour).Format(storedTime)
	where := []string{"r.started_at>?"}
	args := []any{cutoff}
	source := q.Source
	if source == "" {
		source = "business"
	}
	if source != "business" && source != "management" && source != "channel_test" && source != "model_test" && source != "all" {
		return out, domain.Invalid("source", "invalid")
	}
	expression := "COALESCE(json_extract(r.log_json,'$.source'),'business')"
	if source == "management" {
		where = append(where, expression+" IN ('channel_test','model_test')")
	} else if source != "all" {
		where = append(where, expression+"=?")
		args = append(args, source)
	}
	if q.Before > 0 {
		where = append(where, "r.id<?")
		args = append(args, q.Before)
	}
	for _, f := range []struct{ column, value string }{{"model", q.Model}, {"protocol", q.Protocol}, {"channel_id", q.ChannelID}, {"result", q.Result}} {
		if f.column == "model" && q.ModelMatch == "prefix" {
			if prefix := strings.TrimSpace(f.value); prefix != "" {
				where = append(where, "LOWER(r.model) LIKE LOWER(?) ESCAPE '!'")
				args = append(args, strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(prefix)+"%")
			}
			continue
		}
		if f.column == "result" && f.value == "failed" {
			where = append(where, "r.result<>'success'")
			continue
		}
		if f.column == "result" && f.value == "switched" {
			where = append(where, "r.result='success' AND json_extract(r.log_json,'$.attempts')>1")
			continue
		}
		if f.column == "result" && f.value == "slow" {
			where = append(where, "json_extract(r.log_json,'$.duration_ms')>3000")
			continue
		}
		if f.value != "" {
			where = append(where, "r."+f.column+"=?")
			args = append(args, f.value)
		}
	}
	if prefix := strings.ToLower(strings.TrimSpace(q.ID)); prefix != "" {
		// IDs are generated as lowercase hex. Escape LIKE metacharacters so
		// transcribed screenshot text is always a literal prefix, never a pattern.
		if len(prefix) == 32 {
			where = append(where, "r.request_id=?")
			args = append(args, prefix)
		} else {
			where = append(where, "r.request_id LIKE ? ESCAPE '!'")
			args = append(args, strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(prefix)+"%")
		}
	}
	if q.KeyID != "" {
		where = append(where, "EXISTS(SELECT 1 FROM attempts a WHERE a.request_id=r.request_id AND a.key_id=?)")
		args = append(args, q.KeyID)
	}
	if q.From != "" {
		where = append(where, "r.started_at>=?")
		args = append(args, q.From)
	}
	if q.To != "" {
		where = append(where, "r.started_at<?")
		args = append(args, q.To)
	}
	args = append(args, q.Limit+1)
	rows, err := s.logs.QueryContext(ctx, "SELECT r.id,r.log_json FROM requests r WHERE "+strings.Join(where, " AND ")+" ORDER BY r.id DESC LIMIT ?", args...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	var last int64
	for rows.Next() {
		var id int64
		var raw string
		if err = rows.Scan(&id, &raw); err != nil {
			return out, err
		}
		if len(out.Items) == q.Limit {
			cursor := strconv.FormatInt(last, 10)
			out.NextCursor = &cursor
			break
		}
		var r domain.LogRequest
		if err = json.Unmarshal([]byte(raw), &r); err != nil {
			return out, err
		}
		out.Items = append(out.Items, r)
		last = id
	}
	if err = rows.Err(); err != nil {
		return out, err
	}
	rows.Close()
	resolver := logNameResolver{store: s}
	for i := range out.Items {
		resolver.request(ctx, &out.Items[i])
	}
	return out, nil
}
func (s *SQLStore) LogDetail(ctx context.Context, id string, after, limit int) (domain.LogDetail, error) {
	out := domain.LogDetail{Attempts: []domain.LogAttempt{}}
	cutoff, err := s.logCutoff(ctx)
	if err != nil {
		return out, err
	}
	if after < 0 || limit < 1 || limit > 100 {
		return out, domain.Invalid("pagination", "invalid")
	}
	var raw, started string
	err = s.logs.QueryRowContext(ctx, "SELECT log_json,started_at FROM requests WHERE request_id=?", id).Scan(&raw, &started)
	if errors.Is(err, sql.ErrNoRows) {
		return out, domain.ErrNotFound
	}
	if err != nil {
		return out, err
	}
	if started <= cutoff {
		return out, ErrLogExpired
	}
	if err = json.Unmarshal([]byte(raw), &out.Request); err != nil {
		return out, err
	}
	rows, err := s.logs.QueryContext(ctx, "SELECT log_json FROM attempts WHERE request_id=? AND sequence>? ORDER BY sequence LIMIT ?", id, after, limit+1)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		if err = rows.Scan(&raw); err != nil {
			return out, err
		}
		if len(out.Attempts) == limit {
			cursor := strconv.Itoa(out.Attempts[len(out.Attempts)-1].Sequence)
			out.NextAttempt = &cursor
			break
		}
		var a domain.LogAttempt
		if err = json.Unmarshal([]byte(raw), &a); err != nil {
			return out, err
		}
		out.Attempts = append(out.Attempts, a)
	}
	if err = rows.Err(); err != nil {
		return out, err
	}
	rows.Close()
	resolver := logNameResolver{store: s}
	resolver.request(ctx, &out.Request)
	for i := range out.Attempts {
		resolver.attempt(ctx, &out.Attempts[i])
	}
	return out, nil
}
func (s *SQLStore) LogSnapshot(ctx context.Context, id, request string) (domain.FailureSnapshot, error) {
	var out domain.FailureSnapshot
	cutoff, err := s.logCutoff(ctx)
	if err != nil {
		return out, err
	}
	var raw, started string
	err = s.logs.QueryRowContext(ctx, "SELECT f.snapshot_json,e.started_at FROM failure_snapshots f JOIN log_expiry e ON e.request_id=f.request_id WHERE f.id=? AND f.request_id=?", id, request).Scan(&raw, &started)
	if errors.Is(err, sql.ErrNoRows) {
		return out, domain.ErrNotFound
	}
	if err == nil {
		if started <= cutoff {
			return out, ErrLogExpired
		}
		err = json.Unmarshal([]byte(raw), &out)
	}
	return out, err
}
func (s *SQLStore) LogOverview(ctx context.Context, from, to string) (domain.LogOverview, error) {
	out := domain.LogOverview{Totals: domain.MinuteStat{Buckets: make([]int64, len(LatencyBuckets)+1)}, From: from, To: to, Minutes: []domain.MinuteStat{}, LatencyUpperBoundsMS: append([]int64(nil), LatencyBuckets...)}
	start, startErr := time.Parse(time.RFC3339, from)
	end, endErr := time.Parse(time.RFC3339, to)
	if startErr != nil || endErr != nil || !end.After(start) || end.Sub(start) > 7*24*time.Hour {
		return out, fmt.Errorf("invalid overview range")
	}
	cutoff, err := s.logCutoff(ctx)
	if err != nil {
		return out, err
	}
	cutoffTime, _ := time.Parse(storedTime, cutoff)
	window := time.Hour
	if end.Sub(start) > 24*time.Hour {
		window = 6 * time.Hour
	}
	out.WindowSeconds = int(window / time.Second)
	out.Minutes = make([]domain.MinuteStat, int((end.Sub(start)+window-1)/window))
	for i := range out.Minutes {
		out.Minutes[i].Minute = start.Add(time.Duration(i) * window).Format(time.RFC3339)
		out.Minutes[i].Buckets = make([]int64, len(LatencyBuckets)+1)
	}
	rows, err := s.logs.QueryContext(ctx, "SELECT stats_json FROM minute_stats WHERE channel_id='' AND minute>=? AND minute<? AND minute>=? ORDER BY minute LIMIT 10081", from, to, cutoffTime.Truncate(time.Minute).Format(time.RFC3339))
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw string
		var m domain.MinuteStat
		if err = rows.Scan(&raw); err != nil {
			return out, err
		}
		if err = json.Unmarshal([]byte(raw), &m); err != nil {
			return out, err
		}
		addStat(&out.Totals, m)
		at, parseErr := time.Parse(time.RFC3339, m.Minute)
		if parseErr != nil {
			return out, parseErr
		}
		i := int(at.Sub(start) / window)
		if i >= 0 && i < len(out.Minutes) {
			addStat(&out.Minutes[i], m)
		}
	}
	if err = rows.Err(); err != nil {
		return out, err
	}
	rows.Close()
	channelRows, err := s.logs.QueryContext(ctx, `SELECT channel_id,SUM(json_extract(stats_json,'$.requests')),SUM(json_extract(stats_json,'$.success')),SUM(json_extract(stats_json,'$.first_response_ms')),SUM(json_extract(stats_json,'$.known_first')),SUM(json_extract(stats_json,'$.attempts')),SUM(json_extract(stats_json,'$.attempt_failed')) FROM minute_stats WHERE channel_id<>'' AND minute>=? AND minute<? AND minute>=? GROUP BY channel_id ORDER BY channel_id LIMIT 200`, from, to, cutoffTime.Truncate(time.Minute).Format(time.RFC3339))
	if err != nil {
		return out, err
	}
	defer channelRows.Close()
	out.Channels = []domain.LogChannel{}
	for channelRows.Next() {
		var ch domain.LogChannel
		if err = channelRows.Scan(&ch.ID, &ch.Requests, &ch.Success, &ch.FirstResponseMS, &ch.KnownFirst, &ch.Attempts, &ch.AttemptFailed); err != nil {
			return out, err
		}
		out.Channels = append(out.Channels, ch)
	}
	return out, channelRows.Err()
}
