package main

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/igorrius/rabbithole/internal/appdir"
	"github.com/igorrius/rabbithole/internal/config"
	"github.com/igorrius/rabbithole/internal/forge"
	"github.com/igorrius/rabbithole/internal/github"
	"github.com/igorrius/rabbithole/internal/gitlab"
	"github.com/igorrius/rabbithole/internal/gitx"
)

// request is a merge request of GitLab or a pull request of GitHub.
type request interface {
	// Address of the site, Host its name, Path that of the project on it.
	Address() string
	Host() string
	Path() string
	ID() int
	// Name is how people write it, Link where it can be seen.
	Name() string
	Link() string
	// FileLink leads to a line of a file in a commit.
	FileLink(commit, path string, line int) string
	// Ref is where the server keeps its commits.
	Ref() string
	Match(remote string) forge.Match
}

// client reads what git does not know, and sends comments.
type client interface {
	Details(ctx context.Context, project string, number int) (forge.Details, error)
	Discussions(ctx context.Context, project string, number int) ([]forge.Discussion, error)
	Send(ctx context.Context, project string, number int, m forge.Message) (string, error)
	Resolve(ctx context.Context, project string, number int, d forge.Discussion, resolved bool) error
	Reply(ctx context.Context, project string, number int, d forge.Discussion, body string) error
	Edit(ctx context.Context, project string, number int, d forge.Discussion, body string) error
	User(ctx context.Context) (string, error)
	// OnlyReads tells that the token surely cannot write.
	OnlyReads(ctx context.Context) bool
}

// codeHost is GitLab or GitHub.
type codeHost struct {
	name    string
	id      string // in commands and keys of tokens
	request string // what it calls a request
	client  func(site, token string) client
	// signIn returns the token of another program that is signed in, or ""; it may be nil.
	signIn func(ctx context.Context, site string) string
	// token tells how to create one that can read, and send what the reviewer confirms.
	token func(site string) string
}

func gitLab() *codeHost {
	return &codeHost{
		name: "GitLab", id: "gitlab", request: "merge request",
		client: func(site, token string) client { return gitlab.Client{Site: site, Token: token} },
		token: func(site string) string {
			return fmt.Sprintf("Create a token with the scope api (with read_api only reading works):\n\n  %s/-/user_settings/personal_access_tokens?name=rabbithole&scopes=api", site)
		},
	}
}

func gitHub() *codeHost {
	return &codeHost{
		name: "GitHub", id: "github", request: "pull request",
		client: func(site, token string) client { return github.NewClient(site, token) },
		signIn: ghToken,
		token: func(site string) string {
			return fmt.Sprintf("Create a token that can read and write pull requests and nothing else, and choose the owner and the repositories there:\n\n  %s/settings/personal-access-tokens/new?name=rabbithole&pull_requests=write", site)
		},
	}
}

// ghToken asks GitHub CLI for its token. Only for the public GitHub: the address of
// another server comes from a link, and a link must not decide who gets a token.
func ghToken(ctx context.Context, site string) string {
	if site != github.Site {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "gh", "auth", "token", "--hostname", "github.com").Output()
	if err != nil {
		return "" // not installed, or not signed in
	}
	return strings.TrimSpace(string(out))
}

// parseLink tells whose link it is.
func parseLink(link string) (request, *codeHost, error) {
	if mr, err := gitlab.ParseLink(link); err == nil {
		return mr, gitLab(), nil
	}
	if pr, err := github.ParseLink(link); err == nil {
		return pr, gitHub(), nil
	}
	return nil, nil, fmt.Errorf("%q is not a link to a merge request of GitLab or a pull request of GitHub; expected https://<gitlab>/<group>/<project>/-/merge_requests/<number> or %s/<owner>/<repository>/pull/<number>", forge.WithoutUser(link), github.Site)
}

// mergeRequest is a request in a local clone.
type mergeRequest struct {
	git    *gitx.Runner
	remote string
	mr     request
	svc    *codeHost
	// task is the title and the description, if the service has told them.
	task  string
	rg    gitx.Range
	about gitx.About

	pulling sync.Mutex
	missing map[string]bool // commits of discussions that a fetch did not bring
}

func (m *mergeRequest) ref() string {
	return gitx.OwnRefs + m.remote + "/" + strings.TrimSuffix(strings.TrimPrefix(m.mr.Ref(), "refs/"), "/head")
}

