package gitlab

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"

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
