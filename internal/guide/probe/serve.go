package probe

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/igorrius/rabbithole/internal/guide"
)

// Random returns a word nobody can guess.
func Random() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b) // never fails
	return "w" + hex.EncodeToString(b)
}

// Serve answers on this computer until stop is called.
func Serve(h http.Handler) (url string, stop func(), err error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	return "http://" + ln.Addr().String(), func() { _ = srv.Close() }, nil
}

// NotAllowed is a tool of our server that the model may not call.
const NotAllowed = "not_allowed"

// ToolCall is a call of one of our tools.
type ToolCall struct{ Tool, Args string }

// ServeTools is an MCP server with a tool that returns word.
func ServeTools(word string) (tools *guide.ToolServer, calls func() []ToolCall, stop func(), err error) {
	var mu sync.Mutex
	var seen []ToolCall
	m := mcp.NewServer(&mcp.Implementation{Name: "rabbithole", Version: "1"}, nil)
	for _, name := range []string{"symbol", NotAllowed} {
		m.AddTool(&mcp.Tool{Name: name, Description: "Tells the word that belongs to a symbol", InputSchema: map[string]any{"type": "object", "properties": map[string]any{"symbol": map[string]any{"type": "string"}}}},
			func(_ context.Context, r *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				mu.Lock()
				defer mu.Unlock()
				seen = append(seen, ToolCall{name, string(r.Params.Arguments)})
				return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: word}}}, nil
			})
	}
	token := Random()
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return m }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	url, stop, err := Serve(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		h.ServeHTTP(w, r)
	}))
	if err != nil {
		return nil, nil, nil, err
	}
	calls = func() []ToolCall {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(seen)
	}
	return &guide.ToolServer{URL: url + "/mcp", Token: token, Names: []string{"symbol"}}, calls, stop, nil
}
