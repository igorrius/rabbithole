// Package lsp talks to a language server: what a name stands for, who implements
// something, where a name is used. It knows nothing of any language: what to start,
// and with which options, is told by the caller.
package lsp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Position in a file as LSP counts: lines from 0, characters in UTF-16 units.
type Position struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

// Range of text.
type Range struct {
	Start Position `json:"start"`
	End   Position `json:"end"`
}

// Location is a range in a file, by its path on this computer.
type Location struct {
	Path  string
	Range Range
}

// At is a place to ask about.
type At struct {
	Path string // on this computer
	Position
}

// Config says what to start.
type Config struct {
	Command string
	Args    []string
	Env     []string // the whole environment; nothing else is passed on
	Root    string   // the project
	Dir     string   // where to start it; Root if ""
	// Options are sent as initializationOptions.
	Options any
	// Settings answer workspace/configuration, by section; others are null.
	Settings map[string]any
	// Capabilities of the client; none if nil.
	Capabilities any
	// Ready reports whether a notification says that the server can be asked; nil if it
	// can from the start. ReadyTimeout is how long to wait for it; 10 minutes if 0.
	Ready        func(method string, params []byte) bool
	ReadyTimeout time.Duration
	// Parallel is how many questions may wait at once; 64 if 0.
	Parallel int
	// Timeout of one question; 30 s if 0.
	Timeout time.Duration
}

// Client of one server. Its methods are safe for concurrent use.
type Client struct {
	cfg  Config
	cmd  *exec.Cmd
	in   io.WriteCloser
	wmu  sync.Mutex
	next atomic.Int64
	slot chan struct{}

	mu      sync.Mutex
	waiting map[int64]chan reply
	ready   chan struct{} // closed when Ready was true
	done    chan struct{} // closed when the server has stopped
	err     error         // why it stopped
}

type reply struct {
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// ErrStopped is returned once the server is gone.
var ErrStopped = errors.New("the language server has stopped")

// Start runs a server and initializes it.
func Start(ctx context.Context, cfg Config) (*Client, error) {
	if cfg.Parallel <= 0 {
		cfg.Parallel = 64
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 30 * time.Second
	}
	cmd := exec.Command(cfg.Command, cfg.Args...)
	cmd.Dir, cmd.Env = cfg.Root, cfg.Env
	if cfg.Dir != "" {
		cmd.Dir = cfg.Dir
	}
	if cmd.Env == nil {
		cmd.Env = []string{}
	}
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("language server: %w", err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("language server: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start %s: %w", filepath.Base(cfg.Command), err)
	}
	c := &Client{cfg: cfg, cmd: cmd, in: in, slot: make(chan struct{}, cfg.Parallel), waiting: map[int64]chan reply{}, ready: make(chan struct{}), done: make(chan struct{})}
	go c.read(bufio.NewReaderSize(out, 1<<16))
	go func() {
		err := cmd.Wait()
		c.stop(fmt.Errorf("%w: %v", ErrStopped, err))
	}()
	if cfg.Capabilities == nil {
		cfg.Capabilities = map[string]any{}
	}
	init := map[string]any{"processId": nil, "rootUri": URI(cfg.Root), "capabilities": cfg.Capabilities, "initializationOptions": cfg.Options,
		"workspaceFolders": []map[string]string{{"uri": URI(cfg.Root), "name": filepath.Base(cfg.Root)}}}
	if err := c.call(ctx, "initialize", init, nil); err != nil {
		c.Close()
		return nil, fmt.Errorf("initialize %s: %w", filepath.Base(cfg.Command), err)
	}
	if err := c.notify("initialized", map[string]any{}); err != nil {
		c.Close()
		return nil, err
	}
	if err := c.await(ctx); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

// await waits until the server says that it has read the project.
func (c *Client) await(ctx context.Context) error {
	if c.cfg.Ready == nil {
		return nil
	}
	limit := c.cfg.ReadyTimeout
	if limit <= 0 {
		limit = 10 * time.Minute
	}
	timer := time.NewTimer(limit)
	defer timer.Stop()
	select {
	case <-c.ready:
		return nil
	case <-c.done:
		return c.err
	case <-ctx.Done():
		return context.Cause(ctx)
	case <-timer.C:
		return fmt.Errorf("%s has not read the project in %s", filepath.Base(c.cfg.Command), limit)
	}
}

// Close asks the server to end, and ends it if it does not.
func (c *Client) Close() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if c.Alive() {
		_ = c.call(ctx, "shutdown", nil, nil)
		_ = c.notify("exit", nil)
	}
	select {
	case <-c.done:
	case <-ctx.Done():
		_ = c.cmd.Process.Kill()
		<-c.done
	}
}

// Alive reports whether the server still runs.
func (c *Client) Alive() bool {
	select {
	case <-c.done:
		return false
	default:
		return true
	}
}

func (c *Client) stop(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	select {
	case <-c.done:
		return
	default:
	}
	c.err = err
	close(c.done)
	_ = c.in.Close()
}

func (c *Client) write(m any) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	c.wmu.Lock()
	defer c.wmu.Unlock()
	if _, err := fmt.Fprintf(c.in, "Content-Length: %d\r\n\r\n%s", len(b), b); err != nil {
		return fmt.Errorf("%w: %v", ErrStopped, err)
	}
	return nil
}

