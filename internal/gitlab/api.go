package gitlab

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/igorrius/rabbithole/internal/forge"
)

// Client asks one GitLab. Without a token only public projects can be read.
type Client struct {
	Site  string
	Token string
	HTTP  *http.Client // nil: the default one
}

func (c Client) question(path string) forge.Question {
	h := http.Header{}
	if c.Token != "" {
		h.Set("PRIVATE-TOKEN", c.Token)
	}
	return forge.Question{Service: "GitLab", URL: c.Site + "/api/v4" + path, Header: h, Secret: c.Token != "", HTTP: c.HTTP}
}

func (c Client) get(ctx context.Context, path string, into any) error {
	return forge.Get(ctx, c.question(path), into)
}

// Details reads a merge request.
func (c Client) Details(ctx context.Context, project string, number int) (forge.Details, error) {
	var d struct {
		Title        string `json:"title"`
		Description  string `json:"description"`
		TargetBranch string `json:"target_branch"`
		State        string `json:"state"`
		DiffRefs     struct {
			BaseSHA string `json:"base_sha"`
		} `json:"diff_refs"`
	}
	if err := c.get(ctx, fmt.Sprintf("/projects/%s/merge_requests/%d", url.PathEscape(project), number), &d); err != nil {
		return forge.Details{}, err
	}
	if d.TargetBranch == "" {
		return forge.Details{}, errors.New("ask GitLab: the answer has no target branch")
	}
	out := forge.Details{Title: d.Title, Description: d.Description, TargetBranch: d.TargetBranch}
	if d.State == "merged" {
		out.MergedInto = d.DiffRefs.BaseSHA
	}
	return out, nil
}

// Discussions reads what people have written in a merge request. GitLab wants a token
// for that even if the project is public.
func (c Client) Discussions(ctx context.Context, project string, number int) ([]forge.Discussion, error) {
	type discussion struct {
		ID    string `json:"id"`
		Notes []struct {
			ID     int64  `json:"id"`
			Body   string `json:"body"`
			System bool   `json:"system"`
			Author struct {
				Name     string `json:"name"`
				Username string `json:"username"`
			} `json:"author"`
			CreatedAt  time.Time `json:"created_at"`
			Resolvable bool      `json:"resolvable"`
			Resolved   bool      `json:"resolved"`
			Position   *struct {
				HeadSHA string `json:"head_sha"`
				BaseSHA string `json:"base_sha"`
				NewPath string `json:"new_path"`
				OldLine int    `json:"old_line"`
				NewLine int    `json:"new_line"`
			} `json:"position"`
		} `json:"notes"`
	}
	list, err := forge.All[discussion](fmt.Sprintf("/projects/%s/merge_requests/%d/discussions", url.PathEscape(project), number),
		func(path string, into any) error { return c.get(ctx, path, into) })
	if err != nil {
		return nil, err
	}
	link := MR{Site: c.Site, Project: project, Number: number}.Link()
	var out []forge.Discussion
	for _, d := range list {
		one := forge.Discussion{ID: d.ID, Resolved: true}
		resolvable := false
		for _, n := range d.Notes {
			if n.System { // "added 1 commit"
				continue
			}
			if p := n.Position; p != nil && len(one.Notes) == 0 {
				one.Path, one.Side, one.Line, one.Commit, one.Base = p.NewPath, "new", p.NewLine, p.HeadSHA, p.BaseSHA
				if p.NewLine == 0 && p.OldLine > 0 {
					one.Side, one.Line = "old", p.OldLine
				}
			}
			if n.Resolvable {
				resolvable = true
				one.Resolved = one.Resolved && n.Resolved
			}
			one.Notes = append(one.Notes, forge.Note{ID: strconv.FormatInt(n.ID, 10), Author: cmp.Or(n.Author.Name, n.Author.Username), Body: n.Body, CreatedAt: n.CreatedAt, Link: fmt.Sprintf("%s#note_%d", link, n.ID)})
		}
		one.Resolved = one.Resolved && resolvable
		if resolvable {
			one.Thread = d.ID
		}
		if len(one.Notes) > 0 {
			out = append(out, one)
		}
	}
	return out, nil
}

