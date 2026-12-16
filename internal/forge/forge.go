// Package forge is what GitLab and GitHub have in common for rabbithole: reading,
// never writing, and finding the clone of a project.
package forge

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

// Details are what git does not know about a merge request or a pull request.
type Details struct {
	Title, Description, TargetBranch string
	// MergedInto is the commit of the target branch before the merge, if it is merged:
	// the branch of now has the changes already.
	MergedInto string
}

// Discussion is what people have written about one place of a request, or about all of it.
type Discussion struct {
	ID string `json:"id"`
	// Path is empty for a general one; Line is 0 if there is no line for it.
	Path string `json:"path"`
	Side string `json:"side"` // "old" or "new"
	Line int    `json:"line"`
	// Commit is the head the line belongs to, as the service says: check it before use.
	Commit string `json:"-"`
	// Outdated: the line has changed since, or cannot be found.
	Outdated bool   `json:"outdated"`
	Resolved bool   `json:"resolved"`
	Notes    []Note `json:"notes"` // the first one and the replies
}

// Note is one message of a discussion.
type Note struct {
	Author    string    `json:"author"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"createdAt"`
	Link      string    `json:"link"`
}

const (
	pageSize = 100
	maxPages = 20 // nobody reads more
)

// All reads a list page by page; path is followed by the parameters of a page.
func All[T any](path string, get func(path string, into any) error) ([]T, error) {
	var all []T
	for page := 1; page <= maxPages; page++ {
		var got []T
		if err := get(fmt.Sprintf("%s?per_page=%d&page=%d", path, pageSize, page), &got); err != nil {
			return nil, err
		}
		all = append(all, got...)
		if len(got) < pageSize {
			break
		}
	}
	return all, nil
}

var (
	// ErrNoAccess means that the project is private, or the token is wrong or has no rights.
	ErrNoAccess = errors.New("no access")
	// ErrLimit means that too many questions were asked for now.
	ErrLimit = errors.New("too many requests for now")
	// ErrNotSafe means that a token would be sent in the open.
	ErrNotSafe = errors.New("a token is sent over https only")
)

const maxAnswer = 4 << 20

// Question is one GET request to an API.
type Question struct {
	Service string // named in errors
	URL     string
	Header  http.Header
	// Secret tells that a header has a token.
	Secret bool
	// Follow allows redirects within the same server. Others are always refused, so a
	// token never goes to another server.
	Follow bool
	HTTP   *http.Client // nil: the default one
}

// Get reads the answer to a question.
func Get(ctx context.Context, q Question, into any) error {
	if q.Secret && !strings.HasPrefix(q.URL, "https://") {
		return ErrNotSafe
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, q.URL, nil)
	if err != nil {
		return fmt.Errorf("ask %s: %w", q.Service, err)
	}
	if q.Header != nil {
		req.Header = q.Header
	}
	hc := http.Client{}
	if q.HTTP != nil {
		hc = *q.HTTP
	}
	hc.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if q.Follow && len(via) < 5 && next.URL.Scheme == req.URL.Scheme && next.URL.Host == req.URL.Host {
			return nil
		}
		return http.ErrUseLastResponse
	}
	res, err := hc.Do(req)
	if err != nil {
		return fmt.Errorf("ask %s: %w", q.Service, err)
	}
	defer func() { _ = res.Body.Close() }()
	switch {
	case res.StatusCode == http.StatusTooManyRequests,
		res.StatusCode == http.StatusForbidden && res.Header.Get("X-RateLimit-Remaining") == "0":
		return fmt.Errorf("%s: %w (%s)", q.Service, ErrLimit, res.Status)
	case res.StatusCode == http.StatusUnauthorized, res.StatusCode == http.StatusForbidden, res.StatusCode == http.StatusNotFound,
		res.StatusCode >= 300 && res.StatusCode < 400: // to a sign-in page
		return fmt.Errorf("%s gives %w (%s)", q.Service, ErrNoAccess, res.Status)
	case res.StatusCode != http.StatusOK:
		return fmt.Errorf("ask %s: %s", q.Service, res.Status)
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, maxAnswer)).Decode(into); err != nil {
		return fmt.Errorf("ask %s: the answer is not that of its API", q.Service)
	}
	return nil
}

// Match tells how sure it is that a remote is a project.
type Match int

// Matches from worst to best.
const (
	Other    Match = iota
	SamePath       // another host: an alias of ssh, or a separate host for it
	SameProject
)

// MatchRemote compares the address of a git remote with a project on a host.
func MatchRemote(siteHost, project, remote string) Match {
	host, path := splitRemote(remote)
	path = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	// GitLab may live under a path, such as example.com/gitlab/group/project: ssh does not have it.
	same := strings.EqualFold(path, project)
	if !same && strings.Contains(path, "/") {
		same = strings.HasSuffix(strings.ToLower(project), "/"+strings.ToLower(path)) && strings.EqualFold(host, siteHost)
	}
	switch {
	case !same || host == "":
		return Other
	case strings.EqualFold(host, siteHost):
		return SameProject
	}
	return SamePath
}

// splitRemote reads https://host/path, ssh://git@host:22/path and git@host:path.
func splitRemote(remote string) (host, path string) {
	if strings.Contains(remote, "://") {
		u, err := url.Parse(remote)
		if err != nil {
			return "", ""
		}
		return u.Hostname(), u.Path
	}
	host, path, ok := strings.Cut(remote, ":")
	if !ok || strings.Contains(host, "/") {
		return "", "" // a folder
	}
	return host[strings.LastIndex(host, "@")+1:], path
}

// IsLink tells a link from a git range.
func IsLink(arg string) bool {
	return strings.HasPrefix(arg, "https://") || strings.HasPrefix(arg, "http://")
}

// WithoutUser hides a name and a password in a link that is shown.
func WithoutUser(link string) string {
	if u, err := url.Parse(link); err == nil && u.User != nil {
		u.User = nil
		return u.String()
	}
	return link
}

// Host is the name of the server of a site, without a port.
func Host(site string) string {
	u, err := url.Parse(site)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

// ParseSite reads the address of a site: its host, with or without https://, or any link to it.
func ParseSite(service, address string) (string, error) {
	if !strings.Contains(address, "://") {
		address = "https://" + address
	}
	u, err := url.Parse(address)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("%q is not an address of %s, such as https://%s.example.com", WithoutUser(address), service, strings.ToLower(service))
	}
	if u.Scheme != "https" {
		return "", fmt.Errorf("%s: %w", u.Host, ErrNotSafe)
	}
	return "https://" + strings.ToLower(u.Host), nil
}
