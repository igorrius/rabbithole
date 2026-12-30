// Package github understands links to pull requests of GitHub, also of GitHub
// Enterprise, and reads what GitHub knows about them; it writes only comments the
// reviewer sends.
package github

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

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

// FileLink leads to a line of a file in a commit.
func (p PR) FileLink(commit, path string, line int) string {
	return fmt.Sprintf("%s/%s/blob/%s/%s#L%d", p.Site, (&url.URL{Path: p.Project}).EscapedPath(), commit, forge.EscapePath(path), line)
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
	Web   string // its address, for links
	API   string // that of its API
	Token string
	HTTP  *http.Client // nil: the default one
}

// NewClient asks the GitHub at the address site.
func NewClient(site, token string) Client {
	api := site + "/api/v3"
	if host, ok := strings.CutPrefix(site, "https://"); ok && (site == Site || strings.HasSuffix(host, ".ghe.com")) {
		api = "https://api." + host
	}
	return Client{Web: site, API: api, Token: token}
}

func (c Client) question(path string) forge.Question {
	h := http.Header{"Accept": {"application/vnd.github+json"}, "X-Github-Api-Version": {"2022-11-28"}}
	if c.Token != "" {
		h.Set("Authorization", "Bearer "+c.Token)
	}
	// A renamed repository is answered with a redirect on the same server.
	return forge.Question{Service: "GitHub", URL: c.API + path, Header: h, Secret: c.Token != "", Follow: true, HTTP: c.HTTP}
}

