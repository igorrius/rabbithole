// Command rabbithole opens a local, IDE-like review of a git change in the browser.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/analyzer/goanalyzer"
	lsplinked "github.com/igorrius/rabbithole/internal/analyzer/linked"
	"github.com/igorrius/rabbithole/internal/analyzer/several"
	"github.com/igorrius/rabbithole/internal/analyzer/structure"
	"github.com/igorrius/rabbithole/internal/appdir"
	"github.com/igorrius/rabbithole/internal/config"
	"github.com/igorrius/rabbithole/internal/console"
	"github.com/igorrius/rabbithole/internal/forge"
	"github.com/igorrius/rabbithole/internal/gitx"
	"github.com/igorrius/rabbithole/internal/guide"
	"github.com/igorrius/rabbithole/internal/lang"
	"github.com/igorrius/rabbithole/internal/live"
	"github.com/igorrius/rabbithole/internal/modules"
	"github.com/igorrius/rabbithole/internal/rules"
	"github.com/igorrius/rabbithole/internal/server"
	"github.com/igorrius/rabbithole/internal/store"
	"github.com/igorrius/rabbithole/internal/upgrade"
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
	fmt.Fprint(os.Stderr, `Usage: rabbithole [flags] [<range> | <link to a merge or pull request>]
       rabbithole init               set up the AI guide
       rabbithole init gitlab <url>  let rabbithole work with merge requests
       rabbithole init github        let rabbithole work with pull requests
       rabbithole update [--check]   install the latest release
       rabbithole probe <program>    check that grok, codex or copilot only reads code

Range: <base>..<head> (MR semantics: changes on head since the merge-base),
a <branch> (all of it, against the default branch), a single commit <sha>,
or nothing (HEAD against the default branch, together with everything in the working
copy that is not committed). --uncommitted shows only what is not committed.
A link (GitLab, GitHub) finds the clone here or among repositories reviewed before.
Remote refs like origin/feature are fetched first unless --no-fetch.

Flags:
`)
	flag.PrintDefaults()
}

// firstNotes tells about changes a reviewer may look for in vain.
func firstNotes(ctx context.Context, g *gitx.Runner, res gitx.Resolved) []string {
	var notes []string
	const others = "To see others, name them: rabbithole my-branch, or HEAD~3..HEAD for the last three"
	switch {
	case res.MergeBaseSHA != res.HeadSHA:
	case res.Uncommitted && res.BaseRef == "HEAD":
		notes = append(notes, "Nothing to review yet: everything is committed. rabbithole without --uncommitted shows the whole branch")
	case res.Uncommitted:
		notes = append(notes, fmt.Sprintf("Nothing to review yet: %s has no commits that are not in %s, and nothing is uncommitted. %s", res.HeadName(), res.BaseRef, others))
	default:
		notes = append(notes, fmt.Sprintf("Nothing to review yet: %s has no commits that are not in %s. %s", res.HeadName(), res.BaseRef, others))
	}
	if res.HeadRef == "HEAD" && !res.Uncommitted {
		// The review is as good without this note.
		if some, err := g.Uncommitted(ctx); err == nil && some {
			notes = append(notes, "Note: there are changes you have not committed; a range shows commits only. To see them, start rabbithole without a range, or with --uncommitted")
		}
	}
	return notes
}