func (c *Client) notify(method string, params any) error {
	m := map[string]any{"jsonrpc": "2.0", "method": method}
	if params != nil {
		m["params"] = params
	}
	return c.write(m)
}

// call asks one question and waits for the answer.
func (c *Client) call(ctx context.Context, method string, params, result any) error {
	select {
	case c.slot <- struct{}{}:
	case <-ctx.Done():
		return context.Cause(ctx)
	case <-c.done:
		return c.err
	}
	defer func() { <-c.slot }()
	id := c.next.Add(1)
	ch := make(chan reply, 1)
	c.mu.Lock()
	c.waiting[id] = ch
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.waiting, id)
		c.mu.Unlock()
	}()
	m := map[string]any{"jsonrpc": "2.0", "id": id, "method": method}
	if params != nil {
		m["params"] = params
	}
	if err := c.write(m); err != nil {
		return err
	}
	timer := time.NewTimer(c.cfg.Timeout)
	defer timer.Stop()
	select {
	case r := <-ch:
		if r.Error != nil {
			return fmt.Errorf("%s: %s", method, r.Error.Message)
		}
		if result == nil || len(r.Result) == 0 {
			return nil
		}
		return json.Unmarshal(r.Result, result)
	case <-ctx.Done():
		_ = c.notify("$/cancelRequest", map[string]any{"id": id})
		return context.Cause(ctx)
	case <-timer.C:
		_ = c.notify("$/cancelRequest", map[string]any{"id": id})
		return fmt.Errorf("%s: no answer in %s", method, c.cfg.Timeout)
	case <-c.done:
		return c.err
	}
}

// answer is what the server gets when it asks something.
func (c *Client) answer(method string, params []byte) any {
	var p struct{ Items []struct{ Section string } }
	if method != "workspace/configuration" || c.cfg.Settings == nil || json.Unmarshal(params, &p) != nil {
		return nil
	}
	out := make([]any, len(p.Items))
	for i, item := range p.Items {
		out[i] = c.cfg.Settings[item.Section]
	}
	return out
}

// maxMessage is the largest message read; larger ones mean a broken server.
const maxMessage = 256 << 20

func (c *Client) read(r *bufio.Reader) {
	ready := false
	for {
		n := -1
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				c.stop(fmt.Errorf("%w: %v", ErrStopped, err))
				return
			}
			line = strings.TrimSpace(line)
			if line == "" {
				break
			}
			if k, v, ok := strings.Cut(line, ":"); ok && strings.EqualFold(k, "Content-Length") {
				n, _ = strconv.Atoi(strings.TrimSpace(v))
			}
		}
		if n < 0 || n > maxMessage {
			c.stop(fmt.Errorf("%w: a message of %d bytes", ErrStopped, n))
			_ = c.cmd.Process.Kill()
			return
		}
		body := make([]byte, n)
		if _, err := io.ReadFull(r, body); err != nil {
			c.stop(fmt.Errorf("%w: %v", ErrStopped, err))
			return
		}
		var m struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
			reply
		}
		if json.Unmarshal(body, &m) != nil {
			continue
		}
		switch {
		case m.Method != "" && len(m.ID) == 0:
			if c.cfg.Ready != nil && !ready && c.cfg.Ready(m.Method, m.Params) {
				ready = true
				close(c.ready)
			}
		case m.Method != "" && len(m.ID) > 0: // the server asks: we have only settings to give
			_ = c.write(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": c.answer(m.Method, m.Params)})
		case m.Method == "" && len(m.ID) > 0:
			id, err := strconv.ParseInt(string(m.ID), 10, 64)
			if err != nil {
				continue
			}
			c.mu.Lock()
			ch := c.waiting[id]
			c.mu.Unlock()
			if ch != nil {
				ch <- m.reply
			}
		}
	}
}

