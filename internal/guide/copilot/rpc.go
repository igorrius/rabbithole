package copilot

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/textproto"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/igorrius/rabbithole/internal/guide"
	"github.com/igorrius/rabbithole/internal/guide/cli"
)

// message of the JSON-RPC the CLI speaks with programs: a request, an answer or a notice.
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

// Versions of the protocol this package knows, see sdk_protocol_version.go in
// https://github.com/github/copilot-sdk.
const oldestProtocol = 3

// longestMessage keeps a broken length from taking all memory.
const longestMessage = 256 << 20

// server is the CLI, serving this program only. It is for one goroutine.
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
func (c *Copilot) start(ctx context.Context, a guide.Access) (*server, error) {
	b, err := c.newBox(a)
	if err != nil {
		return nil, err
	}
	args := []string{"--headless", "--stdio", "--no-auto-update", "--log-level", "none"}
	if a.Method == MethodToken {
		args = append(args, "--auth-token-env", tokenEnv, "--no-auto-login")
	}
	s := &server{ctx: ctx, box: b, cmd: b.command(ctx, c.binary, args...), stderr: &cli.TailBuffer{Max: 2000}, notice: func(message) error { return nil }}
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
	var hello struct {
		Protocol int `json:"protocolVersion"`
	}
	err = s.call("connect", map[string]any{"supportedTaskKinds": []string{}}, &hello)
	if err == nil && hello.Protocol < oldestProtocol {
		err = errors.New("this version of the Copilot CLI is too old; run `copilot update`")
	}
	if err != nil {
		s.close()
		return nil, err
	}
	return s, nil
}

// close ends the CLI. It gets a moment to finish by itself.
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

func (s *server) send(m map[string]any) error {
	m["jsonrpc"] = "2.0"
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if _, err = fmt.Fprintf(s.in, "Content-Length: %d\r\n\r\n%s", len(b), b); err != nil {
		return s.gone(err)
	}
	return nil
}

// read returns the next message. Requests of the CLI are refused here: we have
// offered it nothing to ask us for.
func (s *server) read() (message, error) {
	header, err := textproto.NewReader(s.out).ReadMIMEHeader()
	if err != nil {
		return message{}, s.gone(err)
	}
	n, err := strconv.Atoi(header.Get("Content-Length"))
	if err != nil || n < 0 || n > longestMessage {
		return message{}, s.gone(errors.New("copilot does not speak the expected protocol"))
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(s.out, b); err != nil {
		return message{}, s.gone(err)
	}
	var m message
	if err := json.Unmarshal(b, &m); err != nil {
		return message{}, s.gone(fmt.Errorf("copilot does not speak the expected protocol: %w", err))
	}
	if m.Method != "" && len(m.ID) > 0 {
		return m, s.send(map[string]any{"id": m.ID, "error": rpcError{Code: -32601, Message: "rabbithole does not allow this"}})
	}
	return m, nil
}

// gone explains why the CLI does not talk any more.
func (s *server) gone(err error) error {
	if s.ctx.Err() != nil {
		return s.ctx.Err()
	}
	s.kill()
	_ = s.cmd.Wait() // until its last words are there
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		err = errors.New("copilot ended early")
	}
	if text := strings.TrimSpace(s.stderr.String()); text != "" {
		return fmt.Errorf("%w: %s", err, text)
	}
	return err
}

// ask sends a request and returns its ID.
func (s *server) ask(method string, params any) (string, error) {
	s.last++
	if params == nil {
		params = map[string]any{}
	}
	return strconv.Itoa(s.last), s.send(map[string]any{"id": s.last, "method": method, "params": params})
}

// call asks the CLI and waits for the answer.
func (s *server) call(method string, params, result any) error {
	id, err := s.ask(method, params)
	if err != nil {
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
		if string(m.ID) != id {
			continue
		}
		if m.Error != nil {
			return fmt.Errorf("copilot %s: %w", method, m.Error)
		}
		if result == nil {
			return nil
		}
		if err := json.Unmarshal(m.Result, result); err != nil {
			return fmt.Errorf("copilot %s: %w", method, err)
		}
		return nil
	}
}
