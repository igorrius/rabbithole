package linked

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/codeindex"
)

// reuse restores the index of an earlier run on the same code.
func (a *Analyzer) reuse(ctx context.Context, src analyzer.Source) (analyzer.Status, bool) {
	a.key = ""
	ts, ok := src.(analyzer.TreeSource)
	if a.cfg.Store == nil || !ok {
		return analyzer.Status{}, false
	}
	key, err := a.cacheKey(ctx, ts)
	if err != nil {
		a.warn(fmt.Errorf("the index of %s will not be saved: %w", a.lang.Name, err))
		return analyzer.Status{}, false
	}
	a.key = key
	if a.cfg.Refresh {
		return analyzer.Status{}, false
	}
	data, ok, err := a.cfg.Store.Analysis(ctx, key)
	if err != nil || !ok {
		return analyzer.Status{}, false
	}
	ix, err := codeindex.Decode(data)
	if err != nil {
		a.warn(fmt.Errorf("the saved index of %s cannot be used: %w", a.lang.Name, err))
		return analyzer.Status{}, false
	}
	a.Restore(ix, src)
	a.key = ""
	st := ix.Status
	st.Cached = true
	return st, true
}

// Keep saves a new index for later runs.
func (a *Analyzer) Keep(ctx context.Context) {
	if a.cfg.Store == nil || a.key == "" {
		return
	}
	data, err := a.Encode()
	if err == nil {
		err = a.cfg.Store.SaveAnalysis(ctx, a.key, data)
	}
	if err != nil {
		a.warn(fmt.Errorf("the index of %s was not saved: %w", a.lang.Name, err))
	}
	a.key = ""
}

func (a *Analyzer) warn(err error) {
	if a.cfg.Warn != nil {
		a.cfg.Warn(err)
	}
}

// cacheKey names what the index depends on: the commit, the program of the language,
// rabbithole itself, and which lock files of the working copy matched the commit, as
// their libraries were read then.
func (a *Analyzer) cacheKey(ctx context.Context, src analyzer.TreeSource) (string, error) {
	tree, err := src.Tree(ctx)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	fmt.Fprintf(h, "%s\n%s\n%s\n", a.lang.ID, tree, a.tool.Version)
	for _, m := range a.mods() {
		fmt.Fprintf(h, "module %q", m.Info().ID)
		if s, ok := m.(interface{ Hash() string }); ok { // the others are part of the program
			fmt.Fprintf(h, " %s", s.Hash())
		}
		fmt.Fprintln(h)
	}
	for _, p := range []string{a.tool.Path, executable()} {
		if err := hashFile(h, p); err != nil {
			return "", err
		}
	}
	if key := a.lang.Server.SetupKey; key != nil {
		fmt.Fprintf(h, "setup %s\n", key())
	}
	if l := a.lang.Server.Libraries; l != nil && a.cfg.Repo != "" {
		files, err := src.Files(ctx, func(p string) bool {
			for _, lock := range l.Locks {
				if filepath.Base(p) == lock {
					return true
				}
			}
			return false
		})
		if err != nil {
			return "", err
		}
		for _, p := range slices.Sorted(maps.Keys(files)) {
			b := files[p]
			if mine, err := os.ReadFile(filepath.Join(a.cfg.Repo, filepath.FromSlash(p))); err == nil && string(mine) == string(b) {
				fmt.Fprintf(h, "libraries %s\n", p)
				if _, err := os.Stat(filepath.Join(a.cfg.Repo, filepath.FromSlash(path.Dir(p)), l.Dir)); err == nil {
					fmt.Fprintln(h, "installed")
				}
				if l.Installed != "" { // it may not be there
					_ = hashFile(h, filepath.Join(a.cfg.Repo, filepath.FromSlash(path.Dir(p)), filepath.FromSlash(l.Installed)))
				}
			}
		}
	}
	return "lsp-" + a.lang.ID + "-" + hex.EncodeToString(h.Sum(nil)), nil
}

func executable() string {
	p, _ := os.Executable()
	return p
}

func hashFile(h io.Writer, p string) error {
	if strings.TrimSpace(p) == "" {
		return nil
	}
	f, err := os.Open(p)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }() // only read
	_, err = io.Copy(h, f)
	return err
}
