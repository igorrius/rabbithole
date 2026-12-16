package chatapi

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/igorrius/rabbithole/internal/guide"
)

type chunk struct {
	Error   *apiError `json:"error"`
	Usage   *usage    `json:"usage"`
	Choices []struct {
		Delta struct {
			Content   string           `json:"content"`
			ToolCalls []toolCall       `json:"tool_calls"`
			Reasoning []map[string]any `json:"reasoning_details"`
			Thoughts  string           `json:"reasoning_content"`
		} `json:"delta"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
}

// read collects a reply and reports its text on the way.
func (t *turn) read(r io.Reader, on func(guide.Event), explain func(apiError) error) error {
	br := bufio.NewReader(r) // lines can be long
	for {
		line, err := br.ReadBytes('\n')
		if data, ok := bytes.CutPrefix(line, []byte("data:")); ok {
			data = bytes.TrimSpace(data)
			if string(data) == "[DONE]" {
				break
			}
			var c chunk
			if err := json.Unmarshal(data, &c); err != nil {
				return fmt.Errorf("read the answer: %w", err)
			}
			if c.Error != nil {
				return explain(*c.Error)
			}
			t.add(c, on)
		} else if len(bytes.TrimSpace(line)) > 0 {
			on(guide.Event{Kind: guide.EventAlive}) // a comment
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("the connection was lost: %w", err)
		}
	}
	if t.reason == "" {
		return errors.New("the connection was lost before the answer was complete")
	}
	return nil
}

func (t *turn) add(c chunk, on func(guide.Event)) {
	if c.Usage != nil {
		t.usage = *c.Usage
	}
	said := false
	for _, ch := range c.Choices {
		if ch.FinishReason != "" {
			t.reason = ch.FinishReason
		}
		if ch.Delta.Content != "" {
			said = true
			t.text.WriteString(ch.Delta.Content)
			on(guide.Event{Kind: guide.EventText, Text: ch.Delta.Content})
		}
		t.thoughts.WriteString(ch.Delta.Thoughts)
		for _, d := range ch.Delta.ToolCalls {
			t.addCall(d)
		}
		for _, d := range ch.Delta.Reasoning {
			t.addReasoning(d)
		}
	}
	if !said {
		on(guide.Event{Kind: guide.EventAlive})
	}
}

// addCall joins the pieces of a call, which have the same index. Some servers
// give all calls the same one; then another ID begins another call.
func (t *turn) addCall(d toolCall) {
	i := len(t.calls) - 1
	for i >= 0 && t.calls[i].Index != d.Index {
		i--
	}
	if i < 0 || (d.ID != "" && t.calls[i].ID != "" && d.ID != t.calls[i].ID) {
		d.Type = "function"
		t.calls = append(t.calls, d)
		return
	}
	c := &t.calls[i]
	if d.ID != "" {
		c.ID = d.ID
	}
	if d.Extra != nil {
		c.Extra = d.Extra
	}
	c.Function.Name += d.Function.Name
	c.Function.Arguments += d.Function.Arguments
}

// addReasoning joins the pieces of one block: the model must get its blocks back
// in the order and with the content it has sent them.
func (t *turn) addReasoning(d map[string]any) {
	if n := len(t.reasoning); n > 0 && d["index"] != nil && t.reasoning[n-1]["index"] == d["index"] && t.reasoning[n-1]["type"] == d["type"] {
		last := t.reasoning[n-1]
		for k, v := range d {
			piece, isText := v.(string)
			before, _ := last[k].(string)
			switch {
			case v == nil:
			case isText && (k == "text" || k == "summary" || k == "data"):
				last[k] = before + piece
			default:
				last[k] = v
			}
		}
		return
	}
	t.reasoning = append(t.reasoning, d)
}
