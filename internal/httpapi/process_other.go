//go:build !linux

package httpapi

import "time"

func processUsage() (*uint64, time.Duration) { return nil, 0 }
