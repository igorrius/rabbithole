// Package modrt runs a module's JavaScript in QuickJS compiled to WASM, on wazero.
//
// The sandbox is the WASM boundary: an instance mounts a directory that does not
// exist as its file system, has no network, environment or process, and no way to
// call rabbithole. It gets JSON and returns JSON. Every call runs under a time limit;
// an instance that ran out of time is dead and must be loaded again.
//
// Derived from internal/modrt of https://github.com/igorrius/homelander-bot
// (Apache License 2.0). Changed: the host API and everything that served it are gone.
package modrt

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/igorrius/qjs"
)

// Shared is one engine for everybody: compiling QuickJS takes half a second, once.
var Shared = sync.OnceValues(New)

// Output gets what the module prints (print, console.log,
// std.out): level is "info" for stdout and "error" for stderr, one line at a
// time.
type Output func(level, line string)

// Limits are an instance's technical guards. Zero fields take the defaults.
type Limits struct {
	Memory  int           // bytes of QuickJS heap; default 32 MiB
	Stack   int           // bytes of stack; default 512 KiB
	Timeout time.Duration // per Load and per Call; default 2 s
}

// Default limits.
const (
	DefaultMemory  = 32 << 20
	DefaultStack   = 512 << 10
	DefaultTimeout = 2 * time.Second
	// MaxCallSize caps the argument and the result of one Call.
	MaxCallSize = 8 << 20
	// MaxSource caps the code of a module.
	MaxSource = 256 << 10
)

func (l Limits) withDefaults() Limits {
	if l.Memory <= 0 {
		l.Memory = DefaultMemory
	}
	if l.Stack <= 0 {
		l.Stack = DefaultStack
	}
	if l.Timeout <= 0 {
		l.Timeout = DefaultTimeout
	}
	return l
}

// Errors of Load and Call.
var (
	// ErrTimeout: the module ran past its time limit; the instance is dead.
	ErrTimeout = errors.New("modrt: the module ran out of time")
	// ErrNoExport: the module does not export the function.
	ErrNoExport = errors.New("modrt: the module does not export this function")
	// ErrDead: the instance timed out or crashed before; load it again.
	ErrDead = errors.New("modrt: the instance is dead")
	// ErrTooLarge: the code, an argument or a result is over its limit.
	ErrTooLarge = errors.New("modrt: too large")
)

// JSError is an exception the module threw, or a syntax error in its source.
type JSError struct {
	Message string // the exception and its stack
}

func (e *JSError) Error() string { return e.Message }

// Engine loads modules. QuickJS always has its std and os objects, so what
// instances mount is a path inside an empty directory of the engine that never
// exists: opening, writing and listing fail, and no module leaves files for another.
type Engine struct {
	root string // the empty directory
	dir  string // root/none: mounted, never created
	warm sync.Once
	werr error
}

// New returns an engine. The QuickJS WASM is compiled on the first Load (about
// half a second), not here.
func New() (*Engine, error) {
	dir, err := os.MkdirTemp("", "rabbithole-modrt-")
	if err != nil {
		return nil, fmt.Errorf("modrt: empty directory: %w", err)
	}
	return &Engine{root: dir, dir: filepath.Join(dir, "none")}, nil
}

// Close removes the engine's directory. Instances must be closed first.
func (e *Engine) Close() error { return os.RemoveAll(e.root) }

// Instance is one loaded module.
type Instance struct {
	mu      sync.Mutex
	rt      *qjs.Runtime
	cancel  context.CancelFunc
	exports *qjs.Value
	limits  Limits
	dead    bool
	memory  atomic.Int64 // WASM memory after the last call
}

// Load evaluates source as an ES module named module.js. Its exports are what
// Call can call.
func (e *Engine) Load(ctx context.Context, source string, out Output, l Limits) (inst *Instance, err error) {
	if len(source) > MaxSource {
		return nil, ErrTooLarge
	}
	l = l.withDefaults()
	// The first runtime compiles the QuickJS WASM, which may take longer
	// than a module's time limit; it is not the module's time.
	e.warm.Do(func() {
		var rt *qjs.Runtime
		rt, e.werr = qjs.New(qjs.Option{CWD: e.dir, Context: context.Background(), CloseOnContextDone: true})
		if e.werr == nil {
			rt.Close()
		}
	})
	if e.werr != nil {
		return nil, fmt.Errorf("modrt: compile the engine: %w", e.werr)
	}
	if out == nil {
		out = func(string, string) {}
	}
	run, cancel := context.WithCancel(context.Background())
	i := &Instance{cancel: cancel, limits: l}
	var timedOut atomic.Bool
	defer context.AfterFunc(ctx, cancel)()
	// The time limit counts the module's own code: making the runtime is
	// not its time, and slow on a busy machine.
	timer := time.AfterFunc(time.Hour, func() { timedOut.Store(true); cancel() })
	defer timer.Stop()
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("modrt: load: %v", p)
		}
		if err != nil {
			if timedOut.Load() {
				err = ErrTimeout
			}
			i.kill()
			inst = nil
		}
	}()
	i.rt, err = qjs.New(qjs.Option{
		CWD:                e.dir, // never the process's directory: the module would read its files
		Context:            run,
		CloseOnContextDone: true, // the time limit; qjs ignores MaxExecutionTime
		MemoryLimit:        l.Memory,
		MaxStackSize:       l.Stack,
		Stdout:             &lineWriter{level: "info", out: out},
		Stderr:             &lineWriter{level: "error", out: out},
	})
	if err != nil {
		return nil, err
	}
	c := i.rt.Context()
	timer.Reset(l.Timeout)
	if v, err := c.Eval("module.js", qjs.Code(source), qjs.TypeModule()); err != nil {
		return nil, &JSError{Message: err.Error()}
	} else if v != nil {
		v.Free()
	}
	// A second module imports the first by name to reach its exports.
	if v, err := c.Eval("exports.js", qjs.Code(`import * as m from "module.js"; globalThis.__exports = m;`), qjs.TypeModule()); err != nil {
		return nil, &JSError{Message: err.Error()}
	} else if v != nil {
		v.Free()
	}
	g := c.Global()
	i.exports = g.GetPropertyStr("__exports")
	if err := eval(c, "cleanup.js", `delete globalThis.__exports;`); err != nil {
		return nil, err
	}
	return i, nil
}

