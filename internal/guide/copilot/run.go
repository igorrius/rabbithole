package copilot

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/igorrius/rabbithole/internal/guide"
)

// ErrNotIsolated means that the CLI gives the model more than our tools.
var ErrNotIsolated = errors.New("Copilot gives the model more than the tools of rabbithole, so it was stopped") //nolint:staticcheck // begins with a name

const (
	serverName = "rabbithole"
	toolPrefix = serverName + "-" // before our tools, as the model sees them
)

// event is the part of the events of a session that matters here.
type event struct {
	Type string `json:"type"`
	Data struct {
		failure        // of session.error
		Delta   string `json:"deltaContent"`

		// Of assistant.message.
		Content  string            `json:"content"`
		Requests []json.RawMessage `json:"toolRequests"`

		// Of assistant.usage.
		Input  int `json:"inputTokens"` // cached ones included
		Output int `json:"outputTokens"`

		// Of tool.execution_start.
		Tool    string `json:"toolName"`
		Server  string `json:"mcpServerName"`
		MCPTool string `json:"mcpToolName"`

		// Of session.mcp_servers_loaded and session.mcp_server_status_changed.
		Servers    []mcpServer `json:"servers"`
		ServerName string      `json:"serverName"`
		Status     string      `json:"status"`

		// Of permission.requested.
		RequestID  string `json:"requestId"`
		Permission struct {
			Kind   string `json:"kind"`
			Server string `json:"serverName"`
			Tool   string `json:"toolName"`
		} `json:"permissionRequest"`
	} `json:"data"`
}

type mcpServer struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Error  string `json:"error"`
}

// failure is why an answer has failed.
type failure struct {
	Kind    string `json:"errorType"`
	Code    string `json:"errorCode"`
	Message string `json:"message"`
	HTTP    int    `json:"statusCode"`
}

// settings of a session without anything of the CLI or of this computer. They
// follow the "empty mode" of https://github.com/github/copilot-sdk. Several of
// them alone would be enough to keep the model away from files and the terminal;
// a later version may change one.
func settings(id, dir string, r guide.Request) map[string]any {
	p := map[string]any{
		"sessionId": id, "clientName": serverName, "workingDirectory": dir, "streaming": true, "envValueMode": "direct",
		"availableTools": []string{}, "excludedTools": []string{"builtin:*", "custom:*"},
		"requestPermission": true, "permissionMode": "manual",
		"enableConfigDiscovery": false, "enableFileHooks": false, "enableHostHooks": false, "enableHostGitOperations": false,
		"enableSessionStore": false, "enableSkills": false, "enableOnDemandInstructionDiscovery": false, "enableSessionTelemetry": false,
		"skipCustomInstructions": true, "organizationCustomInstructions": "", "customAgentsLocalOnly": true, "includedBuiltinAgents": []string{},
		"isExperimentalMode": false, "coauthorEnabled": false, "manageScheduleEnabled": false, "requestExtensions": false,
		"skipEmbeddingRetrieval": true, "embeddingCacheStorage": "in-memory", "mcpOAuthTokenStorage": "in-memory",
		"memory": map[string]any{"enabled": false}, "programmaticToolCalling": map[string]any{"enabled": false},
		"toolSearch":       map[string]any{"enabled": false},
		"largeOutput":      map[string]any{"enabled": false}, // it would go to a file, which the model cannot read
		"infiniteSessions": map[string]any{"enabled": false},
	}
	if r.System != "" {
		p["systemMessage"] = map[string]any{"mode": "replace", "content": r.System}
	}
	if r.Model != "" {
		p["model"] = r.Model
	}
	if r.Tools != nil {
		var names []string
		for _, n := range r.Tools.Names {
			names = append(names, "mcp:"+toolPrefix+n)
		}
		p["availableTools"] = names
		p["mcpServers"] = map[string]any{serverName: map[string]any{
			"type": "http", "url": r.Tools.URL, "headers": map[string]string{"Authorization": "Bearer " + r.Tools.Token},
			"tools": r.Tools.Names, "deferTools": "never",
		}}
	}
	return p
}

