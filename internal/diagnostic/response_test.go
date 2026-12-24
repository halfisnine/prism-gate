package diagnostic

import (
	"bytes"
	"io"
	"runtime"
	"testing"
)

func TestResponseCaptureBoundariesAndRawOrder(t *testing.T) {
	for _, size := range []int{0, 1, PreviewHead, PreviewHead + PreviewTail, PreviewHead + PreviewTail + 1, BodyLimit - 1, BodyLimit, BodyLimit + 1} {
		raw := make([]byte, size)
		for i := range raw {
			raw[i] = byte(i % 251)
		}
		c := newResponseCapture()
		for pos := 0; pos < len(raw); {
			end := min(pos+1707, len(raw))
			c.add(raw[pos:end], nil)
			pos = end
		}
		c.add(nil, io.EOF)
		b, p, eof := c.finish(true)
		if !eof || p.TotalBytes != int64(size) {
			t.Fatal(size, b, p)
		}
		if size <= BodyLimit {
			got, err := Decode(*b)
			if err != nil || !b.Complete || !bytes.Equal(got, raw) {
				t.Fatal(size, err, b)
			}
		} else if b.State != "body_limit" || len(b.Data) != 0 {
			t.Fatal(b)
		}
		if size <= PreviewHead+PreviewTail {
			if !bytes.Equal(p.Data, raw) {
				t.Fatal("small preview duplicated or reordered", size)
			}
		} else if !bytes.Equal(p.Data[:p.HeadBytes], raw[:PreviewHead]) || !bytes.Equal(p.Data[p.HeadBytes:], raw[size-PreviewTail:]) {
			t.Fatal("head/tail mismatch", size)
		}
	}
	if len(responseCopies) != 0 || len(responsePreviews) != 0 {
		t.Fatal("capture slot leaked")
	}
}
func TestResponseCaptureMemoryBound(t *testing.T) {
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	held := make([]*responseCapture, 0, 129)
	for i := 0; i < 129; i++ {
		c := newResponseCapture()
		c.add([]byte("x"), nil)
		if c.fullSlot && cap(c.full) != 64<<10 {
			t.Fatal("small response reserved a full-size buffer", cap(c.full))
		}
		held = append(held, c)
	}
	// Exercise the maximum retained full-copy capacity as well as the small
	// response allocation path. The other collectors only retain previews.
	chunk := make([]byte, 64<<10)
	for _, c := range held {
		if c.fullSlot {
			for c.total < BodyLimit {
				c.add(chunk[:min(len(chunk), BodyLimit-int(c.total))], nil)
			}
			if len(c.full) != BodyLimit || cap(c.full) != BodyLimit {
				t.Fatal("full-copy allocation is not bounded", len(c.full), cap(c.full))
			}
		}
	}
	runtime.ReadMemStats(&after)
	if len(responseCopies) != 4 || len(responsePreviews) != 128 || after.HeapAlloc-before.HeapAlloc > 50<<20 {
		t.Fatal("diagnostic live memory exceeded bound", after.HeapAlloc-before.HeapAlloc)
	}
	t.Logf("129 concurrent collectors: full slots=%d, preview slots=%d, observed heap growth=%d bytes", len(responseCopies), len(responsePreviews), after.HeapAlloc-before.HeapAlloc)
	for _, c := range held {
		c.finish(false)
	}
	if len(responseCopies) != 0 || len(responsePreviews) != 0 {
		t.Fatal("slots leaked")
	}
}
func TestResponseCaptureExhaustionPartialAndDiscard(t *testing.T) {
	var held []*responseCapture
	for i := 0; i < cap(responseCopies); i++ {
		held = append(held, newResponseCapture())
	}
	c := newResponseCapture()
	c.add([]byte("received before disconnect"), io.ErrUnexpectedEOF)
	b, p, eof := c.finish(true)
	if eof || b.State != "capture_busy" || string(p.Data) != "received before disconnect" {
		t.Fatal(b, p, eof)
	}
	for _, c := range held {
		c.finish(false)
	}
	r := New("id", "", "", 1)
	body := r.Body(io.NopCloser(bytes.NewReader([]byte("prefix"))))
	buf := make([]byte, 3)
	body.Read(buf)
	body.Close()
	d := r.Finish("network_error")
	raw, err := Decode(*d.Response)
	if err != nil || string(raw) != "pre" || d.Response.Complete || d.ResponseReadComplete {
		t.Fatal(err, d)
	}
	r = New("success", "", "", 1)
	body = r.Body(io.NopCloser(bytes.NewReader([]byte("success body"))))
	io.Copy(io.Discard, body)
	body.Close()
	d = r.Finish("success")
	if d.Response != nil {
		t.Fatal("successful response archived")
	}
	r.TakeResponse(false)
	if len(responseCopies) != 0 || len(responsePreviews) != 0 {
		t.Fatal("capture slot leaked")
	}
}
func TestResponseCompressionBusyKeepsPreview(t *testing.T) {
	for i := 0; i < cap(compressors); i++ {
		compressors <- struct{}{}
	}
	defer func() {
		for i := 0; i < cap(compressors); i++ {
			<-compressors
		}
	}()
	c := newResponseCapture()
	c.add([]byte("head and tail"), io.EOF)
	b, p, _ := c.finish(true)
	if b.State != "compression_busy" || string(p.Data) != "head and tail" {
		t.Fatal(b, p)
	}
}
