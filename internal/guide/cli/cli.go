// Package cli has what providers share that run a program of somebody else.
package cli

import (
	"bytes"
	"strings"
)

// NoProxy adds this computer to a value of NO_PROXY: our tools are here, and a
// proxy must not see them or their token.
func NoProxy(v string) string { return strings.TrimPrefix(v+",127.0.0.1,localhost", ",") }

// TailBuffer keeps the end of what is written to it.
type TailBuffer struct {
	bytes.Buffer
	Max int
}

func (b *TailBuffer) Write(p []byte) (int, error) {
	n, err := b.Buffer.Write(p)
	if extra := b.Len() - b.Max; extra > 0 {
		b.Next(extra)
	}
	return n, err
}
