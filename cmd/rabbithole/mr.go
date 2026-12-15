package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/igorrius/rabbithole/internal/appdir"
	"github.com/igorrius/rabbithole/internal/config"
	"github.com/igorrius/rabbithole/internal/gitlab"
	"github.com/igorrius/rabbithole/internal/gitx"
)

// mergeRequest is a merge request of GitLab in a local clone.
type mergeRequest struct {
	git    *gitx.Runner
	remote string
	mr     gitlab.MR
	// task is the title and the description, if GitLab has told them.
	task  string
	rg    gitx.Range
	about gitx.About
}

func (m *mergeRequest) ref() string {
	return fmt.Sprintf("%s%s/merge-requests/%d", gitx.OwnRefs, m.remote, m.mr.Number)
}

// pull gets the commits of the merge request. No branch is changed.
func (m *mergeRequest) pull(ctx context.Context) error {
	return m.git.FetchRef(ctx, m.remote, fmt.Sprintf("refs/merge-requests/%d/head", m.mr.Number), m.ref())
}

type mrOptions struct {
	repo      string
	repoGiven bool // look nowhere else
	base      string
	fetch     bool
	home      string
	client    func(site, token string) gitlab.Client
	progress  func(format string, args ...any)
}

// openMergeRequest finds the clone of a merge request and gets its commits.
func openMergeRequest(ctx context.Context, link string, o mrOptions) (*mergeRequest, error) {
	mr, err := gitlab.ParseLink(link)
	if err != nil {
		return nil, err
	}
	m := &mergeRequest{mr: mr, about: gitx.About{Name: mr.Name(), Link: mr.Link()}}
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

// details finds the target branch and the task. Only GitLab itself knows them.
func (m *mergeRequest) details(ctx context.Context, o mrOptions) error {
	var d gitlab.Details
	var err error
	if o.fetch {
		token, lerr := config.LoadSecret(o.home, gitlabSecret(m.mr.Site))
		if lerr != nil {
			return lerr
		}
		o.progress("asking %s about %s", m.mr.Host(), m.mr.Name())
		if d, err = o.client(m.mr.Site, token).Details(ctx, m.mr); err == nil {
			m.task = strings.TrimSpace(d.Title + "\n\n" + d.Description)
		} else if token != "" {
			m.about.Notes = append(m.about.Notes, fmt.Sprintf("GitLab did not tell about %s: %v", m.mr.Name(), err))
		}
	}
	if o.base != "" {
		m.rg.BaseRef = m.branch(ctx, o.base)
		return nil
	}
	if d.TargetBranch != "" {
		m.rg.BaseRef = m.remote + "/" + d.TargetBranch
		return nil
	}
	if m.rg.BaseRef, err = m.git.RemoteDefault(ctx, m.remote, o.fetch); err != nil {
		return fmt.Errorf("%w; name the target branch with --base", err)
	}
	m.about.Notes = append(m.about.Notes, fmt.Sprintf("Compared with %s: git does not know the target branch. Use --base, or `rabbithole init gitlab %s`", m.rg.BaseRef, m.mr.Site))
	return nil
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
func findClone(ctx context.Context, mr gitlab.MR, o mrOptions) (*gitx.Runner, string, error) {
	g, err := gitx.Open(ctx, o.repo)
	if err != nil && o.repoGiven {
		return nil, "", err
	}
	if err == nil {
		// An alias of ssh, or a separate host for it, is fine here: the person has chosen the folder.
		if remote := remoteOf(ctx, g, mr, gitlab.SamePath); remote != "" {
			return g, remote, nil
		}
		if o.repoGiven {
			return nil, "", fmt.Errorf("%s has no remote for %s on %s", g.Root, mr.Project, mr.Host())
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
		if remote := remoteOf(ctx, g, mr, gitlab.SameProject); remote != "" {
			return g, remote, nil
		}
	}
	return nil, "", fmt.Errorf("no clone of %s found: run this in its folder, or pass --repo. Clones that were reviewed once are found from anywhere", mr.Project)
}

// remoteOf returns the remote that is the project of mr for sure, or else at least as likely as worst.
func remoteOf(ctx context.Context, g *gitx.Runner, mr gitlab.MR, worst gitlab.Match) string {
	remotes, _ := g.Remotes(ctx)
	best, found := gitlab.Other, ""
	for _, r := range remotes {
		for _, url := range g.RemoteURLs(ctx, r) {
			if m := mr.Match(url); m >= worst && m > best {
				best, found = m, r
			}
		}
	}
	return found
}

func gitlabClient(site, token string) gitlab.Client { return gitlab.Client{Site: site, Token: token} }

// gitlabSecret is the key of a token; each site has its own.
func gitlabSecret(site string) string { return "gitlab:" + site }

// initGitLab asks for a token to read merge requests and saves it if it works.
func initGitLab(ctx context.Context, dir, address string, ask *prompt, client func(site, token string) gitlab.Client) error {
	site, err := gitlab.ParseSite(address)
	if err != nil {
		return err
	}
	if !ask.terminal {
		return errors.New("a token can be entered in a terminal only")
	}
	old, err := config.LoadSecret(dir, gitlabSecret(site)) // is the file usable?
	if err != nil {
		return err
	}
	fmt.Fprintf(ask.out, "rabbithole reads merge requests of %s with a token: the target branch, the title and the description.\nIt never writes there. Create a token with the scope read_api only:\n\n  %s/-/user_settings/personal_access_tokens?name=rabbithole&scopes=read_api\n\n", site, site)
	text := "Token (hidden): "
	if old != "" {
		text = "New token (hidden; empty removes the saved one): "
	}
	token, err := ask.readSecret(ctx, text)
	if err != nil {
		return err
	}
	if token = strings.TrimSpace(token); token == "" {
		if old == "" {
			return errors.New("no token entered, nothing is saved")
		}
		if err := config.SaveSecret(dir, gitlabSecret(site), ""); err != nil {
			return err
		}
		fmt.Fprintln(ask.out, "✓ Removed the token")
		return nil
	}
	user, err := client(site, token).User(ctx)
	if err != nil {
		return fmt.Errorf("the token is not saved: %w", err)
	}
	if err := config.SaveSecret(dir, gitlabSecret(site), token); err != nil {
		return err
	}
	fmt.Fprintf(ask.out, "✓ Signed in as %s. The token is saved in %s, readable only by you\n", user, dir)
	return nil
}
