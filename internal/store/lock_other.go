//go:build !linux && !darwin

package store

import "errors"

func lockDirectory(string) (func(), error) {
	return nil, errors.New("standalone locking currently supports Linux and macOS")
}
