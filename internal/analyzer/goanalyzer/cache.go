package goanalyzer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/mod/modfile"
	"golang.org/x/tools/go/packages"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/codeindex"
)

// Store keeps packed results of Load. The key says everything a result depends on.
type Store interface {
	Analysis(ctx context.Context, key string) (data []byte, ok bool, err error)
	SaveAnalysis(ctx context.Context, key string, data []byte) error
}

// Cache lets Load reuse the result of an earlier run. It is never required: when
// something goes wrong, the code is analyzed as without it.
type Cache struct {
	Store   Store
	Refresh bool        // do not read, only replace
	Warn    func(error) // may be nil
}

func (c *Cache) warn(err error) {
	if c.Warn != nil && err != nil {
		c.Warn(err)
	}
}

// errNoPackages is the normal outcome for a module without Go files.
var errNoPackages = errors.New("no packages")

// reuse restores the result of an earlier run on the same code.
func (a *Analyzer) reuse(ctx context.Context, src analyzer.Source) (analyzer.Status, bool) {
	a.key = ""
	ts, ok := src.(analyzer.TreeSource)
	if a.Cache == nil || !ok {
		return analyzer.Status{}, false
	}
	key, err := a.cacheKey(ctx, ts)
	if err != nil {
		if ctx.Err() == nil {
			a.Cache.warn(fmt.Errorf("the code index will not be saved: %w", err))
		}
		return analyzer.Status{}, false
	}
	a.key = key
	if key == "" || a.Cache.Refresh {
		return analyzer.Status{}, false
	}
	data, ok, err := a.Cache.Store.Analysis(ctx, key)
	if err == nil && !ok {
		return analyzer.Status{}, false
	}
	var st analyzer.Status
	if err == nil {
		var ix *codeindex.Index
		if ix, err = codeindex.Decode(data); err == nil {
			a.Index, st = ix, ix.Status
		}
	}
	if err != nil {
		if ctx.Err() == nil {
			a.Cache.warn(fmt.Errorf("the saved code index cannot be used, indexing again: %w", err))
		}
		return analyzer.Status{}, false
	}
	a.key = "" // nothing new to keep
	st.Cached = true
	return st, true
}

// Keep saves the result of Load for later runs, unless it came from there or may
// be different next time.
func (a *Analyzer) Keep(ctx context.Context) {
	if a.Cache == nil || a.key == "" {
		return
	}
	data, err := a.Encode()
	if err == nil {
		err = a.Cache.Store.SaveAnalysis(ctx, a.key, data)
	}
	if err != nil {
		a.Cache.warn(fmt.Errorf("the code index was not saved: %w", err))
	}
}

// cacheKey names everything the result of Load depends on: the files of the commit,
// go.mod and go.sum included, the Go environment, the modules and this very program. It is ""
// when files outside the commit matter too.
func (a *Analyzer) cacheKey(ctx context.Context, src analyzer.TreeSource) (string, error) {
	tree, err := src.Tree(ctx)
	if err != nil {
		return "", err
	}
	env, err := goEnv(ctx)
	if err != nil {
		// Without Go there is little to keep, and the analysis itself tells about it.
		return "", nil
	}
	if f := env["GOFLAGS"]; strings.Contains(f, "-modfile") || strings.Contains(f, "-overlay") {
		return "", nil
	}
	program, err := programHash()
	if err != nil {
		return "", err
	}
	h := sha256.New()
	fmt.Fprintf(h, "%q %q %q\n", program, tree, os.Getenv("GOPACKAGESDRIVER"))
	for _, m := range a.Modules {
		fmt.Fprintf(h, "module %q", m.Info().ID)
		if s, ok := m.(interface{ Hash() string }); ok { // the others are part of the program
			fmt.Fprintf(h, " %s", s.Hash())
		}
		fmt.Fprintln(h)
	}
	for _, name := range slices.Sorted(maps.Keys(env)) {
		fmt.Fprintf(h, "%s=%q\n", name, env[name])
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// goEnv asks outside of any module: which toolchain go.mod selects follows from the
// commit and the environment.
func goEnv(ctx context.Context) (map[string]string, error) {
	cmd := exec.CommandContext(ctx, "go", "env", "-json")
	cmd.Dir = os.TempDir()
	cmd.Env = append(os.Environ(), "GOWORK=off")
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go env: %w", err)
	}
	env := map[string]string{}
	if err := json.Unmarshal(out, &env); err != nil {
		return nil, fmt.Errorf("go env: %w", err)
	}
	// These depend on the directory or are different every time.
	for _, name := range []string{"GOMOD", "GOWORK", "GOGCCFLAGS"} {
		delete(env, name)
	}
	return env, nil
}

// programHash tells builds of rabbithole apart, local ones without a version included.
func programHash() (string, error) {
	p, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("find the program: %w", err)
	}
	f, err := os.Open(p)
	if err != nil {
		return "", fmt.Errorf("read the program: %w", err)
	}
	defer func() { _ = f.Close() }() // only read
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", fmt.Errorf("read the program: %w", err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// repeatable reports whether the same commit would give the same packages again. A
// module that could not be downloaded may be there next time.
func repeatable(loads [][]*packages.Package) bool {
	ok := true
	for _, pkgs := range loads {
		packages.Visit(pkgs, nil, func(p *packages.Package) {
			for _, e := range p.Errors {
				ok = ok && (e.Kind == packages.TypeError || e.Kind == packages.ParseError)
			}
		})
	}
	return ok
}

// usesOutsideFiles reports whether a go.mod or go.work leads to directories that are
// not in the commit, or cannot be understood. name is repo-relative.
func usesOutsideFiles(name string, src []byte) bool {
	outside := func(dir string) bool {
		rel := path.Join(path.Dir(name), filepath.ToSlash(dir))
		return filepath.IsAbs(dir) || path.IsAbs(dir) || rel == ".." || strings.HasPrefix(rel, "../")
	}
	var replaces []*modfile.Replace
	if path.Base(name) == "go.work" {
		w, err := modfile.ParseWork(name, src, nil)
		if err != nil {
			return true
		}
		if slices.ContainsFunc(w.Use, func(u *modfile.Use) bool { return outside(u.Path) }) {
			return true
		}
		replaces = w.Replace
	} else {
		m, err := modfile.Parse(name, src, nil)
		if err != nil {
			return true
		}
		replaces = m.Replace
	}
	return slices.ContainsFunc(replaces, func(r *modfile.Replace) bool { return r.New.Version == "" && outside(r.New.Path) })
}
