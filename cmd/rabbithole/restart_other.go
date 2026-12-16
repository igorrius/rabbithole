//go:build !unix

package main

import (
	"errors"
	"net"
	"os"
)

const canRestart = false

type handover struct {
	ln    net.Listener
	token string
}

func takeOver() (*handover, error) { return nil, nil }

func restart(string, *os.File, string) error {
	return errors.New("restart: not possible on this system")
}
