package guide

import (
	"strings"
	"testing"
)

func TestParseURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://API.Example.com/v1/":  "https://api.example.com/v1",
		" api.example.com ":            "https://api.example.com",
		"http://localhost:11434/v1":    "http://localhost:11434/v1",
		"http://127.0.0.1:1234":        "http://127.0.0.1:1234",
		"http://[::1]:1234/v1":         "http://[::1]:1234/v1",
		"https://example.com:8443/A/b": "https://example.com:8443/A/b",
	} {
		if got, err := ParseURL(in); got != want || err != nil {
			t.Errorf("%q = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{
		"", "https://", "ftp://example.com", "http://example.com/v1", "http://localhost.example.com", "http://192.168.0.5:11434",
		"https://me:sekret@example.com", "https://example.com/v1?key=sekret", "https://example.com/#sekret", "https://exa mple.com",
	} {
		got, err := ParseURL(in)
		if err == nil || strings.Contains(err.Error(), "sekret") {
			t.Errorf("%q = %q, %v", in, got, err)
		}
	}
}

func TestValidModel(t *testing.T) {
	for _, m := range []string{"opus", "claude-opus-5-5[1m]", "~anthropic/claude-fable-latest", "us.anthropic.claude-x-v1:0", "llama3.2:3b"} {
		if !ValidModel(m) {
			t.Errorf("%q is refused", m)
		}
	}
	for _, m := range []string{"", "--mcp-config=x", "a b", "a\nb", strings.Repeat("m", 300)} {
		if ValidModel(m) {
			t.Errorf("%q is accepted", m)
		}
	}
}