// Run implements guide.Runner.
func (c *Copilot) Run(ctx context.Context, a guide.Access, r guide.Request, on func(guide.Event)) (guide.Answer, error) {
	answer, err := c.run(ctx, a, r, on)
	if ctx.Err() != nil {
		return guide.Answer{Usage: answer.Usage}, ctx.Err()
	}
	if err != nil {
		return guide.Answer{Usage: answer.Usage}, fmt.Errorf("ask Copilot: %w", err)
	}
	return answer, nil
}

func (c *Copilot) run(ctx context.Context, a guide.Access, r guide.Request, on func(guide.Event)) (guide.Answer, error) {
	var answer guide.Answer
	s, err := c.start(ctx, a)
	if err != nil {
		return answer, err
	}
	defer s.close()
	// Whatever goes wrong, nobody waits for the rest of the answer.
	fail := func(err error) (guide.Answer, error) {
		s.kill()
		return answer, err
	}
	id := sessionID()
	conf := settings(id, s.box.dir, r)
	if c.model != nil {
		conf["providers"], conf["models"] = []any{c.model}, []any{map[string]any{"id": r.Model, "provider": c.model["name"], "modelId": r.Model}}
		conf["model"] = c.model["name"].(string) + "/" + r.Model
	} else if err := s.choose(conf, r); err != nil {
		return fail(err)
	}

	var failed *failure
	done := false
	s.notice = func(m message) error {
		var n struct {
			SessionID string `json:"sessionId"`
			Event     event  `json:"event"`
		}
		if m.Method != "session.event" || json.Unmarshal(m.Params, &n) != nil || n.SessionID != id {
			return nil
		}
		e := n.Event
		if err := c.check(e, r.Tools); err != nil {
			return err
		}
		switch e.Type {
		case "permission.requested":
			decision := map[string]any{"kind": "reject"}
			if p := e.Data.Permission; p.Kind == "mcp" && ours(r.Tools, p.Server, p.Tool) {
				decision["kind"] = "approve-once"
			}
			_, err := s.ask("session.permissions.handlePendingPermissionRequest", map[string]any{"sessionId": id, "requestId": e.Data.RequestID, "result": decision})
			return err
		case "assistant.message_delta":
			on(guide.Event{Kind: guide.EventText, Text: e.Data.Delta})
			return nil
		case "tool.execution_start":
			on(guide.Event{Kind: guide.EventTool, Tool: strings.TrimPrefix(cmp.Or(e.Data.MCPTool, e.Data.Tool), toolPrefix)})
			return nil
		case "assistant.message":
			if len(e.Data.Requests) == 0 {
				answer.Text = e.Data.Content
			}
		case "assistant.usage": // after every answer of the model
			answer.Usage.InputTokens += e.Data.Input
			answer.Usage.OutputTokens += e.Data.Output
			answer.Usage.Turns++
		case "session.error":
			failed, done = &e.Data.failure, true
		case "session.idle":
			done = true
		}
		on(guide.Event{Kind: guide.EventAlive})
		return nil
	}
	if err := s.call("session.create", conf, nil); err != nil {
		return fail(explain(failure{Message: err.Error()}))
	}
	// Plugins have no switch of their own in session.create.
	if err := s.call("session.options.update", map[string]any{
		"sessionId": id, "plugins": map[string]any{"installed": []any{}}, "skills": map[string]any{"includedBuiltinSkills": []string{}},
	}, nil); err != nil {
		return fail(err)
	}
	if err := c.checkTools(s, id, r.Tools); err != nil {
		return fail(err)
	}
	if err := s.call("session.send", map[string]any{"sessionId": id, "prompt": r.Prompt}, nil); err != nil {
		return fail(explain(failure{Message: err.Error()}))
	}
	for !done {
		m, err := s.read()
		if err != nil {
			return fail(err)
		}
		if err := s.notice(m); err != nil {
			return fail(err)
		}
	}
	switch {
	case failed != nil:
		return fail(explain(*failed))
	case strings.TrimSpace(answer.Text) == "":
		return fail(errors.New("the answer is empty"))
	}
	s.kill() // it has nothing more to do
	return answer, nil
}

// sessionID returns a random UUID.
func sessionID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b) // never fails
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// choose makes sure that the account has the model. The CLI would silently take another one.
func (s *server) choose(conf map[string]any, r guide.Request) error {
	if err := s.signedIn(); err != nil {
		return err
	}
	if r.Model == "" {
		return nil
	}
	models, err := s.models()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(models, func(m model) bool { return m.ID == r.Model })
	if i < 0 {
		return fmt.Errorf("%w: %s", guide.ErrUnknownModel, r.Model)
	}
	if r.Quick && slices.Contains(models[i].Efforts, "low") {
		conf["reasoningEffort"] = "low"
	}
	return nil
}

