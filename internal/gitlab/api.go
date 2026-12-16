package gitlab

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/igorrius/rabbithole/internal/forge"
)

// Client asks one GitLab. Without a token only public projects can be read.
type Client struct {
	Site  string
	Token string
	HTTP  *http.Client // nil: the default one
}

func (c Client) get(ctx context.Context, path string, into any) error {
	h := http.Header{}
	if c.Token != "" {
		h.Set("PRIVATE-TOKEN", c.Token)
	}
	return forge.Get(ctx, forge.Question{Service: "GitLab", URL: c.Site + "/api/v4" + path, Header: h, Secret: c.Token != "", HTTP: c.HTTP}, into)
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
				one.Path, one.Side, one.Line, one.Commit = p.NewPath, "new", p.NewLine, p.HeadSHA
				if p.NewLine == 0 && p.OldLine > 0 {
					one.Side, one.Line = "old", p.OldLine
				}
			}
			if n.Resolvable {
				resolvable = true
				one.Resolved = one.Resolved && n.Resolved
			}
			one.Notes = append(one.Notes, forge.Note{Author: cmp.Or(n.Author.Name, n.Author.Username), Body: n.Body, CreatedAt: n.CreatedAt, Link: fmt.Sprintf("%s#note_%d", link, n.ID)})
		}
		one.Resolved = one.Resolved && resolvable
		if len(one.Notes) > 0 {
			out = append(out, one)
		}
	}
	return out, nil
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
