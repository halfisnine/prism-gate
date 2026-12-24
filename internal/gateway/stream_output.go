package gateway

import (
	"net/http"
)

// streamOutput belongs to the inbound request, not to a provider attempt.
// HTTP commitment survives a retry; only business output forbids replay.
type streamOutput struct {
	committed, businessStarted, writeFailed bool
	status                                  int
	sequence                                int64
}

func (s *streamOutput) start(w http.ResponseWriter, status int, heartbeat bool) {
	if s.committed {
		return
	}
	if heartbeat {
		status = http.StatusOK
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(status)
	s.committed, s.status = true, status
}

func (s *streamOutput) canSwitch() bool { return !s.businessStarted && !s.writeFailed }
