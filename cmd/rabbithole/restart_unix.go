//go:build unix

package main

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"syscall"
)

// handoverEnv names the file descriptors a process leaves to the one that takes its
// place: the listening socket, and a pipe with the token. The token itself is not in
// the environment, where child processes would see it.
const handoverEnv = "RABBITHOLE_HANDOVER"

const canRestart = true

// handover is what stays the same when rabbithole is started again, so that the open
// pages go on working.
type handover struct {
	ln    net.Listener
	token string
}

// takeOver returns what the previous process has left, or nil.
func takeOver() (*handover, error) {
	env := os.Getenv(handoverEnv)
	if env == "" {
		return nil, nil
	}
	if err := os.Unsetenv(handoverEnv); err != nil {
		return nil, fmt.Errorf("take over: %w", err)
	}
	a, b, _ := strings.Cut(env, ",")
	sock, err1 := strconv.Atoi(a)
	pipe, err2 := strconv.Atoi(b)
	if err1 != nil || err2 != nil || sock < 3 || pipe < 3 {
		return nil, fmt.Errorf("take over: unexpected %s", handoverEnv)
	}
	syscall.CloseOnExec(sock)
	syscall.CloseOnExec(pipe)
	pf := os.NewFile(uintptr(pipe), "handover")
	defer func() { _ = pf.Close() }()
	h := &handover{}
	if err := json.NewDecoder(pf).Decode(&h.token); err != nil || h.token == "" {
		return nil, fmt.Errorf("take over: no token: %w", err)
	}
	sf := os.NewFile(uintptr(sock), "listener")
	defer func() { _ = sf.Close() }() // FileListener makes a copy
	var err error
	if h.ln, err = net.FileListener(sf); err != nil {
		return nil, fmt.Errorf("take over: %w", err)
	}
	return h, nil
}

// restart replaces this process with exe, started with the same arguments. Until it is
// ready, connections to the socket wait. It returns only if that fails.
func restart(exe string, sock *os.File, token string) error {
	// Copies made by Dup stay open in the new program.
	s, err := syscall.Dup(int(sock.Fd()))
	if err != nil {
		return fmt.Errorf("restart: %w", err)
	}
	r, w, err := os.Pipe()
	if err != nil {
		return fmt.Errorf("restart: %w", err)
	}
	if err := json.NewEncoder(w).Encode(token); err != nil { // fits into the pipe
		return fmt.Errorf("restart: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("restart: %w", err)
	}
	p, err := syscall.Dup(int(r.Fd()))
	if err != nil {
		return fmt.Errorf("restart: %w", err)
	}
	args := append([]string{exe}, os.Args[1:]...)
	env := append(os.Environ(), fmt.Sprintf("%s=%d,%d", handoverEnv, s, p))
	return fmt.Errorf("restart %s: %w", exe, syscall.Exec(exe, args, env))
}