func (c Client) get(ctx context.Context, path string, into any) error {
	return forge.Get(ctx, c.question(path), into)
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

// Discussions reads what people have written in a pull request. Whether a discussion is
// resolved is known only with a token.
func (c Client) Discussions(ctx context.Context, project string, number int) ([]forge.Discussion, error) {
	type comment struct {
		ID   int64  `json:"id"`
		Body string `json:"body"`
		User struct {
			Login string `json:"login"`
		} `json:"user"`
		CreatedAt   time.Time `json:"created_at"`
		SubmittedAt time.Time `json:"submitted_at"` // of a review
		State       string    `json:"state"`        // of a review
		Path        string    `json:"path"`
		Side        string    `json:"side"`
		Line        int       `json:"line"` // none if it has changed since
		Commit      string    `json:"commit_id"`
		FirstLine   int       `json:"original_line"`
		FirstCommit string    `json:"original_commit_id"`
		ReplyTo     int64     `json:"in_reply_to_id"`
		Subject     string    `json:"subject_type"`
	}
	read := func(what string) ([]comment, error) {
		return forge.All[comment](fmt.Sprintf("/repos/%s/%s", (&url.URL{Path: project}).EscapedPath(), what),
			func(path string, into any) error { return c.get(ctx, path, into) })
	}
	link := PR{Site: c.Web, Project: project, Number: number}.Link()
	note := func(x comment, anchor string) forge.Note {
		at := x.CreatedAt
		if at.IsZero() {
			at = x.SubmittedAt
		}
		// GitHub itself calls a deleted account so.
		return forge.Note{ID: strconv.FormatInt(x.ID, 10), Author: cmp.Or(x.User.Login, "ghost"), Body: x.Body, CreatedAt: at, Link: fmt.Sprintf("%s#%s%d", link, anchor, x.ID)}
	}

	onLines, err := read(fmt.Sprintf("pulls/%d/comments", number))
	if err != nil {
		return nil, err
	}
	var out []forge.Discussion
	first := map[int64]int{}
	for _, x := range onLines {
		n := note(x, "discussion_r")
		if i, ok := first[x.ReplyTo]; ok {
			out[i].Notes = append(out[i].Notes, n)
			continue
		}
		d := forge.Discussion{ID: strconv.FormatInt(x.ID, 10), Path: x.Path, Side: "new", Line: x.Line, Commit: x.Commit, Notes: []forge.Note{n}}
		if x.Line == 0 {
			d.Line, d.Commit = x.FirstLine, x.FirstCommit
		}
		if x.Side == "LEFT" {
			d.Side = "old"
		}
		if x.Subject == "file" {
			d.Line = 0
		}
		first[x.ID] = len(out)
		out = append(out, d)
	}

	if c.Token != "" && len(out) > 0 {
		// Without the state they are still worth reading.
		if threads, err := c.threads(ctx, project, number); err == nil {
			for i := range out {
				t := threads[out[i].ID]
				out[i].Thread, out[i].Resolved = t.ID, t.Resolved
			}
		}
	}

	var general []forge.Discussion
	for _, from := range []struct{ what, anchor string }{
		{fmt.Sprintf("pulls/%d/reviews", number), "pullrequestreview-"},
		{fmt.Sprintf("issues/%d/comments", number), "issuecomment-"},
	} {
		list, err := read(from.what)
		if err != nil {
			return nil, err
		}
		for _, x := range list {
			if strings.TrimSpace(x.Body) != "" && x.State != "PENDING" {
				general = append(general, forge.Discussion{ID: from.anchor + strconv.FormatInt(x.ID, 10), Notes: []forge.Note{note(x, from.anchor)}})
			}
		}
	}
	slices.SortStableFunc(general, func(a, b forge.Discussion) int { return a.Notes[0].CreatedAt.Compare(b.Notes[0].CreatedAt) })
	return append(out, general...), nil
}

type thread struct {
	ID       string `json:"id"`
	Resolved bool   `json:"isResolved"`
	Comments struct {
		Nodes []struct {
			ID int64 `json:"databaseId"`
		} `json:"nodes"`
	} `json:"comments"`
}

// threads returns the discussions on lines by the ID of their first comment. Only the
// other API of GitHub knows whether they are resolved.
func (c Client) threads(ctx context.Context, project string, number int) (map[string]thread, error) {
	owner, name, _ := strings.Cut(project, "/")
	out := map[string]thread{}
	after := any(nil)
	for range 20 {
		var got struct {
			Repository struct {
				PullRequest struct {
					ReviewThreads struct {
						PageInfo struct {
							HasNextPage bool   `json:"hasNextPage"`
							EndCursor   string `json:"endCursor"`
						} `json:"pageInfo"`
						Nodes []thread `json:"nodes"`
					} `json:"reviewThreads"`
				} `json:"pullRequest"`
			} `json:"repository"`
		}
		err := c.graph(ctx, `query($owner: String!, $name: String!, $number: Int!, $after: String) {
			repository(owner: $owner, name: $name) { pullRequest(number: $number) { reviewThreads(first: 100, after: $after) {
				pageInfo { hasNextPage endCursor } nodes { id isResolved comments(first: 1) { nodes { databaseId } } } } } } }`,
			map[string]any{"owner": owner, "name": name, "number": number, "after": after}, &got)
		if err != nil {
			return nil, err
		}
		page := got.Repository.PullRequest.ReviewThreads
		for _, t := range page.Nodes {
			if len(t.Comments.Nodes) > 0 {
				out[strconv.FormatInt(t.Comments.Nodes[0].ID, 10)] = t
			}
		}
		if !page.PageInfo.HasNextPage {
			break
		}
		after = page.PageInfo.EndCursor
	}
	return out, nil
}

// graph asks the GraphQL API, which reports errors in an answer that looks fine.
func (c Client) graph(ctx context.Context, query string, variables map[string]any, into any) error {
	q := c.question("")
	q.URL = strings.TrimSuffix(c.API, "/v3") + "/graphql"
	var got struct {
		Data   any `json:"data"`
		Errors []struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"errors"`
	}
	got.Data = into
	if err := forge.Post(ctx, q, map[string]any{"query": query, "variables": variables}, &got); err != nil {
		return err
	}
	if len(got.Errors) == 0 {
		return nil
	}
	kind := forge.ErrRefused
	switch e := got.Errors[0]; e.Type {
	case "FORBIDDEN", "INSUFFICIENT_SCOPES", "NOT_FOUND":
		kind = forge.ErrNoAccess
	case "RATE_LIMITED":
		kind = forge.ErrLimit
	}
	return fmt.Errorf("GitHub: %w: %s", kind, got.Errors[0].Message)
}

// Resolve closes a discussion or opens it again.
func (c Client) Resolve(ctx context.Context, _ string, _ int, d forge.Discussion, resolved bool) error {
	do := "resolveReviewThread"
	if !resolved {
		do = "unresolveReviewThread"
	}
	var ignored any
	return c.graph(ctx, fmt.Sprintf("mutation($id: ID!) { %s(input: {threadId: $id}) { thread { id } } }", do), map[string]any{"id": d.Thread}, &ignored)
}

// Reply adds a message to a discussion. A general comment has no replies on GitHub, so
// the message becomes the next one.
func (c Client) Reply(ctx context.Context, project string, number int, d forge.Discussion, body string) error {
	path := fmt.Sprintf("/repos/%s/issues/%d/comments", (&url.URL{Path: project}).EscapedPath(), number)
	if d.Path != "" {
		path = fmt.Sprintf("/repos/%s/pulls/%d/comments/%s/replies", (&url.URL{Path: project}).EscapedPath(), number, d.ID)
	}
	var ignored any
	return forge.Post(ctx, c.question(path), map[string]any{"body": body}, &ignored)
}

// Send writes a comment of the reviewer and returns a link to it.
func (c Client) Send(ctx context.Context, project string, number int, m forge.Message) (string, error) {
	repo := "/repos/" + (&url.URL{Path: project}).EscapedPath()
	path, anchor := fmt.Sprintf("%s/issues/%d/comments", repo, number), "issuecomment-"
	body := map[string]any{"body": m.Body}
	if l := m.Line; l != nil {
		path, anchor = fmt.Sprintf("%s/pulls/%d/comments", repo, number), "discussion_r"
		body["commit_id"], body["path"], body["line"], body["side"] = l.Head, l.NewPath, l.NewNo, "RIGHT"
		if l.NewNo == 0 {
			body["line"], body["side"] = l.OldNo, "LEFT"
		}
	}
	var got struct {
		ID int64 `json:"id"`
	}
	if err := forge.Post(ctx, c.question(path), body, &got); err != nil {
		return "", err
	}
	return fmt.Sprintf("%s#%s%d", PR{Site: c.Web, Project: project, Number: number}.Link(), anchor, got.ID), nil
}

// OnlyReads is always false: GitHub does not tell what a token may do.
func (c Client) OnlyReads(context.Context) bool { return false }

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

// Edit replaces the text of the first message of a discussion.
func (c Client) Edit(ctx context.Context, project string, _ int, d forge.Discussion, body string) error {
	kind := "issues"
	if d.Path != "" {
		kind = "pulls"
	}
	var ignored any
	return forge.Patch(ctx, c.question(fmt.Sprintf("/repos/%s/%s/comments/%s", (&url.URL{Path: project}).EscapedPath(), kind, d.Notes[0].ID)), map[string]any{"body": body}, &ignored)
}
