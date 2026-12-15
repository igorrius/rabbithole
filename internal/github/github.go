// Package github understands links to pull requests of GitHub, also of GitHub
// Enterprise, and reads, never writes, what GitHub knows about them.
package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/igorrius/rabbithole/internal/forge"
)

// Site is the public GitHub.
const Site = "https://github.com"

// PR is a pull request a link leads to.
type PR struct {
	// Site is the address of GitHub.
	Site string
	// Project is owner/repository.
	Project string
	Number  int
}

// ParseLink reads a link to a pull request, also to one of its tabs.
func ParseLink(link string) (PR, error) {
	bad := fmt.Errorf("%q is not a link to a GitHub pull request; expected %s/<owner>/<repository>/pull/<number>", forge.WithoutUser(link), Site)
	u, err := url.Parse(strings.TrimSpace(link))
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return PR{}, bad
	}
	p := strings.Split(strings.TrimPrefix(u.Path, "/"), "/")
	if len(p) < 4 || p[0] == "" || p[1] == "" || p[2] != "pull" {
		return PR{}, bad
	}
	n, err := strconv.Atoi(p[3])
	if err != nil || n <= 0 {
		return PR{}, bad
	}
	site := u.Scheme + "://" + strings.ToLower(u.Host)
	if h := strings.ToLower(u.Hostname()); h == "github.com" || h == "www.github.com" {
		site = Site
	}
	return PR{Site: site, Project: p[0] + "/" + p[1], Number: n}, nil
}

// Address is the one of GitHub.
func (p PR) Address() string { return p.Site }

// Host is the name of the server without a port.
func (p PR) Host() string { return forge.Host(p.Site) }

// Path is owner/repository.
func (p PR) Path() string { return p.Project }

// ID is the number of the pull request.
func (p PR) ID() int { return p.Number }

// Link leads to the pull request.
func (p PR) Link() string {
	return fmt.Sprintf("%s/%s/pull/%d", p.Site, (&url.URL{Path: p.Project}).EscapedPath(), p.Number)
}

// Name is how people write it: repository#123.
func (p PR) Name() string {
	return fmt.Sprintf("%s#%d", p.Project[strings.LastIndex(p.Project, "/")+1:], p.Number)
}

// Ref is where GitHub keeps the commits of the pull request, also of one from a fork.
func (p PR) Ref() string { return fmt.Sprintf("refs/pull/%d/head", p.Number) }

// Match compares the address of a git remote with the repository.
func (p PR) Match(remote string) forge.Match { return forge.MatchRemote(p.Host(), p.Project, remote) }

// Client asks one GitHub. Without a token only public repositories can be read.
type Client struct {
	API   string // its address
	Token string
	HTTP  *http.Client // nil: the default one
}

// NewClient asks the GitHub at the address site.
func NewClient(site, token string) Client {
	api := site + "/api/v3"
	if host, ok := strings.CutPrefix(site, "https://"); ok && (site == Site || strings.HasSuffix(host, ".ghe.com")) {
		api = "https://api." + host
	}
	return Client{API: api, Token: token}
}

func (c Client) get(ctx context.Context, path string, into any) error {
	h := http.Header{"Accept": {"application/vnd.github+json"}, "X-Github-Api-Version": {"2022-11-28"}}
	if c.Token != "" {
		h.Set("Authorization", "Bearer "+c.Token)
	}
	// A renamed repository is answered with a redirect on the same server.
	return forge.Get(ctx, forge.Question{Service: "GitHub", URL: c.API + path, Header: h, Secret: c.Token != "", Follow: true, HTTP: c.HTTP}, into)
}

// Details reads a pull request.
func (c Client) Details(ctx context.Context, project string, number int) (forge.Details, error) {
	var d struct {
		Title  string `json:"title"`
		Body   string `json:"body"`
		Merged bool   `json:"merged"`
		Base   struct {
			Ref string `json:"ref"`
			SHA string `json:"sha"`
		} `json:"base"`
	}
	if err := c.get(ctx, fmt.Sprintf("/repos/%s/pulls/%d", (&url.URL{Path: project}).EscapedPath(), number), &d); err != nil {
		return forge.Details{}, err
	}
	if d.Base.Ref == "" {
		return forge.Details{}, errors.New("ask GitHub: the answer has no target branch")
	}
	out := forge.Details{Title: d.Title, Description: d.Body, TargetBranch: d.Base.Ref}
	if d.Merged {
		out.MergedInto = d.Base.SHA
	}
	return out, nil
}

// User returns the name of the owner of the token: a way to check it.
func (c Client) User(ctx context.Context) (string, error) {
	var u struct {
		Login string `json:"login"`
	}
	if err := c.get(ctx, "/user", &u); err != nil {
		return "", err
	}
	return u.Login, nil
}
