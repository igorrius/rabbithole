package mcpserver

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/igorrius/rabbithole/internal/codetools"
	"github.com/igorrius/rabbithole/internal/store"
	"github.com/igorrius/rabbithole/internal/workshop"
)

type bearer string

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+string(b))
	return http.DefaultTransport.RoundTrip(r)
}

func long() []string {
	lines := make([]string, 390)
	for i := range lines {
		lines[i] = "some line of a long file"
	}
	lines[199] = "needleInTheMiddle"
	return lines
}

func setup(t *testing.T) (*Server, *store.Store, func(token string) (*mcp.ClientSession, error)) {
	t.Helper()
	st, _, err := store.Open(filepath.Join(t.TempDir(), "r.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	s := New(&codetools.Tools{
		Read: func(_ context.Context, p string) ([]string, error) {
			switch p {
			case "long.txt":
				return long(), nil
			case "huge.txt":
				lines := make([]string, 400)
				for i := range lines {
					lines[i] = strings.Repeat("x", 10_000)
				}
				return lines, nil
			case "oneline.txt":
				return []string{strings.Repeat("ї", 1<<20)}, nil
			case "short.txt":
				return []string{"hello"}, nil
			}
			return nil, errors.New("no")
		},
		Analysis: func() *codetools.Analysis { return nil },
	}, st, nil)
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	return s, st, func(token string) (*mcp.ClientSession, error) {
		c := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
		cs, err := c.Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: ts.URL, HTTPClient: &http.Client{Transport: bearer(token)}}, nil)
		if err == nil {
			t.Cleanup(func() { _ = cs.Close() })
		}
		return cs, err
	}
}

func call(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) (string, bool) {
	t.Helper()
	res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return res.Content[0].(*mcp.TextContent).Text, res.IsError
}

func TestToolsOverHTTP(t *testing.T) {
	s, _, connect := setup(t)
	token, release := s.Grant("")
	cs, err := connect(token)
	if err != nil {
		t.Fatal(err)
	}
	list, err := cs.ListTools(t.Context(), nil)
	if err != nil || len(list.Tools) != len(s.ToolNames("")) || len(list.Tools) != len(codetools.Specs)+2 {
		t.Fatalf("%d tools, %v", len(list.Tools), err)
	}
	for _, tool := range list.Tools {
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Errorf("%s is not marked as read-only", tool.Name)
		}
	}
	if out, _ := call(t, cs, "file", map[string]any{"path": "short.txt"}); !strings.Contains(out, "1   hello") {
		t.Errorf("file: %s", out)
	}
	if out, isErr := call(t, cs, "symbol", map[string]any{"symbol": "x"}); isErr || !strings.Contains(out, "not ready") {
		t.Errorf("symbol: %v %s", isErr, out)
	}
	release()
	if _, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "change"}); err == nil {
		t.Error("the token works after the question has ended")
	}
}

func TestTokenIsRequired(t *testing.T) {
	s, _, connect := setup(t)
	_, release := s.Grant("")
	defer release()
	for _, token := range []string{"", "wrong"} {
		if _, err := connect(token); err == nil {
			t.Errorf("token %q accepted", token)
		}
	}
}