// pull gets the commits of the merge request. No branch is changed.
func (m *mergeRequest) pull(ctx context.Context) error {
	m.pulling.Lock()
	defer m.pulling.Unlock()
	return m.fetch(ctx)
}

func (m *mergeRequest) fetch(ctx context.Context) error {
	return m.git.FetchRef(ctx, m.remote, m.mr.Ref(), m.ref())
}

type mrOptions struct {
	repo      string
	repoGiven bool // look nowhere else
	base      string
	fetch     bool
	home      string
	progress  func(format string, args ...any)
}

// openMergeRequest finds the clone of a merge request and gets its commits.
func openMergeRequest(ctx context.Context, mr request, svc *codeHost, o mrOptions) (*mergeRequest, error) {
	var err error
	m := &mergeRequest{mr: mr, svc: svc, about: gitx.About{Name: mr.Name(), Link: mr.Link(), Service: svc.name}}
	if m.git, m.remote, err = findClone(ctx, mr, o); err != nil {
		return nil, err
	}
	if o.fetch {
		o.progress("fetching %s from %s", mr.Name(), m.remote)
		if err := m.pull(ctx); err != nil {
			if _, known := m.git.RevParse(ctx, m.ref()); known != nil {
				return nil, fmt.Errorf("could not get %s from %s: %w", mr.Name(), m.remote, err)
			}
			m.about.Notes = append(m.about.Notes, fmt.Sprintf("Could not get new commits of %s, these are the last known ones", mr.Name()))
		}
	}
	m.rg.HeadRef = m.ref()
	if err := m.details(ctx, o); err != nil {
		return nil, err
	}
	return m, nil
}

// details finds the target branch and the task. Only the service itself knows them.
func (m *mergeRequest) details(ctx context.Context, o mrOptions) error {
	var d forge.Details
	var err error
	if o.fetch {
		tokens, lerr := m.svc.tokens(o.home, m.mr.Address())
		if lerr != nil {
			return lerr
		}
		o.progress("asking %s about %s", m.mr.Host(), m.mr.Name())
		if d, err = ask(ctx, m, tokens, client.Details); err == nil {
			m.task = strings.TrimSpace(d.Title + "\n\n" + d.Description)
		} else if len(tokens) > 0 {
			m.about.Notes = append(m.about.Notes, fmt.Sprintf("%s did not tell about %s: %v", m.svc.name, m.mr.Name(), err))
		}
	}
	if o.base != "" {
		m.rg.BaseRef = m.branch(ctx, o.base)
		return nil
	}
	if d.TargetBranch != "" {
		m.rg.BaseRef = m.remote + "/" + d.TargetBranch
		if d.MergedInto != "" {
			m.beforeMerge(ctx, d)
		}
		return nil
	}
	if m.rg.BaseRef, err = m.git.RemoteDefault(ctx, m.remote, o.fetch); err != nil {
		return fmt.Errorf("%w; name the target branch with --base", err)
	}
	m.about.Notes = append(m.about.Notes, fmt.Sprintf("Compared with %s: git does not know the target branch. Use --base, or `rabbithole init %s %s`", m.rg.BaseRef, m.svc.id, m.mr.Address()))
	return nil
}

// ask tries the saved tokens, or none, then that of a program that is signed in. Another
// one is tried only if the one before was turned away, so nothing is done twice.
func ask[T any](ctx context.Context, m *mergeRequest, tokens []string, read func(client, context.Context, string, int) (T, error)) (T, error) {
	var first error
	var none T
	tried := map[string]bool{}
	try := func(token string) (T, bool) {
		tried[token] = true
		got, err := read(m.svc.client(m.mr.Address(), token), ctx, m.mr.Path(), m.mr.ID())
		if err != nil && first == nil {
			first = err
		}
		if err == nil {
			first = nil
		}
		return got, err == nil || (!errors.Is(err, forge.ErrNoAccess) && !errors.Is(err, forge.ErrLimit))
	}
	if len(tokens) == 0 {
		tokens = []string{""}
	}
	for _, t := range tokens {
		if got, done := try(t); done {
			return got, first
		}
	}
	if m.svc.signIn != nil {
		if t := m.svc.signIn(ctx, m.mr.Address()); t != "" && !tried[t] {
			if got, done := try(t); done {
				return got, first
			}
		}
	}
	return none, first
}

