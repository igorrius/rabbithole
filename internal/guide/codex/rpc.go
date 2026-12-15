package codex

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"time"

	"github.com/igorrius/rabbithole/internal/guide"
	"github.com/igorrius/rabbithole/internal/guide/cli"
)

// message is a line of `codex app-server`: a request, an answer or a notice.
type message struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *rpcError) Error() string { return e.Message }

// server is a running `codex app-server`. It is for one goroutine.
type server struct {
	ctx    context.Context
	box    *box
	cmd    *exec.Cmd
	in     io.WriteCloser
	out    *bufio.Reader
	stderr *cli.TailBuffer
	last   int
	// notice gets what comes while an answer is awaited; an error ends the wait.
	notice func(message) error
}

// start runs the CLI and greets it. The caller has to close the server.
func (c *Codex) start(ctx context.Context, a guide.Access, tools *guide.ToolServer) (*server, error) {
	b, err := c.newBox(a, tools)
	if err != nil {
		return nil, err
	}
	s := &server{ctx: ctx, box: b, cmd: b.command(ctx, c.binary, "app-server"), stderr: &cli.TailBuffer{Max: 2000}, notice: func(message) error { return nil }}
	s.cmd.Stderr = s.stderr
	in, err := s.cmd.StdinPipe()
	if err != nil {
		b.remove()
		return nil, err
	}
	out, err := s.cmd.StdoutPipe()
	if err != nil {
		b.remove()
		return nil, err
	}
	s.in, s.out = in, bufio.NewReader(out)
	if err := s.cmd.Start(); err != nil {
		b.remove()
		if notInstalled(err) {
			return nil, fmt.Errorf("%w. %s", guide.ErrNotInstalled, getIt)
		}
		return nil, err
	}
	err = s.call("initialize", map[string]any{
		"clientInfo":   map[string]any{"name": serverName, "title": serverName, "version": "1"},
		"capabilities": map[string]any{"experimentalApi": true}, // for environments, see Run
	}, nil)
	if err == nil {
		err = s.send(map[string]any{"method": "initialized"})
	}
	if err != nil {
		s.close()
		return nil, err
	}
	return s, nil
}

// close ends the CLI. It gets a moment to finish writing, for example new tokens.
func (s *server) close() {
	s.in.Close()
	late := time.AfterFunc(2*time.Second, func() { _ = s.cmd.Cancel() })
	defer late.Stop()
	_, _ = io.Copy(io.Discard, s.out)
	_ = s.cmd.Wait()
	s.box.remove()
}

// kill ends the CLI at once: it must not go on.
func (s *server) kill() { _ = s.cmd.Cancel() }

func (s *server) send(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if _, err = s.in.Write(append(b, '\n')); err != nil {
		return s.gone(err)
	}
	return nil
}

// read returns the next message. Requests of the CLI are refused here: all of
// them ask for a permission, or for something only a person can give.
func (s *server) read() (message, error) {
	for {
		line, err := s.out.ReadBytes('\n')
		if err != nil {
			return message{}, s.gone(err)
		}
		var m message
		if json.Unmarshal(line, &m) != nil {
			continue
		}
		if m.Method != "" && len(m.ID) > 0 {
			if err := s.send(map[string]any{"id": m.ID, "error": rpcError{Code: -32601, Message: "rabbithole does not allow this"}}); err != nil {
				return message{}, err
			}
		}
		return m, nil
	}
}

// gone explains why the CLI does not talk any more.
func (s *server) gone(err error) error {
	if s.ctx.Err() != nil {
		return s.ctx.Err()
	}
	s.kill()
	_ = s.cmd.Wait() // until its last words are there
	if errors.Is(err, io.EOF) {
		err = errors.New("codex ended early")
	}
	if text := strings.TrimSpace(s.stderr.String()); text != "" {
		return fmt.Errorf("%w: %s", err, text)
	}
	return err
}

// call asks the CLI and waits for the answer.
func (s *server) call(method string, params, result any) error {
	s.last++
	id := s.last
	if params == nil {
		params = map[string]any{}
	}
	if err := s.send(map[string]any{"id": id, "method": method, "params": params}); err != nil {
		return err
	}
	for {
		m, err := s.read()
		if err != nil {
			return err
		}
		if m.Method != "" {
			if err := s.notice(m); err != nil {
				return err
			}
			continue
		}
		if string(m.ID) != fmt.Sprint(id) {
			continue
		}
		if m.Error != nil {
			return fmt.Errorf("codex %s: %w", method, m.Error)
		}
		if result == nil {
			return nil
		}
		if err := json.Unmarshal(m.Result, result); err != nil {
			return fmt.Errorf("codex %s: %w", method, err)
		}
		return nil
	}
}
