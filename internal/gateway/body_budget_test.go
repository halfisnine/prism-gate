package gateway

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
)

func TestManyUnknownFieldsStayWithinParseReservation(t *testing.T) {
	var b strings.Builder
	b.Grow(8 << 20)
	b.WriteString(`{"model":"public-a"`)
	for i := 0; i < 500000; i++ {
		fmt.Fprintf(&b, `,"f%d":0`, i)
	}
	b.WriteByte('}')
	raw := []byte(b.String())
	b.Reset()
	disk := budget{limit: 128 << 20}
	stored := spool{disk: &disk, dir: t.TempDir(), limit: 8 << 20}
	defer stored.close()
	if _, err := stored.Write(raw); err != nil {
		t.Fatal(err)
	}
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	loaded, err := stored.bytes()
	if err != nil {
		t.Fatal(err)
	}
	fields, _, _, err := parseChat(loaded)
	if err != nil {
		t.Fatal(err)
	}
	rewritten, err := fields.replaceModel("target-a")
	if err != nil {
		t.Fatal(err)
	}
	runtime.GC()
	runtime.ReadMemStats(&after)
	runtime.KeepAlive(loaded)
	runtime.KeepAlive(fields)
	runtime.KeepAlive(rewritten)
	runtime.KeepAlive(raw)
	if after.TotalAlloc-before.TotalAlloc > uint64(len(raw)*3+(128<<10)) {
		t.Fatal("parser allocations exceeded reservation", after.TotalAlloc-before.TotalAlloc)
	}
	stored.close()
	if disk.usage() != 0 {
		t.Fatal("temporary budget leaked")
	}
	t.Logf("body_bytes=%d reserved_bytes=%d retained_heap_delta=%d total_alloc_delta=%d", len(raw), len(raw)*3+(128<<10), int64(after.HeapAlloc)-int64(before.HeapAlloc), after.TotalAlloc-before.TotalAlloc)
}
