//go:build linux

package httpapi

import (
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func processUsage() (*uint64, time.Duration) {
	var rss *uint64
	if raw, err := os.ReadFile("/proc/self/statm"); err == nil {
		fields := strings.Fields(string(raw))
		if len(fields) > 1 {
			if pages, e := strconv.ParseUint(fields[1], 10, 64); e == nil {
				value := pages * uint64(os.Getpagesize())
				rss = &value
			}
		}
	}
	var r syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &r) != nil {
		return rss, 0
	}
	return rss, time.Duration(r.Utime.Sec+r.Stime.Sec)*time.Second + time.Duration(r.Utime.Usec+r.Stime.Usec)*time.Microsecond
}
