// Command rabbithole opens a local, IDE-like review of a git change in the browser.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/igorrius/rabbithole/internal/analyzer/goanalyzer"
	"github.com/igorrius/rabbithole/internal/gitx"
	"github.com/igorrius/rabbithole/internal/server"
	"github.com/igorrius/rabbithole/internal/store"
	"github.com/igorrius/rabbithole/web"
)

var version = "dev"

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "rabbithole:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `Usage: rabbithole [flags] [<range>]
       rabbithole update [--check]   install the latest release

Range: <base>..<head> (MR semantics: changes on head since the merge-base),
a single commit <sha>, or nothing (HEAD against the default remote branch).
Remote refs like origin/feature are fetched first unless --no-fetch.

Flags:
`)
	flag.PrintDefaults()
}

func run() error {
	if len(os.Args) > 1 && os.Args[1] == "update" {
		return runUpdate(os.Args[2:])
	}
	noOpen := flag.Bool("no-open", false, "do not open the browser")
	noFetch := flag.Bool("no-fetch", false, "do not fetch remotes referenced by the range")
	port := flag.Int("port", 0, "port to listen on (0 = random)")
	repo := flag.String("repo", ".", "path inside the repository to review")
	noAnalysis := flag.Bool("no-analysis", false, "skip Go code analysis (no routes and navigation)")
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Usage = usage
	flag.Parse()
	if *showVersion {
		fmt.Println("rabbithole", version)
		return nil
	}
	if flag.NArg() > 1 {
		usage()
		return errors.New("expected at most one range argument")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	g, err := gitx.Open(ctx, *repo)
	if err != nil {
		return err
	}
	rg, err := gitx.ParseRange(flag.Arg(0))
	if err != nil {
		return err
	}
	res, err := gitx.Resolve(ctx, g, rg, !*noFetch)
	if err != nil {
		return err
	}
	for _, w := range res.Warnings {
		fmt.Fprintln(os.Stderr, "warning:", w)
	}

	sp, err := storePath(g.Root)
	if err != nil {
		return err
	}
	st, err := store.Open(sp)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }() // every change is already on disk

	deps := server.Deps{Git: g, Res: res, Store: st, Assets: web.Assets()}
	if !*noAnalysis {
		deps.Analyzer, deps.Source = goanalyzer.New(filepath.Dir(sp)), gitSource{g, res}
	}
	srv, err := server.New(deps)
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	url := fmt.Sprintf("http://%s/?t=%s", ln.Addr(), srv.Token())
	fmt.Printf("%s\n", url)
	fmt.Fprintf(os.Stderr, "reviewing %s → %s (%s..%s); Ctrl+C to stop\n", res.HeadRef, res.BaseRef, res.MergeBaseSHA[:7], res.HeadSHA[:7])

	srv.StartAnalysis(ctx)
	hs := &http.Server{Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	errc := make(chan error, 1)
	go func() { errc <- hs.Serve(ln) }()
	if !*noOpen {
		if err := openBrowser(url); err != nil {
			fmt.Fprintln(os.Stderr, "could not open browser:", err)
		}
	}

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := hs.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	// Let the analysis remove its temporary files; leftovers are cleaned up by a later run.
	stopped := make(chan struct{})
	go func() { srv.WaitAnalysis(); close(stopped) }()
	select {
	case <-stopped:
	case <-shutdownCtx.Done():
	}
	return nil
}

// gitSource gives the analyzer the two commits of the review.
type gitSource struct {
	g   *gitx.Runner
	res gitx.Resolved
}

func (s gitSource) Export(ctx context.Context, dir string) error {
	return s.g.Export(ctx, s.res.HeadSHA, dir)
}

func (s gitSource) BaseFiles(ctx context.Context, dir string) (map[string][]byte, error) {
	paths, err := s.g.ListFiles(ctx, s.res.MergeBaseSHA, dir)
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{}
	for _, p := range paths {
		if strings.HasSuffix(p, ".go") {
			if files[p], err = s.g.Show(ctx, s.res.MergeBaseSHA, p); err != nil {
				return nil, err
			}
		}
	}
	return files, nil
}

// storePath is $XDG_CACHE_HOME/rabbithole/<repoID>/review.json (fallback os.UserCacheDir).
func storePath(repoRoot string) (string, error) {
	base := os.Getenv("XDG_CACHE_HOME")
	if base == "" {
		d, err := os.UserCacheDir()
		if err != nil {
			return "", fmt.Errorf("cache dir: %w", err)
		}
		base = d
	}
	sum := sha256.Sum256([]byte(repoRoot))
	return filepath.Join(base, "rabbithole", hex.EncodeToString(sum[:])[:12], "review.json"), nil
}

func openBrowser(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	return cmd.Start()
}
