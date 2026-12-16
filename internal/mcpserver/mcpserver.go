// Package mcpserver offers the code tools to a model over MCP. It is a handler
// of the running rabbithole, because the analysis lives in its memory.
package mcpserver

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/igorrius/rabbithole/internal/codetools"
	"github.com/igorrius/rabbithole/internal/store"
	"github.com/igorrius/rabbithole/internal/workshop"
)

// A result larger than inlineBytes is sent as its beginning and end with a
// handle to the rest: everything sent stays in the conversation and is paid for
// again with every further step of the model.
const (
	inlineBytes = 4 << 10
	headBytes   = 1500
	tailBytes   = 1000
	readBytes   = 8 << 10 // of one output_read

	maxOutput = 1 << 20 // kept of one result
	maxHits   = 30      // of one search

	outputTTL  = 7 * 24 * time.Hour
	outputMax  = 64 << 20 // in total
	answerTTL  = 90 * 24 * time.Hour
	sweepEvery = 100 // saved results
)

// Server is the MCP server of one review.
type Server struct {
	tools   *codetools.Tools
	outputs *store.Store
	handler http.Handler
	names   []string
	// Shops add tools for writing something, offered only to questions about that.
	shops map[string]shop

	mu     sync.Mutex
	tokens map[string]string // the shop, or ""
	saved  int
}

type shop struct {
	handler http.Handler
	names   []string
}

// New returns a server over tools that keeps large results in outputs. shops are
// more tools by name, see Grant.
func New(tools *codetools.Tools, outputs *store.Store, shops map[string][]workshop.Tool) *Server {
	s := &Server{tools: tools, outputs: outputs, tokens: map[string]string{}, shops: map[string]shop{}}
	read := mcp.NewServer(&mcp.Implementation{Name: "rabbithole", Version: "1"}, nil)
	s.names = s.addRead(read)
	s.handler = handlerOf(read)
	for name, more := range shops {
		write := mcp.NewServer(&mcp.Implementation{Name: "rabbithole", Version: "1"}, nil)
		x := shop{names: s.addRead(write)}
		for _, t := range more {
			s.addTool(write, t)
			x.names = append(x.names, t.Name)
		}
		x.handler = handlerOf(write)
		s.shops[name] = x
	}
	return s
}

func handlerOf(m *mcp.Server) http.Handler {
	return mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return m }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
}

func (s *Server) addRead(m *mcp.Server) (names []string) {
	for _, spec := range codetools.Specs {
		names = append(names, spec.Name)
		s.add(m, spec, func(ctx context.Context, in codetools.Input, _ string) (string, error) {
			out, err := s.tools.Call(ctx, spec.Name, in)
			if err != nil {
				return "", err
			}
			return s.shorten(ctx, spec.Name, out), nil
		})
	}
	s.add(m, codetools.Spec{Name: "output_read", Args: []string{"id", "from", "to"},
		Description: "Lines of an earlier result that was too long to be sent whole, by its handle (o_…)."}, s.read)
	s.add(m, codetools.Spec{Name: "output_search", Args: []string{"id", "query"},
		Description: "Lines of an earlier long result that contain a text, ignoring case. Cheaper than reading it."}, s.search)
	return append(names, "output_read", "output_search")
}

// addTool offers a tool of a shop.
func (s *Server) addTool(m *mcp.Server, t workshop.Tool) {
	m.AddTool(&mcp.Tool{Name: t.Name, Description: t.Description, InputSchema: t.Schema}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		text, err := t.Run(ctx, req.Params.Arguments)
		if err != nil {
			text = err.Error()
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s.shorten(ctx, t.Name, text)}}, IsError: err != nil}, nil
	})
}

// ToolNames lists what a model may call; name is that of a shop, or "".
func (s *Server) ToolNames(name string) []string {
	if x, ok := s.shops[name]; ok {
		return x.names
	}
	return s.names
}

var argDocs = map[string][2]string{
	"symbol": {"string", "full symbol ID, or a name such as svc.Service.Create"},
	"path":   {"string", "file path from the repository root"},
	"query":  {"string", "text to look for"},
	"from":   {"integer", "first line, 1-based"},
	"to":     {"integer", "last line"},
	"id":     {"string", "handle of the result, such as o_3f9a1c2b7d"},
}

