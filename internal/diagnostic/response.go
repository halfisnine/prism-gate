package diagnostic

import (
	"github.com/halfisnine/prism-gate/internal/domain"
	"io"
)

const PreviewHead = 16 << 10
const PreviewTail = 48 << 10

// Independent diagnostic budgets: at most 32MiB full copies and 8MiB previews.
var responseCopies = make(chan struct{}, 4)
var responsePreviews = make(chan struct{}, 128)

type responseCapture struct {
	full, head, tail           []byte
	position                   int
	total                      int64
	fullSlot, previewSlot, eof bool
	state                      string
}

func newResponseCapture() *responseCapture {
	c := &responseCapture{state: "capture_busy"}
	select {
	case responsePreviews <- struct{}{}:
		c.previewSlot = true
	default:
		return c
	}
	select {
	case responseCopies <- struct{}{}:
		c.fullSlot = true
		c.state = "pending"
	default:
	}
	return c
}
func (c *responseCapture) add(p []byte, err error) {
	c.total += int64(len(p))
	if err == io.EOF {
		c.eof = true
	}
	if c.previewSlot && len(p) > 0 {
		if c.head == nil {
			c.head = make([]byte, 0, PreviewHead)
			c.tail = make([]byte, 0, PreviewTail)
		}
		n := min(PreviewHead-len(c.head), len(p))
		c.head = append(c.head, p[:n]...)
		for len(p[n:]) > 0 {
			rest := p[n:]
			if len(c.tail) < PreviewTail {
				k := min(PreviewTail-len(c.tail), len(rest))
				c.tail = append(c.tail, rest[:k]...)
				n += k
				continue
			}
			k := min(PreviewTail-c.position, len(rest))
			copy(c.tail[c.position:], rest[:k])
			c.position = (c.position + k) % PreviewTail
			n += k
		}
	}
	if c.fullSlot {
		if c.total > BodyLimit {
			c.full = nil
			c.state = "body_limit"
			c.fullSlot = false
			<-responseCopies
		} else if len(p) > 0 {
			if len(c.full)+len(p) > cap(c.full) {
				capacity := 64 << 10
				if len(c.full)+len(p) > capacity {
					capacity = BodyLimit
				}
				next := make([]byte, len(c.full), capacity)
				copy(next, c.full)
				c.full = next
			}
			c.full = append(c.full, p...)
		}
	}
}
func (c *responseCapture) finish(save bool) (*domain.DiagnosticBody, *domain.DiagnosticPreview, bool) {
	defer c.release()
	if !save {
		return nil, nil, c.eof
	}
	b := &domain.DiagnosticBody{State: c.state, OriginalBytes: int(c.total)}
	if c.fullSlot {
		if c.full == nil {
			c.full = []byte{}
		}
		value := Compress(c.full)
		b = &value
		b.Complete = c.eof && b.Complete
	}
	p := &domain.DiagnosticPreview{State: "capture_busy", TotalBytes: c.total}
	if c.previewSlot {
		p.State = "pending"
		p.HeadBytes = len(c.head)
		p.TailBytes = len(c.tail)
		p.Data = make([]byte, 0, p.HeadBytes+p.TailBytes)
		p.Data = append(p.Data, c.head...)
		p.Data = append(p.Data, c.tail[c.position:]...)
		p.Data = append(p.Data, c.tail[:c.position]...)
	}
	return b, p, c.eof
}
func (c *responseCapture) release() {
	if c.fullSlot {
		<-responseCopies
		c.fullSlot = false
	}
	if c.previewSlot {
		<-responsePreviews
		c.previewSlot = false
	}
	c.full = nil
	c.head = nil
	c.tail = nil
}

// TakeResponse finalizes only diagnostic storage, never reads more from the peer.
func (r *Recorder) TakeResponse(save bool) (*domain.DiagnosticBody, *domain.DiagnosticPreview, bool) {
	if r == nil {
		return nil, nil, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.response == nil {
		return nil, nil, false
	}
	c := r.response
	r.response = nil
	return c.finish(save)
}