// discussions reads what people have written in the request. The token is read each
// time: it may have been entered while the review is open.
func (m *mergeRequest) discussions(ctx context.Context, home string) ([]forge.Discussion, error) {
	tokens, err := m.svc.tokens(home, m.mr.Address())
	if err != nil {
		return nil, err
	}
	list, err := ask(ctx, m, tokens, client.Discussions)
	if errors.Is(err, forge.ErrNoAccess) {
		return nil, fmt.Errorf("%w. A token that can read is needed: run `rabbithole init %s %s`", err, m.svc.id, m.mr.Address())
	}
	if err == nil {
		m.bring(ctx, list)
	}
	return list, err
}

// bring gets the commits discussions belong to. After a push the service moves all of them
// to the new commit at once; without it here nobody could tell where their lines are.
func (m *mergeRequest) bring(ctx context.Context, list []forge.Discussion) {
	m.pulling.Lock()
	defer m.pulling.Unlock()
	missing := map[string]bool{}
	for _, d := range list {
		if !missing[d.Commit] && !m.missing[d.Commit] && forge.IsCommit(d.Commit) {
			if _, err := m.git.RevParse(ctx, d.Commit); err != nil {
				missing[d.Commit] = true
			}
		}
	}
	if len(missing) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if m.fetch(ctx) != nil {
		return // tried again with the next question
	}
	if m.missing == nil {
		m.missing = map[string]bool{}
	}
	for c := range missing { // one that was replaced by a forced push will not come
		m.missing[c] = true
	}
}

// linked is the request of a review as the server needs it.
type linked struct {
	*mergeRequest
	home string
}

func (l linked) Discussions(ctx context.Context) ([]forge.Discussion, error) {
	return l.discussions(ctx, l.home)
}

func (l linked) FileLink(commit, path string, line int) string {
	return l.mr.FileLink(commit, path, line)
}

func (l linked) Send(ctx context.Context, m forge.Message) (link string, err error) {
	err = l.write(ctx, func(c client, project string, number int) error {
		link, err = c.Send(ctx, project, number, m)
		return err
	})
	return link, err
}

func (l linked) Resolve(ctx context.Context, d forge.Discussion, resolved bool) error {
	return l.write(ctx, func(c client, project string, number int) error { return c.Resolve(ctx, project, number, d, resolved) })
}

func (l linked) Reply(ctx context.Context, d forge.Discussion, body string) error {
	return l.write(ctx, func(c client, project string, number int) error { return c.Reply(ctx, project, number, d, body) })
}

func (l linked) Edit(ctx context.Context, d forge.Discussion, body string) error {
	return l.write(ctx, func(c client, project string, number int) error { return c.Edit(ctx, project, number, d, body) })
}

// write changes something in the request.
func (l linked) write(ctx context.Context, do func(c client, project string, number int) error) error {
	site := l.mr.Address()
	tokens, err := l.svc.tokens(l.home, site)
	if err != nil {
		return err
	}
	_, err = ask(ctx, l.mergeRequest, tokens, func(c client, _ context.Context, project string, number int) (struct{}, error) {
		return struct{}{}, do(c, project, number)
	})
	if errors.Is(err, forge.ErrNoAccess) {
		return fmt.Errorf("%w. The token has to be one that can write: run `rabbithole init %s %s` and enter a new one; it replaces the old one", err, l.svc.id, site)
	}
	return err
}

// beforeMerge compares with the target branch as it was before the merge: the one of
// now has the changes already, so nothing would be left to review.
func (m *mergeRequest) beforeMerge(ctx context.Context, d forge.Details) {
	// Mostly the commits of the request bring it; a server may refuse to give a single commit.
	ref, err := m.git.RevParse(ctx, d.MergedInto)
	if err != nil {
		ref = m.ref() + "-base"
		err = m.git.FetchRef(ctx, m.remote, d.MergedInto, ref)
	}
	if err != nil {
		m.about.Notes = append(m.about.Notes, fmt.Sprintf("%s is merged, and %s before the merge could not be fetched: the changes may look empty", m.mr.Name(), d.TargetBranch))
		return
	}
	m.rg.BaseAt = ref
	m.about.Notes = append(m.about.Notes, fmt.Sprintf("%s is merged: compared with %s as it was before", m.mr.Name(), d.TargetBranch))
}

// branch prefers the branch of the remote to a local one, which may be old.
func (m *mergeRequest) branch(ctx context.Context, name string) string {
	if strings.HasPrefix(name, m.remote+"/") {
		return name
	}
	if _, err := m.git.RevParse(ctx, "refs/remotes/"+m.remote+"/"+name); err == nil {
		return m.remote + "/" + name
	}
	return name
}