func run() error {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "update":
			return runUpdate(os.Args[2:])
		case "init":
			return runInit(os.Args[2:])
		case "probe":
			return runProbe(os.Args[2:])
		case "help":
			usage()
			return nil
		}
	}
	noOpen := flag.Bool("no-open", false, "do not open the browser")
	noFetch := flag.Bool("no-fetch", false, "do not fetch remotes referenced by the range")
	port := flag.Int("port", 0, "port to listen on (0 = random)")
	repo := flag.String("repo", ".", "path inside the repository to review")
	baseFlag := flag.String("base", "", "target branch of a merge or pull request opened by its link")
	noAnalysis := flag.Bool("no-analysis", false, "show the diff only, without analyzing the code (no routes and navigation)")
	uncommitted := flag.Bool("uncommitted", false, "review only what is not committed: staged, unstaged and new files")
	reindex := flag.Bool("reindex", false, "analyze the code again instead of using the saved index")
	attached := flag.Bool("attached", false, "stop when standard input is closed, for editors that start rabbithole")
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
	if *uncommitted && flag.NArg() > 0 {
		return errors.New("--uncommitted takes no range: it shows what is not committed")
	}

	before, err := takeOver()
	if err != nil {
		return err
	}
	if before != nil { // the page is open already, and this is not a fresh start
		*noOpen, *reindex = true, false
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if *attached {
		go func() {
			_, _ = io.Copy(io.Discard, os.Stdin)
			stop()
		}()
	}

	home, err := appdir.Dir()
	if err != nil {
		return err
	}
	con := console.ForFile(os.Stderr)
	var g *gitx.Runner
	var rg gitx.Range
	mr := &mergeRequest{}
	if forge.IsLink(flag.Arg(0)) {
		req, svc, err := parseLink(flag.Arg(0))
		if err != nil {
			return err
		}
		step := con.Start("Opening the " + svc.request)
		given := false
		flag.Visit(func(f *flag.Flag) { given = given || f.Name == "repo" })
		mr, err = openMergeRequest(ctx, req, svc, mrOptions{repo: *repo, repoGiven: given, base: *baseFlag, fetch: !*noFetch, home: home, progress: step.Progress})
		if err != nil {
			step.Fail("Could not open the %s", svc.request)
			return err
		}
		step.Done("Found %s in %s", mr.mr.Name(), mr.git.Root)
		g, rg = mr.git, mr.rg
	} else {
		if *baseFlag != "" {
			return errors.New("--base is for links to merge and pull requests; write a range as <base>..<head>")
		}
		if g, err = gitx.Open(ctx, *repo); err != nil {
			return err
		}
		if rg, err = gitx.ParseRange(flag.Arg(0)); err != nil {
			return err
		}
		if *uncommitted {
			rg = gitx.Range{BaseRef: "HEAD", HeadRef: "HEAD"}
			mr.about.Name = "uncommitted changes"
		}
		rg.Uncommitted = *uncommitted || rg == (gitx.Range{})
	}
	cache, err := appdir.CacheDir(g.Root)
	if err != nil {
		return err
	}
	if err := g.KeepObjects(filepath.Join(cache, "objects")); err != nil {
		con.Print("warning: %v", err)
	}
	step := con.Start("Reading the commits")
	res, err := gitx.Resolve(ctx, g, rg, !*noFetch, func(remote string) { step.Progress("fetching %s", remote) })
	if err != nil {
		step.Fail("Could not read the commits")
		return err
	}
	res.About = mr.about
	more := ""
	if res.HasUncommitted() {
		more = " + uncommitted changes"
	}
	step.Done("Reviewing %s → %s (%s..%s%s)", res.HeadName(), res.BaseRef, res.MergeBaseSHA[:7], res.Commit[:7], more)
	for _, w := range res.AllWarnings() {
		con.Print("warning: %s", w)
	}
	for _, note := range firstNotes(ctx, g, res) {
		con.Print("%s", note)
	}

	reviews, err := appdir.ReviewDir(g.Root)
	if err != nil {
		return err
	}
	st, warnings, err := store.Open(filepath.Join(reviews, "review.db"), filepath.Join(cache, "review.json"))
	if err != nil {
		return err
	}
	for _, w := range warnings {
		con.Print("warning: %s", w)
	}
	defer func() { _ = st.Close() }() // every change is already on disk

	if err := appdir.Remember(g.Root); err != nil {
		con.Print("warning: %v", err)
	}
	if mr.task != "" {
		key := store.ReviewKey{BaseRef: res.BaseRef, HeadRef: res.HeadRef}
		// What the reviewer has written stays.
		if have, err := st.Task(ctx, key); err == nil && have == "" {
			if err := st.SetTask(ctx, key, mr.task); err != nil {
				con.Print("warning: %v", err)
			}
		}
	}
	own := modules.NewStore(filepath.Join(home, "modules"))
	if before == nil {
		if before, err = listen(*port); err != nil {
			return err
		}
	} else {
		con.Print("rabbithole %s goes on where the previous version has stopped", version)
	}
	ln, token := before.ln, before.token
	var pull func(context.Context) error
	var request server.MergeRequest
	if mr.git != nil {
		pull = mr.pull
		if !*noFetch {
			request = linked{mr, home}
		}
	}
	base := "http://" + ln.Addr().String()
	first := true
	models := &guide.ModelCache{}
	outbox := server.NewOutbox(ctx)
	host, err := live.New(ctx, res, live.Config{Git: g, Token: token, Fetch: !*noFetch, Pull: pull, Log: con.Print, Open: func(res gitx.Resolved) (live.Review, error) {
		deps := server.Deps{Git: g, Res: res, Store: st, Assets: web.Assets(), ConfigDir: home, Providers: providers, Models: models, Request: request, Outbox: outbox, Token: token, Version: version, OwnModules: own, OwnRules: rules.NewStore(filepath.Join(home, "rules"))}
		if !*noAnalysis {
			c, err := config.Load(home)
			if err != nil {
				return nil, err
			}
			list, err := own.List(ctx)
			if err != nil {
				return nil, err
			}
			deps.Modules = modules.Enabled(modules.Usable(list), c.ModulesOff)
			refresh := *reindex && first
			analyze := func() *several.Analyzer {
				an := goanalyzer.New(cache)
				an.Modules = modules.For(deps.Modules, lang.Go.ID)
				an.Cache = &goanalyzer.Cache{Store: st, Refresh: refresh, Warn: func(err error) { con.Print("warning: %v", err) }}
				return languages(an, lsplinked.Config{Home: home, CacheDir: cache, Repo: g.Root, Modules: deps.Modules, Store: st, Refresh: refresh, Warn: func(err error) { con.Print("warning: %v", err) }})
			}
			deps.Analyzer, deps.Source = analyze(), newSource(g, res)
			deps.Base = func() (analyzer.Analyzer, analyzer.Source) {
				base := res
				base.HeadSHA = res.MergeBaseSHA
				return analyze(), newSource(g, base)
			}
		}
		srv, err := server.New(deps)
		if err != nil {
			return nil, err
		}
		v := &opened{Server: srv, url: base}
		if first {
			v.con, first = con, false
		}
		return v, nil
	}})
	if err != nil {
		return err
	}
	url := base + "/?t=" + token
	fmt.Printf("%s\n", url)
	if *noOpen {
		con.Print("Open the link in a browser; press Ctrl+C to stop")
	} else {
		con.Print("Opening it in the browser; press Ctrl+C to stop")
	}

	host.Start()
	updated := make(chan string, 1)
	up, exe := newUpgrade(ctx, home, host, updated, con)
	mux := http.NewServeMux()
	mux.Handle("/", host.Handler())
	mux.Handle("/api/update", server.RequireToken(token, up.Handler()))
	hs := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	errc := make(chan error, 1)
	go func() { errc <- hs.Serve(ln) }()
	if !*noOpen {
		if err := openBrowser(url); err != nil {
			con.Print("Could not open the browser (%v), follow the link above", err)
		}
	}

	var sock *os.File // set if rabbithole starts again: the port stays open meanwhile
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	case tag := <-updated:
		if sock, err = ln.(*net.TCPListener).File(); err != nil {
			return fmt.Errorf("restart: %w", err)
		}
		con.Print("Starting rabbithole %s", tag)
		stop()
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := hs.Shutdown(shutdownCtx); err != nil && sock == nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	// Let the analysis remove its temporary files; leftovers are cleaned up by a later run.
	stopped := make(chan struct{})
	go func() { up.Wait(); host.Wait(); close(stopped) }()
	select {
	case <-stopped:
	case <-shutdownCtx.Done():
	}
	if sock != nil {
		_ = st.Close() // every change is already on disk
		return restart(exe, sock, token)
	}
	return nil
}

