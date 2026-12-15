//go:build !unix

package config

import "sync"

var mu sync.Mutex

// locked keeps changes made by this process apart. Files are replaced whole, so
// at worst the last of two processes wins.
func locked(_ string, f func() error) error {
	mu.Lock()
	defer mu.Unlock()
	return f()
}
