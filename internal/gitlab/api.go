package gitlab

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Details are what git does not know about a merge request.
type Details struct {
	Title        string `json:"title"`
	Description  string `json:"description"`
	TargetBranch string `json:"target_branch"`
}

var (
	// ErrNoAccess means that the project is private, or the token is wrong or has no rights.
	ErrNoAccess = errors.New("GitLab gives no access")
	// ErrNotSafe means that a token would be sent in the open.
	ErrNotSafe = errors.New("a token is sent over https only")
)

const maxAnswer = 4 << 20

// Client asks one GitLab. Without a token only public projects can be read.
type Client struct {
	Site  string
	Token string
	HTTP  *http.Client // nil: the default one
}

// get reads one answer. Redirects are refused, so a token never goes to another server.
func (c Client) get(ctx context.Context, path string, into any) error {
	if c.Token != "" && !strings.HasPrefix(c.Site, "https://") {
		return ErrNotSafe
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.Site+"/api/v4"+path, nil)
	if err != nil {
		return fmt.Errorf("ask GitLab: %w", err)
	}
	if c.Token != "" {
		req.Header.Set("PRIVATE-TOKEN", c.Token)
	}
	hc := http.Client{}
	if c.HTTP != nil {
		hc = *c.HTTP
	}
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := hc.Do(req)
	if err != nil {
		return fmt.Errorf("ask GitLab: %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	switch {
	case res.StatusCode == http.StatusUnauthorized, res.StatusCode == http.StatusForbidden, res.StatusCode == http.StatusNotFound,
		res.StatusCode >= 300 && res.StatusCode < 400: // to a sign-in page
		return fmt.Errorf("%w (%s)", ErrNoAccess, res.Status)
	case res.StatusCode != http.StatusOK:
		return fmt.Errorf("ask GitLab: %s", res.Status)
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, maxAnswer)).Decode(into); err != nil {
		return errors.New("ask GitLab: the answer is not that of its API")
	}
	return nil
}

// Details reads a merge request.
func (c Client) Details(ctx context.Context, m MR) (Details, error) {
	var d Details
	if err := c.get(ctx, fmt.Sprintf("/projects/%s/merge_requests/%d", url.PathEscape(m.Project), m.Number), &d); err != nil {
		return Details{}, err
	}
	if d.TargetBranch == "" {
		return Details{}, errors.New("ask GitLab: the answer has no target branch")
	}
	return d, nil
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