// listen opens a port for a new review.
func listen(port int) (*handover, error) {
	token, err := server.NewToken()
	if err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return nil, fmt.Errorf("listen: %w", err)
	}
	return &handover{ln: ln, token: token}, nil
}

// newUpgrade offers new releases in the page; updated gets the version that was
// installed as exe and is to be started.
func newUpgrade(ctx context.Context, home string, host *live.Host, updated chan<- string, con *console.Console) (up *upgrade.Service, exe string) {
	c := upgrade.Config{
		Version: version, Updater: *newUpdater(), Log: con.Print, Ready: host.SameBranch,
		Off: func() bool {
			c, err := config.Load(home)
			return err != nil || c.NoUpdateCheck
		},
	}
	exe, err := executable()
	if err == nil && canRestart {
		c.Target, c.Restart = exe, func(tag string) { updated <- tag }
	}
	return upgrade.New(ctx, c), exe
}

// opened is the review of one head commit.
type opened struct {
	*server.Server
	url string
	con *console.Console // set for the first one: its progress is shown
}

func (v *opened) Start(ctx context.Context) {
	v.StartGuide(ctx, v.url)
	v.StartAnalysis(ctx)
	if v.con != nil {
		go showAnalysis(ctx, v.con, v.Server)
	}
}

func (v *opened) Prepared(ctx context.Context) { v.FollowAnalysis(ctx, func(server.AnalysisState) {}) }

func (v *opened) Wait() {
	v.WaitAnalysis()
	v.CloseAnalysis()
	v.WaitGuide()
}

// incomplete says why routes may be missing.
func incomplete(problems []analyzer.Problem) string {
	if len(problems) > 0 && !analyzer.Broken(problems) {
		return "but some calls could not be followed: a few routes may be missing"
	}
	return "but some of it does not compile: routes may be incomplete"
}

// withoutProgram names the languages whose program is not installed, or "".
func withoutProgram(problems []analyzer.Problem) string {
	var names []string
	for _, p := range problems {
		if p.Kind == analyzer.ProblemProgram {
			names = append(names, p.Package)
		}
	}
	return strings.Join(names, " and ")
}

