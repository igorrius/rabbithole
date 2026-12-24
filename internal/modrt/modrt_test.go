package modrt

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func load(t *testing.T, source string, l Limits) (*Instance, error) {
	t.Helper()
	e := New()
	i, err := e.Load(t.Context(), source, nil, l)
	t.Cleanup(func() {
		if i != nil {
			i.Close()
		}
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

// A result used to lose its first bytes at some lengths: the engine freed it
// before we read it.
func TestResultOfEveryLengthComesBackWhole(t *testing.T) {
	i, err := load(t, `export function say(n) { return {s: "x".repeat(n)} }`, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	for n := range 600 {
		want := `{"s":"` + strings.Repeat("x", n) + `"}`
		if got, err := i.Call(t.Context(), "say", json.RawMessage(strconv.Itoa(n))); err != nil || string(got) != want {
			t.Fatalf("length %d: %q, %v", n, got, err)
		}
	}
}

func TestResultWithoutJSON(t *testing.T) {
	i, err := load(t, `export function fn() { return () => 1 }
export function cycle() { const o = {}; o.o = o; return o }`, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := i.Call(t.Context(), "fn", nil); err != nil || string(got) != "null" {
		t.Errorf("a function: %s, %v", got, err)
	}
	var js *JSError
	if got, err := i.Call(t.Context(), "cycle", nil); !errors.As(err, &js) {
		t.Errorf("a cycle: %s, %v", got, err)
	}
}

// Arguments and results pass through the memory of the instance; none may stay.
func TestCallsDoNotGrowMemory(t *testing.T) {
	i, err := load(t, `export function echo(x) { return x }`, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	arg, _ := json.Marshal(strings.Repeat("Ввід power ", 2000)) // about 32 KiB
	call := func(n int) {
		t.Helper()
		for range n {
			if _, err := i.Call(t.Context(), "echo", arg); err != nil {
				t.Fatal(err)
			}
		}
	}
	call(20) // the heap settles
	before := i.MemoryBytes()
	call(200)
	if grown := i.MemoryBytes() - before; grown > 1<<20 {
		t.Errorf("the memory grew by %d bytes over 200 calls", grown)
	}
}

// Every run of a module takes an instance of its own, so a closed one must
// give all of its memory back.
func TestClosedInstancesFreeTheirMemory(t *testing.T) {
	e := New()
	run := func(n int) uint64 {
		t.Helper()
		for range n {
			i, err := e.Load(t.Context(), `export function one() { return 1 }`, nil, Limits{})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := i.Call(t.Context(), "one", nil); err != nil {
				t.Fatal(err)
			}
			i.Close()
		}
		runtime.GC()
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return m.HeapAlloc
	}
	before := run(3)
	after := run(20)
	t.Logf("before %d KiB, after %d KiB", before>>10, after>>10)
	if after > before+512<<10 {
		t.Errorf("20 closed instances left %d KiB", (after-before)>>10)
	}
}

// So must one stopped by its time limit.
func TestStoppedInstancesFreeTheirMemory(t *testing.T) {
	e := New()
	run := func(n int) int64 {
		t.Helper()
		for range n {
			i, err := e.Load(t.Context(), `export function spin() { for (;;) {} }`, nil, Limits{Timeout: 50 * time.Millisecond})
			if errors.Is(err, ErrTimeout) {
				continue // a busy machine: stopped while loading
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err := i.Call(t.Context(), "spin", nil); !errors.Is(err, ErrTimeout) {
				t.Fatal(err)
			}
		}
		runtime.GC()
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return int64(m.HeapAlloc)
	}
	before := run(3)
	grown := run(40) - before
	t.Logf("grown by %d KiB", grown>>10)
	if grown > 512<<10 {
		t.Errorf("40 stopped instances left %d KiB", grown>>10)
	}
}

// A module neither writes to the disk nor leaves files for another one, and
// neither does the engine: nobody would remove what it left.
func TestNoFiles(t *testing.T) {
	temp := t.TempDir()
	t.Setenv("TMPDIR", temp)
	t.Chdir(t.TempDir()) // what an engine without a directory of its own could mount
	e := New()
	i, err := e.Load(t.Context(), `export function write() {
  let f = null;
  try { f = std.open("/left.txt", "w") } catch {}
  if (!f) return "refused";
  f.puts("left by a module"); f.close();
  return "written";
}`, nil, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	defer i.Close()
	if got, err := i.Call(t.Context(), "write", nil); err != nil || string(got) != `"refused"` {
		t.Errorf("%s, %v", got, err)
	}
	for _, dir := range []string{temp, "."} {
		if left, err := os.ReadDir(dir); err != nil || len(left) != 0 {
			t.Errorf("left in %s: %v, %v", dir, left, err)
		}
	}
}

func BenchmarkLoadAndCall(b *testing.B) {
	e := New()
	for b.Loop() {
		i, err := e.Load(b.Context(), `export function one() { return 1 }`, nil, Limits{})
		if err != nil {
			b.Fatal(err)
		}
		if _, err := i.Call(b.Context(), "one", nil); err != nil {
			b.Fatal(err)
		}
		i.Close()
	}
}