// Send writes a comment of the reviewer and returns a link to it.
func (c Client) Send(ctx context.Context, project string, number int, m forge.Message) (string, error) {
	base := fmt.Sprintf("/projects/%s/merge_requests/%d", url.PathEscape(project), number)
	link := func(id int64) string {
		return fmt.Sprintf("%s#note_%d", MR{Site: c.Site, Project: project, Number: number}.Link(), id)
	}
	if m.Line == nil && !m.Thread {
		var n struct {
			ID int64 `json:"id"`
		}
		if err := forge.Post(ctx, c.question(base+"/notes"), map[string]any{"body": m.Body}, &n); err != nil {
			return "", err
		}
		return link(n.ID), nil
	}
	body := map[string]any{"body": m.Body}
	if l := m.Line; l != nil {
		at, err := c.version(ctx, base, l.Head)
		if err != nil {
			return "", err
		}
		// GitLab keeps the base of the last push, also when a part of the branch has been
		// merged since, or the review has another one.
		if base, _ := at["base_sha"].(string); base != l.Base && l.Against != nil {
			if l, err = l.Against(ctx, base); err != nil {
				return "", fmt.Errorf("GitLab: %w: %w", forge.ErrRefused, err)
			}
		}
		at["position_type"], at["old_path"], at["new_path"] = "text", l.OldPath, l.NewPath
		// An unchanged line needs both numbers, a changed one only its own.
		if l.OldNo > 0 {
			at["old_line"] = l.OldNo
		}
		if l.NewNo > 0 {
			at["new_line"] = l.NewNo
		}
		body["position"] = at
	}
	var d struct {
		Notes []struct {
			ID int64 `json:"id"`
		} `json:"notes"`
	}
	if err := forge.Post(ctx, c.question(base+"/discussions"), body, &d); err != nil {
		return "", err
	}
	if len(d.Notes) == 0 {
		return MR{Site: c.Site, Project: project, Number: number}.Link(), nil
	}
	return link(d.Notes[0].ID), nil
}

// Resolve closes a discussion or opens it again.
func (c Client) Resolve(ctx context.Context, project string, number int, d forge.Discussion, resolved bool) error {
	var ignored any
	return forge.Put(ctx, c.question(fmt.Sprintf("/projects/%s/merge_requests/%d/discussions/%s", url.PathEscape(project), number, url.PathEscape(d.Thread))), map[string]any{"resolved": resolved}, &ignored)
}

// Reply adds a message to a discussion.
func (c Client) Reply(ctx context.Context, project string, number int, d forge.Discussion, body string) error {
	var ignored any
	return forge.Post(ctx, c.question(fmt.Sprintf("/projects/%s/merge_requests/%d/discussions/%s/notes", url.PathEscape(project), number, url.PathEscape(d.ID))), map[string]any{"body": body}, &ignored)
}

// version returns the commits GitLab compares for a head, as a position needs them.
func (c Client) version(ctx context.Context, request, head string) (map[string]any, error) {
	type version struct {
		Head  string `json:"head_commit_sha"`
		Base  string `json:"base_commit_sha"`
		Start string `json:"start_commit_sha"`
	}
	all, err := forge.All[version](request+"/versions", func(path string, into any) error { return c.get(ctx, path, into) })
	if err != nil {
		return nil, err
	}
	for _, v := range all {
		if v.Head == head {
			return map[string]any{"head_sha": v.Head, "base_sha": v.Base, "start_sha": v.Start}, nil
		}
	}
	return nil, fmt.Errorf("GitLab: %w: the merge request does not have the commit under review", forge.ErrRefused)
}

// OnlyReads tells that the token surely cannot write.
func (c Client) OnlyReads(ctx context.Context) bool {
	var t struct {
		Scopes []string `json:"scopes"`
	}
	// Other kinds of tokens and an old GitLab do not tell.
	return c.get(ctx, "/personal_access_tokens/self", &t) == nil && len(t.Scopes) > 0 && !slices.Contains(t.Scopes, "api")
}

// User returns the name of the owner of the token: a way to check it.
func (c Client) User(ctx context.Context) (string, error) {
	var u struct {
		Username string `json:"username"`
	}
	if err := c.get(ctx, "/user", &u); err != nil {
		return "", err
	}
	return u.Username, nil
}

// Edit replaces the text of the first message of a discussion.
func (c Client) Edit(ctx context.Context, project string, number int, d forge.Discussion, body string) error {
	var ignored any
	return forge.Put(ctx, c.question(fmt.Sprintf("/projects/%s/merge_requests/%d/notes/%s", url.PathEscape(project), number, url.PathEscape(d.Notes[0].ID))), map[string]any{"body": body}, &ignored)
}
