package guidetest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/igorrius/rabbithole/internal/guide"
)

const toolToken = "tool-secret"

// Tools serves Tool, and another tool that is not offered to the model, over MCP.
// call gets the name of the tool and its arguments as JSON.
func Tools(t *testing.T, call func(tool, args string) string) *guide.ToolServer {
	t.Helper()
	m := mcp.NewServer(&mcp.Implementation{Name: "guidetest", Version: "1"}, nil)
	for _, name := range []string{Tool, "not_offered"} {
		m.AddTool(&mcp.Tool{Name: name, Description: "About " + name, InputSchema: map[string]any{"type": "object", "properties": map[string]any{"symbol": map[string]any{"type": "string"}}}},
			func(_ context.Context, r *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: call(name, string(r.Params.Arguments))}}}, nil
			})
	}
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return m }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+toolToken {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return &guide.ToolServer{URL: srv.URL + "/mcp", Token: toolToken, Names: []string{Tool}}
}
