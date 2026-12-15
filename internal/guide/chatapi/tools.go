package chatapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/igorrius/rabbithole/internal/guide"
)

// toolbox holds the tools of rabbithole that one question may use.
type toolbox struct {
	session *mcp.ClientSession
	names   []string
	specs   []toolSpec
}

type toolSpec struct {
	Type     string       `json:"type"`
	Function functionSpec `json:"function"`
}

type functionSpec struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Parameters  any    `json:"parameters"`
}

// bearer adds the token of the tools.
type bearer struct {
	token string
	next  http.RoundTripper
}

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	return b.next.RoundTrip(r)
}

// local never uses a proxy: the tools are on this computer, and nobody else
// may see them or their token.
var local = func() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil
	return t
}()

func openToolbox(ctx context.Context, s guide.ToolServer) (*toolbox, error) {
	session, err := mcp.NewClient(&mcp.Implementation{Name: "rabbithole", Version: "1"}, nil).Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint: s.URL, HTTPClient: &http.Client{Transport: bearer{s.Token, local}}, DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		return nil, err
	}
	b := &toolbox{session: session}
	for t, err := range session.Tools(ctx, nil) {
		if err != nil {
			b.close()
			return nil, err
		}
		if slices.Contains(s.Names, t.Name) {
			b.names = append(b.names, t.Name)
			b.specs = append(b.specs, toolSpec{"function", functionSpec{t.Name, t.Description, t.InputSchema}})
		}
	}
	if len(b.specs) == 0 {
		b.close()
		return nil, errors.New("there are none")
	}
	return b, nil
}

func (b *toolbox) close() { _ = b.session.Close() }

// run returns what to tell the model; its own mistakes are no errors. It
// repairs arguments that cannot be sent back.
func (b *toolbox) run(ctx context.Context, c *toolCall) (string, error) {
	if strings.TrimSpace(c.Function.Arguments) == "" {
		c.Function.Arguments = "{}"
	}
	if !json.Valid([]byte(c.Function.Arguments)) {
		c.Function.Arguments = "{}"
		return "Error: the arguments are not valid JSON", nil
	}
	if !slices.Contains(b.names, c.Function.Name) {
		return "Error: there is no such tool. There are: " + strings.Join(b.names, ", "), nil
	}
	res, err := b.session.CallTool(ctx, &mcp.CallToolParams{Name: c.Function.Name, Arguments: json.RawMessage(c.Function.Arguments)})
	if err != nil {
		return "", err
	}
	var text strings.Builder
	if res.IsError {
		text.WriteString("Error: ")
	}
	for _, part := range res.Content {
		if t, ok := part.(*mcp.TextContent); ok {
			text.WriteString(t.Text)
		}
	}
	return text.String(), nil
}