// showAnalysis tells in the console how far the code analysis is.
func showAnalysis(ctx context.Context, con *console.Console, srv *server.Server) {
	var step *console.Step
	var problems []analyzer.Problem
	srv.FollowAnalysis(ctx, func(st server.AnalysisState) {
		if step == nil {
			if st.State == "off" {
				return // turned off, or no code in the change
			}
			step = con.Start("Indexing the code")
		}
		problems = st.Problems
		took := (time.Duration(st.TookMS) * time.Millisecond).Seconds()
		switch {
		case st.State == "failed" && ctx.Err() != nil:
			step.Fail("Indexing stopped")
		case st.State == "failed":
			step.Fail("The code could not be indexed, only the diff is available: %s", st.Error)
		case st.State == "ready" && st.Mode == analyzer.ModeStructure:
			step.Done("Read the code in %.1f s: changed functions are ready", took)
		case st.State == "ready" && st.Cached && st.Mode == analyzer.ModeFull:
			step.Done("The code is already indexed, loaded in %.1f s: routes and navigation are ready", took)
		case st.State == "ready" && st.Cached:
			step.Done("The code is already indexed, loaded in %.1f s, %s", took, incomplete(st.Problems))
		case st.State == "ready" && st.Mode == analyzer.ModeFull:
			step.Done("Indexed the code in %.1f s: routes and navigation are ready", took)
		case st.State == "ready":
			step.Done("Indexed the code in %.1f s, %s", took, incomplete(st.Problems))
		case st.Total > 0:
			step.Progress("checking packages, %d of %d", st.Done, st.Total)
		case st.Stage == analyzer.StageCache:
			step.Progress("looking for a saved index")
		case st.Stage == analyzer.StageExport:
			step.Progress("reading the commit")
		case st.Stage == analyzer.StageLoad:
			step.Progress("listing packages, downloading missing modules")
		case st.Stage == analyzer.StageGraph:
			step.Progress("building the call graph")
		}
	})
	if names := withoutProgram(problems); names != "" && ctx.Err() == nil {
		con.Print("For routes and navigation in %s install its language server: Settings in the right panel of the page, Programming languages", names)
	}
	if step != nil && ctx.Err() != nil {
		step.Fail("Indexing stopped") // does nothing if it had ended
	}
}

// languages joins the analyzers of all languages. Those without one of their own are
// read by their syntax.
func languages(an *goanalyzer.Analyzer, tools lsplinked.Config) *several.Analyzer {
	parts := []several.Part{{Language: lang.Go, Analyzer: an}}
	for _, l := range lang.All() {
		switch {
		case l.ID == lang.Go.ID:
		case l.Server != nil:
			parts = append(parts, several.Part{Language: l, Analyzer: lsplinked.New(l, tools)})
		default:
			parts = append(parts, several.Part{Language: l, Analyzer: structure.New(l)})
		}
	}
	return several.New(parts...)
}

// gitSource gives the analyzer the two commits of the review.
type gitSource struct {
	g   *gitx.Runner
	res gitx.Resolved
	// all lists the files of the head commit, which takes git long in a large repository.
	all *fileList
}

type fileList struct {
	mu    sync.Mutex
	paths []string
}

func newSource(g *gitx.Runner, res gitx.Resolved) gitSource {
	return gitSource{g: g, res: res, all: &fileList{}}
}

func (s gitSource) allFiles(ctx context.Context) ([]string, error) {
	s.all.mu.Lock()
	defer s.all.mu.Unlock()
	if s.all.paths == nil {
		paths, err := s.g.AllFiles(ctx, s.res.HeadSHA)
		if err != nil {
			return nil, err
		}
		s.all.paths = paths
	}
	return s.all.paths, nil
}

func (s gitSource) Export(ctx context.Context, dir string) error {
	return s.g.Export(ctx, s.res.HeadSHA, dir)
}

// Tree is the hash of all files in the head commit.
func (s gitSource) Tree(ctx context.Context) (string, error) {
	out, err := s.g.Run(ctx, "rev-parse", "--verify", s.res.HeadSHA+"^{tree}")
	return strings.TrimSpace(string(out)), err
}

func (s gitSource) Files(ctx context.Context, want func(string) bool) (map[string][]byte, error) {
	all, err := s.allFiles(ctx)
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, p := range all {
		if want(p) {
			paths = append(paths, p)
		}
	}
	return s.g.ShowAll(ctx, s.res.HeadSHA, paths)
}

func (s gitSource) BaseFiles(ctx context.Context, dir string, want func(string) bool) (map[string][]byte, error) {
	paths, err := s.g.ListFiles(ctx, s.res.MergeBaseSHA, dir)
	if err != nil {
		return nil, err
	}
	paths = slices.DeleteFunc(paths, func(p string) bool { return !want(p) })
	return s.g.ShowAll(ctx, s.res.MergeBaseSHA, paths)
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