func eval(c *qjs.Context, name, code string) error {
	v, err := c.Eval(name, qjs.Code(code))
	if err != nil {
		return &JSError{Message: err.Error()}
	}
	if v != nil {
		v.Free()
	}
	return nil
}

// Has reports whether the module exports a function named fn.
func (i *Instance) Has(fn string) (ok bool) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.dead {
		return false
	}
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	f := i.exports.GetPropertyStr(fn)
	defer f.Free()
	return f.IsFunction()
}

// Call calls the module's exported function fn with arg (JSON) and returns
// its result as JSON ("null" for undefined). A returned promise is awaited. When ctx ends or the time limit passes,
// the instance is stopped and is dead afterwards.
func (i *Instance) Call(ctx context.Context, fn string, arg json.RawMessage) (out json.RawMessage, err error) {
	if len(arg) > MaxCallSize {
		return nil, ErrTooLarge
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.dead {
		return nil, ErrDead
	}
	var timedOut atomic.Bool
	grown := false
	timer := time.AfterFunc(i.limits.Timeout, func() { timedOut.Store(true); i.cancel() })
	defer timer.Stop()
	stop := context.AfterFunc(ctx, i.cancel)
	defer stop()
	defer func() {
		p := recover()
		switch {
		case timedOut.Load():
			out, err = nil, ErrTimeout
		case ctx.Err() != nil:
			out, err = nil, ctx.Err()
		case p != nil:
			out, err = nil, fmt.Errorf("modrt: %s: %v", fn, p)
		case grown:
		default:
			return
		}
		i.dead = true
		i.kill()
	}()
	c := i.rt.Context()
	f := i.exports.GetPropertyStr(fn)
	defer f.Free()
	if !f.IsFunction() {
		return nil, ErrNoExport
	}
	if len(arg) == 0 {
		arg = json.RawMessage("null")
	}
	a := c.ParseJSON(string(arg))
	defer a.Free()
	this := c.NewUndefined()
	res, err := c.Invoke(f, this, a)
	if err != nil {
		return nil, &JSError{Message: err.Error()}
	}
	if res.IsPromise() {
		res, err = res.Await() // Await consumes the promise
		if err != nil {
			return nil, &JSError{Message: err.Error()}
		}
	}
	defer res.Free()
	if res.IsUndefined() {
		return json.RawMessage("null"), nil
	}
	s, err := res.JSONStringify()
	if err != nil {
		return nil, &JSError{Message: err.Error()}
	}
	if len(s) > MaxCallSize {
		return nil, ErrTooLarge
	}
	if s == "" || s == "undefined" {
		s = "null"
	}
	// A safety net under the limit of QuickJS, which counts only its own heap:
	// an instance whose WASM memory grew past four times the limit is dropped
	// after the call and loaded afresh for the next one.
	size := int64(i.rt.Mem().Size())
	i.memory.Store(size)
	grown = size > 4*int64(i.limits.Memory)
	return json.RawMessage(s), nil
}

// MemoryBytes is the size of the instance's WASM memory (0 when dead). It
// never waits for a call in progress: then it gives the size after the last one.
func (i *Instance) MemoryBytes() int64 {
	if !i.mu.TryLock() {
		return i.memory.Load()
	}
	defer i.mu.Unlock()
	if i.dead || i.rt == nil {
		return 0
	}
	defer func() { _ = recover() }()
	n := int64(i.rt.Mem().Size())
	i.memory.Store(n)
	return n
}

// Dead reports whether the instance must be loaded again.
func (i *Instance) Dead() bool {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.dead
}

// Close frees the instance.
func (i *Instance) Close() {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.dead = true
	i.kill()
}

// kill closes the runtime. The context is cancelled only after that: qjs
// panics on a runtime its context stopped, before it frees the memory.
func (i *Instance) kill() {
	defer i.cancel()
	defer func() { _ = recover() }()
	if i.rt != nil {
		rt := i.rt
		i.rt, i.exports = nil, nil
		rt.Close()
	}
}

// lineWriter hands what a module prints to Output line by line, each cut to
// 2000 bytes, keeping at most one unfinished line.
type lineWriter struct {
	level string
	out   Output
	buf   strings.Builder
}

const maxLine = 2000

func (w *lineWriter) Write(p []byte) (int, error) {
	for _, b := range p {
		if b == '\n' {
			w.flush()
			continue
		}
		if w.buf.Len() < maxLine {
			w.buf.WriteByte(b)
		}
	}
	return len(p), nil
}

func (w *lineWriter) flush() {
	w.out(w.level, w.buf.String())
	w.buf.Reset()
}