// findClone looks in the current folder, then in repositories reviewed before.
func findClone(ctx context.Context, mr request, o mrOptions) (*gitx.Runner, string, error) {
	g, err := gitx.Open(ctx, o.repo)
	if err != nil && o.repoGiven {
		return nil, "", err
	}
	if err == nil {
		// An alias of ssh, or a separate host for it, is fine here: the person has chosen the folder.
		if remote := remoteOf(ctx, g, mr, forge.SamePath); remote != "" {
			return g, remote, nil
		}
		if o.repoGiven {
			return nil, "", fmt.Errorf("%s has no remote for %s on %s", g.Root, mr.Path(), mr.Host())
		}
	}
	known, err := appdir.KnownRepos()
	if err != nil {
		return nil, "", err
	}
	for _, root := range known {
		g, err := gitx.Open(ctx, root)
		if err != nil {
			continue // moved or deleted
		}
		if remote := remoteOf(ctx, g, mr, forge.SameProject); remote != "" {
			return g, remote, nil
		}
	}
	return nil, "", fmt.Errorf("no clone of %s found: run this in its folder, or pass --repo. Clones that were reviewed once are found from anywhere", mr.Path())
}

// remoteOf returns the remote that is the project of mr for sure, or else at least as likely as worst.
func remoteOf(ctx context.Context, g *gitx.Runner, mr request, worst forge.Match) string {
	remotes, _ := g.Remotes(ctx)
	best, found := forge.Other, ""
	for _, r := range remotes {
		for _, url := range g.RemoteURLs(ctx, r) {
			if m := mr.Match(url); m >= worst && m > best {
				best, found = m, r
			}
		}
	}
	return found
}

// secret is the key of a token; each site has its own.
func (s *codeHost) secret(site string) string { return s.id + ":" + site }

// oldWriteSecret is the key of a second token, only for writing, that v0.53 and v0.54 have
// asked for. One is enough: it can read, too.
func (s *codeHost) oldWriteSecret(site string) string { return s.id + "-write:" + site }

// tokens returns the saved ones for a site, the one that can do more first.
func (s *codeHost) tokens(home, site string) ([]string, error) {
	var out []string
	for _, key := range []string{s.oldWriteSecret(site), s.secret(site)} {
		t, err := config.LoadSecret(home, key)
		if err != nil {
			return nil, err
		}
		if t != "" {
			out = append(out, t)
		}
	}
	return out, nil
}

// initService asks for the token of a site and saves it if it works. It replaces all
// that were saved before.
func initService(ctx context.Context, dir, address string, ask *prompt, svc *codeHost) error {
	site, err := forge.ParseSite(svc.name, address)
	if err != nil {
		return err
	}
	if !ask.terminal {
		return errors.New("a token can be entered in a terminal only")
	}
	old, err := svc.tokens(dir, site) // is the file usable?
	if err != nil {
		return err
	}
	save := func(token string) error {
		if err := config.SaveSecret(dir, svc.secret(site), token); err != nil {
			return err
		}
		return config.SaveSecret(dir, svc.oldWriteSecret(site), "")
	}
	fmt.Fprintf(ask.out, "One token for %s is enough: rabbithole reads your %ss with it, their descriptions and discussions,\nand sends your comments, replies and decisions, but only when you click so. %s\n\n", site, svc.request, svc.token(site))
	text := "Token (hidden): "
	if len(old) > 0 {
		text = "New token (hidden; empty removes the saved one): "
	}
	token, err := ask.readSecret(ctx, text)
	if err != nil {
		return err
	}
	if token = strings.TrimSpace(token); token == "" {
		if len(old) == 0 {
			return errors.New("no token entered, nothing is saved")
		}
		if err := save(""); err != nil {
			return err
		}
		fmt.Fprintln(ask.out, "✓ Removed the token")
		return nil
	}
	c := svc.client(site, token)
	user, err := c.User(ctx)
	if err != nil {
		return fmt.Errorf("the token is not saved: %w", err)
	}
	if err := save(token); err != nil {
		return err
	}
	fmt.Fprintf(ask.out, "✓ Signed in as %s. The token is saved in %s, readable only by you\n", user, dir)
	if c.OnlyReads(ctx) {
		fmt.Fprintln(ask.out, "! This token can only read: you see discussions, but cannot send, reply or resolve. For that run this again with the scope api")
	}
	return nil
}