func (s *Server) add(m *mcp.Server, spec codetools.Spec, run func(ctx context.Context, in codetools.Input, id string) (string, error)) {
	props, required := map[string]any{}, []string{}
	for _, a := range spec.Args {
		if a == "id" || a == "query" {
			required = append(required, a)
		}
		props[a] = map[string]any{"type": argDocs[a][0], "description": argDocs[a][1]}
	}
	m.AddTool(&mcp.Tool{
		Name: spec.Name, Description: spec.Description,
		InputSchema: map[string]any{"type": "object", "properties": props, "required": required},
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var in struct {
			Symbol, Path, Query, ID string
			From, To                int
		}
		text, isErr := "", false
		if err := json.Unmarshal(req.Params.Arguments, &in); err != nil && len(req.Params.Arguments) > 0 {
			text, isErr = "The arguments do not fit: "+err.Error(), true
		} else if text, err = run(ctx, codetools.Input{Symbol: in.Symbol, Path: in.Path, Query: in.Query, From: in.From, To: in.To}, in.ID); err != nil {
			text, isErr = err.Error(), true
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}, IsError: isErr}, nil
	})
}

// Grant returns a token that opens the server until release is called, with the
// tools of a shop if it is named.
func (s *Server) Grant(name string) (token string, release func()) {
	b := make([]byte, 16)
	_, _ = rand.Read(b) // never fails, see crypto/rand
	token = hex.EncodeToString(b)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tokens[token] = name
	return token, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.tokens, token)
	}
}

// Handler serves MCP to holders of a token.
func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		s.mu.Lock()
		name, known := s.tokens[token]
		s.mu.Unlock()
		if !ok || !known {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if x, ok := s.shops[name]; ok {
			x.handler.ServeHTTP(w, r)
			return
		}
		s.handler.ServeHTTP(w, r)
	})
}

// shorten replaces a large result with its ends and a handle. If it cannot be
// kept, the model gets it whole: the store only saves money.
func (s *Server) shorten(ctx context.Context, tool, text string) string {
	if len(text) <= inlineBytes {
		return text
	}
	note := ""
	if len(text) > maxOutput {
		note = fmt.Sprintf(" Only the first %d of %d bytes are kept: ask for something narrower.", maxOutput, len(text))
		text = strings.ToValidUTF8(text[:maxOutput], "")
	}
	s.mu.Lock()
	sweep := s.saved%sweepEvery == 0
	s.saved++
	s.mu.Unlock()
	if sweep {
		_ = s.outputs.Sweep(ctx, outputTTL, outputMax, answerTTL) // next time, then
	}
	id, err := s.outputs.SaveOutput(ctx, tool, text)
	if err != nil {
		return text
	}
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	head, n := 0, 0
	for head < len(lines) && n+len(lines[head]) < headBytes {
		n += len(lines[head]) + 1
		head++
	}
	tail, n := len(lines), 0
	for tail > head && n+len(lines[tail-1]) < tailBytes {
		n += len(lines[tail-1]) + 1
		tail--
	}
	return fmt.Sprintf("[%s: %d bytes, %d lines. Lines %d-%d are left out; get them with output_search or output_read.%s]\n%s\n…\n%s\n",
		id, len(text), len(lines), head+1, tail, note, strings.Join(lines[:head], "\n"), strings.Join(lines[tail:], "\n"))
}

const expired = "There is no such result, or it has expired. Call the tool again."

func (s *Server) read(ctx context.Context, in codetools.Input, id string) (string, error) {
	o, err := s.outputs.Output(ctx, id)
	if err != nil {
		return expired, nil
	}
	lines := strings.Split(strings.TrimSuffix(o.Text, "\n"), "\n")
	from := max(in.From, 1)
	to := in.To
	if to == 0 || to > len(lines) {
		to = len(lines)
	}
	if from > to {
		return fmt.Sprintf("%s has %d lines.", id, len(lines)), nil
	}
	var b strings.Builder
	for n := from; n <= to; n++ {
		line := lines[n-1]
		if b.Len()+len(line) > readBytes {
			if n > from {
				fmt.Fprintf(&b, "… continue from %d\n", n)
				break
			}
			line = strings.ToValidUTF8(line[:readBytes], "") + "…"
		}
		b.WriteString(line + "\n")
	}
	return b.String(), nil
}

// search scans one result; an index would cost far more than it saves here.
func (s *Server) search(ctx context.Context, in codetools.Input, id string) (string, error) {
	query := strings.ToLower(strings.TrimSpace(in.Query))
	if query == "" {
		return "Say what to look for.", nil
	}
	o, err := s.outputs.Output(ctx, id)
	if err != nil {
		return expired, nil
	}
	var b strings.Builder
	hits := 0
	for i, line := range strings.Split(o.Text, "\n") {
		if !strings.Contains(strings.ToLower(line), query) {
			continue
		}
		if hits++; hits > maxHits {
			continue
		}
		if len(line) > 300 {
			line = strings.ToValidUTF8(line[:300], "") + "…"
		}
		fmt.Fprintf(&b, "line %d: %s\n", i+1, line)
	}
	switch {
	case hits == 0:
		return fmt.Sprintf("No line of %s contains %q.", id, in.Query), nil
	case hits > maxHits:
		fmt.Fprintf(&b, "… and %d more lines\n", hits-maxHits)
	}
	return b.String(), nil
}
