package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/halfisnine/prism-gate/internal/domain"
)

// Management events are presentation-only. Native SSE scheduling stays inside
// the inference engine; emitting these events never authorizes a provider retry.
type probeEvents struct {
	id      string
	w       http.ResponseWriter
	ctx     context.Context
	started bool
}

func (e *probeEvents) send(name string, value any) error {
	if err := e.ctx.Err(); err != nil {
		return err
	}
	if !e.started {
		e.w.Header().Set("Content-Type", "text/event-stream")
		e.w.Header().Set("Cache-Control", "no-cache, no-store")
		e.w.Header().Set("X-Accel-Buffering", "no")
		e.w.WriteHeader(http.StatusOK)
		e.started = true
	}
	controller := http.NewResponseController(e.w)
	_ = controller.SetWriteDeadline(time.Now().Add(10 * time.Second))
	defer controller.SetWriteDeadline(time.Time{})
	raw, err := json.Marshal(value)
	if err == nil {
		_, err = fmt.Fprintf(e.w, "event: %s\ndata: %s\n\n", name, raw)
	}
	if err == nil {
		err = controller.Flush()
	}
	return err
}
func (e *probeEvents) delta(delta domain.ProbeDelta) error {
	if !e.started {
		if err := e.send("begin", map[string]string{"request_id": e.id}); err != nil {
			return err
		}
	}
	return e.send("delta", delta)
}