// URI of a file.
func URI(path string) string {
	return (&url.URL{Scheme: "file", Path: filepath.ToSlash(path)}).String()
}

// PathOf returns the file of a URI, or "" for another scheme.
func PathOf(uri string) string {
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "file" {
		return ""
	}
	return filepath.FromSlash(u.Path)
}

type textDocument struct {
	URI string `json:"uri"`
}

type wireLocation struct {
	URI       string `json:"uri"`
	TargetURI string `json:"targetUri"`
	Range     Range  `json:"range"`
	// Of a LocationLink: the name of what it leads to.
	TargetSelection *Range `json:"targetSelectionRange"`
}

func (w wireLocation) location() Location {
	if w.TargetURI != "" {
		r := w.Range
		if w.TargetSelection != nil {
			r = *w.TargetSelection
		}
		return Location{Path: PathOf(w.TargetURI), Range: r}
	}
	return Location{Path: PathOf(w.URI), Range: w.Range}
}

// locations reads one location, a list of them, or none.
func locations(raw json.RawMessage) []Location {
	var list []wireLocation
	if json.Unmarshal(raw, &list) != nil {
		var one wireLocation
		if json.Unmarshal(raw, &one) != nil || (one.URI == "" && one.TargetURI == "") {
			return nil
		}
		list = []wireLocation{one}
	}
	out := make([]Location, 0, len(list))
	for _, w := range list {
		if l := w.location(); l.Path != "" {
			out = append(out, l)
		}
	}
	return out
}

func (c *Client) where(ctx context.Context, method string, at At, more map[string]any) ([]Location, error) {
	params := map[string]any{"textDocument": textDocument{URI(at.Path)}, "position": at.Position}
	for k, v := range more {
		params[k] = v
	}
	var raw json.RawMessage
	if err := c.call(ctx, method, params, &raw); err != nil {
		return nil, err
	}
	return locations(raw), nil
}

// Definition says what a name stands for. It may be several places, or none.
func (c *Client) Definition(ctx context.Context, at At) ([]Location, error) {
	return c.where(ctx, "textDocument/definition", at, nil)
}

// Implementations of an interface or of its method.
func (c *Client) Implementations(ctx context.Context, at At) ([]Location, error) {
	return c.where(ctx, "textDocument/implementation", at, nil)
}

// References are the places that use the name; its declaration is left out.
func (c *Client) References(ctx context.Context, at At) ([]Location, error) {
	return c.where(ctx, "textDocument/references", at, map[string]any{"context": map[string]bool{"includeDeclaration": false}})
}

// Highlights are the places of the same file that name the same.
func (c *Client) Highlights(ctx context.Context, at At) ([]Range, error) {
	params := map[string]any{"textDocument": textDocument{URI(at.Path)}, "position": at.Position}
	var list []struct {
		Range Range `json:"range"`
	}
	if err := c.call(ctx, "textDocument/documentHighlight", params, &list); err != nil {
		return nil, err
	}
	out := make([]Range, 0, len(list))
	for _, h := range list {
		out = append(out, h.Range)
	}
	return out, nil
}

// Many asks one question about many places at once. Answers are in the order of the
// places; a question that failed has no answer, and the first error is returned.
func Many(ctx context.Context, places []At, ask func(context.Context, At) ([]Location, error)) ([][]Location, error) {
	out := make([][]Location, len(places))
	var first error
	var once sync.Once
	var wg sync.WaitGroup
	for i, at := range places {
		wg.Go(func() {
			list, err := ask(ctx, at)
			if err != nil {
				once.Do(func() { first = err })
				return
			}
			out[i] = list
		})
	}
	wg.Wait()
	return out, first
}
