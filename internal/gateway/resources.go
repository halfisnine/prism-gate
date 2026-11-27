package gateway

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"
)

var ErrLimit = errors.New("resource limit exceeded")

const memoryThreshold = 64 << 10

type budget struct {
	mu          sync.Mutex
	used, limit int64
}

func (b *budget) take(n int64) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if n < 0 || n > b.limit-b.used {
		return false
	}
	b.used += n
	return true
}
func (b *budget) give(n int64) { b.mu.Lock(); b.used -= n; b.mu.Unlock() }
func (b *budget) usage() int64 { b.mu.Lock(); defer b.mu.Unlock(); return b.used }

type admission struct {
	running, waiting chan struct{}
	wait             time.Duration
}

func (a *admission) acquire(ctx context.Context) (func(), error) {
	select {
	case a.running <- struct{}{}:
		return func() { <-a.running }, nil
	default:
	}
	select {
	case a.waiting <- struct{}{}:
	default:
		return nil, ErrLimit
	}
	defer func() { <-a.waiting }()
	timer := time.NewTimer(a.wait)
	defer timer.Stop()
	select {
	case a.running <- struct{}{}:
		return func() { <-a.running }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-timer.C:
		return nil, ErrLimit
	}
}

// spool keeps at most 64KiB in memory. Disk reservations include all written bytes.
type spool struct {
	memory bytes.Buffer
	file   *os.File
	size   int64
	disk   *budget
	dir    string
	limit  int64
}

func (s *spool) Write(p []byte) (int, error) {
	if int64(len(p)) > s.limit-s.size {
		return 0, ErrLimit
	}
	if s.file == nil && s.size+int64(len(p)) <= memoryThreshold {
		n, err := s.memory.Write(p)
		s.size += int64(n)
		return n, err
	}
	if s.file == nil {
		if !s.disk.take(s.size) {
			return 0, ErrLimit
		}
		if err := os.MkdirAll(s.dir, 0700); err != nil {
			s.disk.give(s.size)
			return 0, err
		}
		file, err := os.CreateTemp(s.dir, "prismgate-body-*")
		if err != nil {
			s.disk.give(s.size)
			return 0, err
		}
		s.file = file
		if _, err = s.file.Write(s.memory.Bytes()); err != nil {
			return 0, err
		}
		s.memory.Reset()
	}
	if !s.disk.take(int64(len(p))) {
		return 0, ErrLimit
	}
	n, err := s.file.Write(p)
	s.disk.give(int64(len(p) - n))
	s.size += int64(n)
	return n, err
}
func (s *spool) reader() (io.Reader, error) {
	if s.file != nil {
		_, err := s.file.Seek(0, 0)
		return s.file, err
	}
	return bytes.NewReader(s.memory.Bytes()), nil
}
func (s *spool) bytes() ([]byte, error) {
	r, err := s.reader()
	if err != nil {
		return nil, err
	}
	out := make([]byte, s.size)
	_, err = io.ReadFull(r, out)
	return out, err
}
func (s *spool) close() {
	if s.file != nil {
		s.file.Close()
		os.Remove(s.file.Name())
		s.disk.give(s.size)
		s.file = nil
	}
	s.size = 0
	s.memory.Reset()
}
func cleanSpools(dir string) error {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() && len(entry.Name()) > 15 && entry.Name()[:15] == "prismgate-body-" {
			if err = os.Remove(filepath.Join(dir, entry.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}
