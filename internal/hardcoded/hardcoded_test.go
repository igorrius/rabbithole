package hardcoded

import (
	"strings"
	"testing"
)

func TestNamed(t *testing.T) {
	for _, tt := range []struct {
		name, value string
		want        bool
	}{
		{"dbPassword", "hunter2hunter2", true},
		{"API_KEY", "abc12345", true},
		{"password", "changeme123", false},
		{"password", "short1", false},
		{"token", "letters-only", false}, // the name of a field
		{"tokenLabel", "abc12345", false},
	} {
		got := Named(tt.name, tt.value)
		if (got != "") != tt.want {
			t.Errorf("Named(%s) = %q", tt.name, got)
		}
		if strings.Contains(got, tt.value) {
			t.Errorf("the secret is told: %q", got)
		}
	}
}

func TestValue(t *testing.T) {
	for value, want := range map[string]bool{
		"AKIA" + "ABCDEFGHIJKLMNOP":                true,
		"-----BEGIN RSA " + "PRIVATE KEY-----":     true,
		"postgres://app:s3cr3t@db.corp.net/x":      true,
		"postgres://app:s3cr3t@localhost/x":        false,
		"postgres://app:${password}@db.corp.net/x": false,
		"hello": false,
	} {
		if got := Value(value); (got != "") != want {
			t.Errorf("Value(%s) = %q", value, got)
		}
	}
}

func TestAddress(t *testing.T) {
	for value, want := range map[string]bool{
		"https://api.shop.net/v1":        true,
		"wss://live.shop.net":            true,
		"http://localhost:8080":          false,
		"https://example.com/a":          false,
		"http://www.w3.org/2000/svg":     false,
		"http://orders/v1":               false,
		"see https://api.shop.net, it's": false,
	} {
		if got := Address(value); (got != "") != want {
			t.Errorf("Address(%s) = %q", value, got)
		}
	}
}
