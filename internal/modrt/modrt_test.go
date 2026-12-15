package modrt

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func load(t *testing.T, source string, l Limits) (*Instance, error) {
	t.Helper()
	e, err := New()
	if err != nil {
		t.Fatal(err)
	}
	i, err := e.Load(t.Context(), source, nil, l)
	t.Cleanup(func() {
		if i != nil {
			i.Close()
		}
		_ = e.Close()
	})
	return i, err
}

func TestCall(t *testing.T) {
	i, err := load(t, `export function twice(x) { return {n: x.n * 2, name: x.name} }
export async function later() { return "done" }
export function nothing() {}
export function fail() { throw new Error("no such topic") }`, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct{ fn, arg, want string }{{"twice", `{"n":21,"name":"їжак"}`, `{"n":42,"name":"їжак"}`}, {"later", "", `"done"`}, {"nothing", "", "null"}} {
		if got, err := i.Call(t.Context(), tt.fn, json.RawMessage(tt.arg)); err != nil || string(got) != tt.want {
			t.Errorf("%s: %s, %v", tt.fn, got, err)
		}
	}
	var js *JSError
	if _, err := i.Call(t.Context(), "fail", nil); !errors.As(err, &js) || !strings.Contains(js.Message, "no such topic") {
		t.Errorf("thrown: %v", err)
	}
	if _, err := i.Call(t.Context(), "missing", nil); !errors.Is(err, ErrNoExport) {
		t.Errorf("missing: %v", err)
	}
	if _, err := i.Call(t.Context(), "later", nil); err != nil {
		t.Errorf("an exception must not break the instance: %v", err)
	}
}

func TestLimits(t *testing.T) {
	short := Limits{Timeout: 200 * time.Millisecond}
	i, err := load(t, `export function spin() { for (;;) {} }`, short)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := i.Call(t.Context(), "spin", nil); !errors.Is(err, ErrTimeout) || !i.Dead() {
		t.Errorf("endless loop: %v", err)
	}
	if _, err := load(t, `for (;;) {}`, short); !errors.Is(err, ErrTimeout) {
		t.Errorf("endless top level: %v", err)
	}
	i, err = load(t, `export function eat() { const s = []; for (;;) s.push("x".repeat(1 << 20) + s.length) }`, Limits{Memory: 8 << 20})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := i.Call(t.Context(), "eat", nil); err == nil {
		t.Error("memory without a limit")
	}
	i, err = load(t, `export function big() { return "x".repeat(9 << 20) }`, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := i.Call(t.Context(), "big", nil); err == nil {
		t.Error("a result over the limit")
	}
	if _, err := load(t, strings.Repeat(" ", MaxSource+1), Limits{}); !errors.Is(err, ErrTooLarge) {
		t.Errorf("too much code: %v", err)
	}
	if _, err := load(t, `export function (`, Limits{}); err == nil {
		t.Error("a syntax error was accepted")
	}
}

func TestCancel(t *testing.T) {
	i, err := load(t, `export function spin() { for (;;) {} }`, Limits{Timeout: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if _, err := i.Call(ctx, "spin", nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("%v", err)
	}
}

// The code of a module may come from a model that was fooled by a foreign
// branch: there must be nothing to reach.
func TestNothingToReach(t *testing.T) {
	secret := t.TempDir() + "/secret"
	if err := os.WriteFile(secret, []byte("classified"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RABBITHOLE_TEST_SECRET", "classified")
	quoted, _ := json.Marshal([]string{secret, "/etc/passwd", "/etc/hostname", "modrt.go", "../modrt/modrt.go"})
	i, err := load(t, `import * as std from "qjs:std"; import * as os from "qjs:os";
export function look() {
  const seen = [];
  for (const f of `+string(quoted)+`) { try { const s = std.loadFile(f); if (s) seen.push(f) } catch {} }
  try { const [l] = os.readdir("/"); seen.push(...l.filter((n) => n !== "." && n !== "..")) } catch {}
  try { const e = std.getenv("RABBITHOLE_TEST_SECRET"); if (e) seen.push("env " + e) } catch {}
  try { const r = std.popen("id", "r"); if (r && r.readAsString()) seen.push("process") } catch {}
  try { const r = os.exec(["id"]); if (r === 0) seen.push("exec") } catch {}
  for (const n of ["fetch", "XMLHttpRequest", "WebSocket", "process", "require"]) if (typeof globalThis[n] !== "undefined") seen.push(n);
  return seen;
}`, Limits{})
	if err != nil {
		// Without these libraries there is even less to reach; look at the globals only.
		t.Logf("libraries: %v", err)
		if i, err = load(t, `export function look() { return ["fetch","XMLHttpRequest","WebSocket","process","require","std","os"].filter((n) => typeof globalThis[n] !== "undefined") }`, Limits{}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := i.Call(t.Context(), "look", nil)
	if err != nil || string(got) != "[]" {
		t.Errorf("reached %s, %v", got, err)
	}
}
