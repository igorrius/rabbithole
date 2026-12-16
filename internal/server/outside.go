package server

import (
	"context"
	"fmt"
	"path"
	"regexp"
	"strings"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/lang"
	"github.com/igorrius/rabbithole/internal/outside"
)

// markerKinds lists all kinds: those found next to the code need no analysis of it.
func (s *Server) markerKinds() []analyzer.MarkerKind {
	var out []analyzer.MarkerKind
	if m, ok := s.d.Analyzer.(analyzer.Marking); ok {
		out = append(out, m.MarkerKinds()...)
	}
	return append(out, outside.Kinds()...)
}

var postgresDriver = regexp.MustCompile(`(?m)^\s*(?:require\s+)?github\.com/(?:jackc/pgx|lib/pq)\b`)

// outsideMarkers looks at migrations, dependencies and settings of the change.
func (s *Server) outsideMarkers(ctx context.Context) ([]analyzer.Marker, error) {
	c := outside.Change{Files: s.files}
	var olds, news []string
	migrates := false
	for _, f := range s.files {
		if f.NewPath == "" || len(f.Hunks) == 0 || !outside.Wants(f.NewPath) {
			continue
		}
		news = append(news, f.NewPath)
		if f.OldPath != "" {
			olds = append(olds, f.OldPath)
		}
		migrates = migrates || strings.HasSuffix(f.NewPath, ".sql")
	}
	var err error
	if c.Old, err = s.d.Git.ShowAll(ctx, s.d.Res.MergeBaseSHA, olds); err != nil {
		return nil, fmt.Errorf("read the files before the change: %w", err)
	}
	if c.New, err = s.d.Git.ShowAll(ctx, s.d.Res.HeadSHA, news); err != nil {
		return nil, fmt.Errorf("read the changed files: %w", err)
	}
	if migrates {
		if c.Postgres, err = s.usesPostgres(ctx); err != nil {
			return nil, err
		}
	}
	if names := outside.SettingNames(s.files); len(names) > 0 {
		if c.Unknown, err = s.unknownSettings(ctx, names); err != nil {
			return nil, err
		}
	}
	return outside.Find(c), nil
}

func (s *Server) usesPostgres(ctx context.Context) (bool, error) {
	files, err := s.headFiles(ctx)
	if err != nil {
		return false, err
	}
	var mods []string
	for _, p := range files {
		if path.Base(p) == "go.mod" {
			mods = append(mods, p)
		}
	}
	all, err := s.d.Git.ShowAll(ctx, s.d.Res.HeadSHA, mods)
	if err != nil {
		return false, fmt.Errorf("read go.mod: %w", err)
	}
	for _, src := range all {
		if postgresDriver.Match(src) {
			return true, nil
		}
	}
	return false, nil
}

// unknownSettings returns the names that were not read before the change and that no
// file but code mentions. Where nothing of the kind is written down at all, the
// settings are kept elsewhere, and there is nothing to tell.
func (s *Server) unknownSettings(ctx context.Context, names []string) (map[string]bool, error) {
	reads := func(sha string) (map[string]bool, error) {
		out := map[string]bool{}
		for _, l := range lang.All() {
			if l.Settings == "" {
				continue
			}
			found, err := s.d.Git.Grep(ctx, sha, l.Settings, append(globs("*", l.Extensions), globs(":!*", l.Tests)...)...)
			if err != nil {
				return nil, fmt.Errorf("look for settings: %w", err)
			}
			for _, n := range outside.NamesIn(l, strings.Join(found, "\n")) {
				out[n] = true
			}
		}
		return out, nil
	}
	before, err := reads(s.d.Res.MergeBaseSHA)
	if err != nil {
		return nil, err
	}
	now, err := reads(s.d.Res.HeadSHA)
	if err != nil {
		return nil, err
	}
	var all []string
	for n := range now {
		all = append(all, n)
	}
	written := map[string]bool{}
	if len(all) > 0 {
		elsewhere := []string{"."}
		for _, l := range lang.All() {
			if l.Settings != "" { // in other code a name may well be the place where it is set
				elsewhere = append(elsewhere, globs(":!*", l.Extensions)...)
			}
		}
		found, err := s.d.Git.Grep(ctx, s.d.Res.HeadSHA, "(^|[^A-Za-z0-9_])("+strings.Join(all, "|")+")($|[^A-Za-z0-9_])", elsewhere...)
		if err != nil {
			return nil, fmt.Errorf("look for settings: %w", err)
		}
		for _, f := range found {
			written[strings.TrimFunc(f, func(r rune) bool {
				return r != '_' && (r < '0' || r > '9') && (r < 'A' || r > 'Z') && (r < 'a' || r > 'z')
			})] = true
		}
	}
	out := map[string]bool{}
	if len(written) == 0 {
		return out, nil
	}
	for _, n := range names {
		if !before[n] && !written[n] {
			out[n] = true
		}
	}
	return out, nil
}

// globs puts a pattern of git in front of endings of file names.
func globs(before string, ends []string) []string {
	var out []string
	for _, e := range ends {
		out = append(out, before+e)
	}
	return out
}
