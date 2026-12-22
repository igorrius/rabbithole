package lsp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The test binary is also a fake server, when started with FAKE_LSP set.
func TestMain(m *testing.M) {
	if mode := os.Getenv("FAKE_LSP"); mode != "" {
		fake(mode)
		return
	}
	os.Exit(m.Run())
}

func fake(mode string) {
	r := bufio.NewReader(os.Stdin)
	send := func(m map[string]any) {
		b, _ := json.Marshal(m)
		fmt.Printf("Content-Length: %d\r\n\r\n%s", len(b), b)
	}
	for {
		n := 0
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			if line = strings.TrimSpace(line); line == "" {
				break
			}
			if v, ok := strings.CutPrefix(line, "Content-Length: "); ok {
				n, _ = strconv.Atoi(v)
			}
		}
		body := make([]byte, n)
		if _, err := io.ReadFull(r, body); err != nil {
			return
		}
		var m struct {
			ID     *int64          `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		_ = json.Unmarshal(body, &m)
		if m.ID == nil {
			if m.Method == "exit" {
				os.Exit(0)
			}
			continue
		}
		switch {
		case m.Method == "initialize":
			send(map[string]any{"jsonrpc": "2.0", "method": "window/logMessage", "params": map[string]any{"message": "hello"}})
			send(map[string]any{"jsonrpc": "2.0", "id": 99, "method": "client/registerCapability", "params": map[string]any{}})
			send(map[string]any{"jsonrpc": "2.0", "id": *m.ID, "result": map[string]any{"capabilities": map[string]any{}, "env": os.Environ()}})
		case mode == "crash" && m.Method == "textDocument/definition":
			os.Exit(3)
		case mode == "hang" && m.Method == "textDocument/definition":
		case mode == "garbage" && m.Method == "textDocument/definition":
			fmt.Print("Content-Length: 999999999999\r\n\r\n")
		case m.Method == "textDocument/definition":
			var p struct {
				Position Position `json:"position"`
			}
			_ = json.Unmarshal(m.Params, &p)
			switch p.Position.Line {
			case 0: // nothing
				send(map[string]any{"jsonrpc": "2.0", "id": *m.ID, "result": nil})
			case 1: // a link
				send(map[string]any{"jsonrpc": "2.0", "id": *m.ID, "result": []map[string]any{{"targetUri": "file:///p/b.ts", "targetRange": Range{End: Position{9, 0}}, "targetSelectionRange": Range{Start: Position{2, 16}}}}})
			default: // the same line, later
				send(map[string]any{"jsonrpc": "2.0", "id": *m.ID, "result": map[string]any{"uri": "file:///p/a%20b.ts", "range": Range{Start: Position{p.Position.Line, p.Position.Character + 1}}}})
			}
		case m.Method == "shutdown":
			send(map[string]any{"jsonrpc": "2.0", "id": *m.ID, "result": nil})
		default:
			send(map[string]any{"jsonrpc": "2.0", "id": *m.ID, "error": map[string]any{"code": -32601, "message": "unknown " + m.Method}})
		}
	}
}

func start(t *testing.T, mode string) *Client {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	c, err := Start(t.Context(), Config{Command: self, Env: []string{"FAKE_LSP=" + mode}, Root: t.TempDir(), Timeout: 2 * time.Second, Parallel: 4})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c
}

func TestAnswers(t *testing.T) {
	c := start(t, "ok")
	places := []At{{"/p/a.ts", Position{0, 1}}, {"/p/a.ts", Position{1, 1}}}
	for i := range 40 {
		places = append(places, At{"/p/a.ts", Position{5 + i, 3}})
	}
	got, err := Many(t.Context(), places, c.Definition)
	if err != nil {
		t.Fatal(err)
	}
	if len(got[0]) != 0 {
		t.Errorf("nothing is an answer: %+v", got[0])
	}
	if want := (Location{Path: "/p/b.ts", Range: Range{Start: Position{2, 16}}}); len(got[1]) != 1 || got[1][0] != want {
		t.Errorf("link: %+v", got[1])
	}
	for i := range 40 {
		if l := got[2+i]; len(l) != 1 || l[0].Path != "/p/a b.ts" || l[0].Range.Start != (Position{5 + i, 4}) {
			t.Fatalf("%d: %+v", i, l)
		}
	}
	if _, err := c.Implementations(t.Context(), places[0]); err == nil || !strings.Contains(err.Error(), "unknown") {
		t.Errorf("an error of the server: %v", err)
	}
}

func TestNothingElseOfTheEnvironment(t *testing.T) {
	t.Setenv("SECRET_TOKEN", "x")
	self, _ := os.Executable()
	c, err := Start(t.Context(), Config{Command: self, Env: []string{"FAKE_LSP=ok"}, Root: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	// The fake has said its environment in the answer to initialize; ask again to see it.
	var r struct {
		Env []string `json:"env"`
	}
	if err := c.call(t.Context(), "initialize", map[string]any{}, &r); err != nil {
		t.Fatal(err)
	}
	for _, e := range r.Env {
		if strings.HasPrefix(e, "SECRET_TOKEN") {
			t.Error("the server sees the environment of rabbithole")
		}
	}
}

func TestBrokenServers(t *testing.T) {
	at := At{"/p/a.ts", Position{3, 0}}
	for _, mode := range []string{"crash", "hang", "garbage"} {
		t.Run(mode, func(t *testing.T) {
			c := start(t, mode)
			began := time.Now()
			_, err := c.Definition(t.Context(), at)
			if err == nil || time.Since(began) > 5*time.Second {
				t.Fatalf("%v after %s", err, time.Since(began))
			}
			if mode != "hang" {
				if !errors.Is(err, ErrStopped) || c.Alive() {
					t.Errorf("%v", err)
				}
				if _, err := c.Definition(t.Context(), at); !errors.Is(err, ErrStopped) {
					t.Errorf("after the end: %v", err)
				}
			}
		})
	}
	if _, err := Start(context.Background(), Config{Command: "/no/such/server", Root: t.TempDir()}); err == nil {
		t.Error("a missing server has started")
	}
}

func TestCancel(t *testing.T) {
	c := start(t, "hang")
	ctx, cancel := context.WithCancel(t.Context())
	go func() { time.Sleep(50 * time.Millisecond); cancel() }()
	if _, err := c.Definition(ctx, At{"/p/a.ts", Position{3, 0}}); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
}

func TestColumns(t *testing.T) {
	line := "  x := \"їжак😀\" + y"
	for col, ch := range map[int]int{1: 0, 3: 2, 9: 8, 11: 9, 17: 12, 21: 14} {
		if got := Character(line, col); got != ch {
			t.Errorf("Character(%d) = %d, want %d", col, got, ch)
		}
		if got := Column(line, ch); got != col {
			t.Errorf("Column(%d) = %d, want %d", ch, got, col)
		}
	}
	if Column("ab", 9) != 3 {
		t.Error("past the end")
	}
	if p := PathOf(URI("/a b/ї.ts")); p != "/a b/ї.ts" {
		t.Error(p)
	}
}

func TestWaitsUntilReady(t *testing.T) {
	self, _ := os.Executable()
	cfg := Config{Command: self, Env: []string{"FAKE_LSP=ok"}, Root: t.TempDir(), ReadyTimeout: 5 * time.Second}
	cfg.Ready = func(method string, params []byte) bool {
		return method == "window/logMessage" && strings.Contains(string(params), "hello")
	}
	c, err := Start(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	cfg.Ready, cfg.ReadyTimeout = func(string, []byte) bool { return false }, 50*time.Millisecond
	if _, err := Start(t.Context(), cfg); err == nil || !strings.Contains(err.Error(), "has not read") {
		t.Error(err)
	}
}

func TestSettings(t *testing.T) {
	c := &Client{cfg: Config{Settings: map[string]any{"projects.restore": false}}}
	b, _ := json.Marshal(c.answer("workspace/configuration", []byte(`{"items":[{"section":"other"},{"section":"projects.restore"}]}`)))
	if string(b) != "[null,false]" {
		t.Errorf("%s", b)
	}
	if got := c.answer("client/registerCapability", []byte(`{}`)); got != nil {
		t.Errorf("%v", got)
	}
}