func TestLargeResultsGoToTheStore(t *testing.T) {
	s, _, connect := setup(t)
	token, release := s.Grant("")
	defer release()
	cs, err := connect(token)
	if err != nil {
		t.Fatal(err)
	}
	out, _ := call(t, cs, "file", map[string]any{"path": "long.txt"})
	if len(out) > 3500 || strings.Contains(out, "needleInTheMiddle") {
		t.Errorf("%d bytes came back", len(out))
	}
	id := out[strings.Index(out, "o_"):][:12]
	for _, want := range []string{"output_read", "long.txt, 390 lines", "1   some line", "390   some line"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %s", want, out)
		}
	}
	found, _ := call(t, cs, "output_search", map[string]any{"id": id, "query": "inthemiddle"})
	if !strings.Contains(found, "line 201") || !strings.Contains(found, "needleInTheMiddle") {
		t.Errorf("search: %s", found)
	}
	part, _ := call(t, cs, "output_read", map[string]any{"id": id, "from": 200, "to": 202})
	if strings.Count(part, "some line") != 2 || !strings.Contains(part, "needleInTheMiddle") {
		t.Errorf("read: %s", part)
	}
	all, _ := call(t, cs, "output_read", map[string]any{"id": id})
	if len(all) > 9000 || !strings.Contains(all, "continue from") {
		t.Errorf("one read returned %d bytes", len(all))
	}
	if out, _ := call(t, cs, "output_search", map[string]any{"id": id, "query": "SOME line"}); strings.Count(out, "\nline ")+1 != 30 || !strings.Contains(out, "359 more lines") {
		t.Errorf("many hits: %s", out[max(0, len(out)-100):])
	}
	for _, tool := range []string{"output_read", "output_search"} {
		if out, isErr := call(t, cs, tool, map[string]any{"id": "o_0000000000", "query": "x"}); isErr || !strings.Contains(out, "expired") {
			t.Errorf("%s of an unknown handle: %v %s", tool, isErr, out)
		}
	}
}

func TestHugeResultIsCapped(t *testing.T) {
	s, _, connect := setup(t)
	token, release := s.Grant("")
	defer release()
	cs, err := connect(token)
	if err != nil {
		t.Fatal(err)
	}
	if out, _ := call(t, cs, "file", map[string]any{"path": "huge.txt"}); !strings.Contains(out, "are kept") || len(out) > 3500 {
		t.Errorf("%d bytes: %.300s", len(out), out)
	}
}

func TestHugeLineIsNotLost(t *testing.T) {
	s, _, connect := setup(t)
	token, release := s.Grant("")
	defer release()
	cs, err := connect(token)
	if err != nil {
		t.Fatal(err)
	}
	out, _ := call(t, cs, "file", map[string]any{"path": "oneline.txt"})
	id := out[strings.Index(out, "o_"):][:12]
	if part, _ := call(t, cs, "output_read", map[string]any{"id": id, "from": 2}); !strings.Contains(part, "їїї") || !utf8.ValidString(part) {
		t.Errorf("%.200q", part)
	}
}

func TestBrokenStoreDoesNotBreakTools(t *testing.T) {
	s, st, connect := setup(t)
	token, release := s.Grant("")
	defer release()
	cs, err := connect(token)
	if err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
	if out, isErr := call(t, cs, "file", map[string]any{"path": "long.txt"}); isErr || !strings.Contains(out, "needleInTheMiddle") {
		t.Errorf("%v, %d bytes", isErr, len(out))
	}
}

// Only questions about modules and rules get the tools for writing them.
func TestWritingToolsNeedTheirOwnToken(t *testing.T) {
	st, _, err := store.Open(filepath.Join(t.TempDir(), "r.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	s := New(&codetools.Tools{}, st, map[string][]workshop.Tool{"module": (&workshop.Workshop{}).Tools(), "rule": (&workshop.RuleShop{}).Tools()})
	for _, shop := range []string{"", "module", "rule"} {
		token, release := s.Grant(shop)
		req := httptest.NewRequest("POST", "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, req)
		body := w.Body.String()
		if w.Code != 200 || !strings.Contains(body, `"find"`) || slices.Contains(s.ToolNames(shop), "find") == false {
			t.Errorf("%q: %d %s", shop, w.Code, body)
		}
		for name, of := range map[string]string{"module_propose": "module", "rule_propose": "rule"} {
			if want := shop == of; strings.Contains(body, `"`+name+`"`) != want || slices.Contains(s.ToolNames(shop), name) != want {
				t.Errorf("%q: %s", shop, body)
			}
		}
		release()
	}
}