func ours(tools *guide.ToolServer, server, tool string) bool {
	return tools != nil && server == serverName && slices.Contains(tools.Names, strings.TrimPrefix(tool, toolPrefix))
}

// checkTools makes sure, before anything is asked, that the model has our tools and no others.
func (c *Copilot) checkTools(s *server, id string, tools *guide.ToolServer) error {
	session := map[string]any{"sessionId": id}
	if err := s.call("session.tools.initializeAndValidate", session, nil); err != nil {
		return err
	}
	var r struct {
		Tools []struct {
			Name   string `json:"name"`
			Server string `json:"mcpServerName"`
			Tool   string `json:"mcpToolName"`
		} `json:"tools"`
	}
	if err := s.call("session.tools.getCurrentMetadata", session, &r); err != nil {
		return err
	}
	found := 0
	for _, t := range r.Tools {
		if ours(tools, t.Server, cmp.Or(t.Tool, t.Name)) {
			found++
		} else if err := c.notOurs("the tool " + t.Name); err != nil {
			return err
		}
	}
	if tools != nil && found < len(tools.Names) {
		return errors.New("copilot could not reach the tools of rabbithole; a company can forbid MCP servers in the settings of Copilot")
	}
	return nil
}

// check fails if an event shows something the model must not have.
func (c *Copilot) check(e event, tools *guide.ToolServer) error {
	d := e.Data
	switch e.Type {
	case "session.mcp_server_status_changed":
		d.Servers = []mcpServer{{Name: d.ServerName, Status: d.Status}}
		fallthrough
	case "session.mcp_servers_loaded":
		for _, m := range d.Servers {
			if m.Name != serverName && m.Status != "disabled" && m.Status != "not_configured" {
				return c.notOurs("the MCP server " + m.Name)
			}
		}
	case "tool.execution_start":
		if !ours(tools, d.Server, cmp.Or(d.MCPTool, d.Tool)) {
			return c.notOurs("a call of " + d.Tool)
		}
	case "permission.requested":
		if p := d.Permission; p.Kind != "mcp" || !ours(tools, p.Server, p.Tool) {
			return c.notOurs("a call of " + p.Kind + " " + p.Tool)
		}
	case "hook.start":
		return c.notOurs("a hook")
	case "skill.invoked", "subagent.started", "external_tool.requested", "workflow.run_started", "tool.user_requested":
		return c.notOurs("a call of " + e.Type)
	}
	return nil
}

// notOurs is the error for something the model must not have.
func (c *Copilot) notOurs(what string) error {
	if c.foreign != nil {
		c.foreign(what)
		return nil
	}
	return fmt.Errorf("%w: %s", ErrNotIsolated, what)
}

// explain turns a failure into an error a person can act on. Some come only as a text.
func explain(f failure) error {
	text := cmp.Or(f.Message, "copilot reported an error without a reason")
	lower := strings.ToLower(text)
	has := func(parts ...string) bool {
		return slices.ContainsFunc(parts, func(p string) bool { return strings.Contains(lower, p) })
	}
	switch {
	case f.Kind == "authentication", f.HTTP == 401, has("not authenticated", "401", "bad credentials", "copilot login"):
		return fmt.Errorf("%w: %s", guide.ErrSignedOut, text)
	case f.Kind == "rate_limit", f.Kind == "quota", f.Kind == "session_limits", f.HTTP == 429, f.HTTP == 402, has("rate limit", "quota"):
		return fmt.Errorf("%w: %s", guide.ErrRateLimited, text)
	case has("model") && has("not available", "not supported", "not found", "unknown model", "does not exist"):
		return fmt.Errorf("%w: %s", guide.ErrUnknownModel, text)
	case f.Kind == "authorization", f.HTTP == 403, has("403", "policy", "forbidden", "not authorized"):
		return fmt.Errorf("GitHub does not let this account use the Copilot CLI. It needs a plan of Copilot, and an organization can turn the CLI off: see https://github.com/settings/copilot (%s)", text)
	}
	return errors.New(text)
}
