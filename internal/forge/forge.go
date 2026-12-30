// Package forge is what GitLab and GitHub have in common for rabbithole: asking their
// APIs, and finding the clone of a project. It writes only what the reviewer has confirmed.
package forge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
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
	// Base is the commit that one is compared with, to which lines of the old side belong;
	// empty if the service does not say.
	Base string `json:"-"`
	// Outdated: the line has changed since, or cannot be found.
	Outdated bool `json:"outdated"`
	// MovedFrom is the file it was written in, if its function is in another one now.
	MovedFrom string `json:"movedFrom,omitempty"`
	// RenamedFrom is the name its function had then, if it has another one now.
	RenamedFrom string `json:"renamedFrom,omitempty"`
	Resolved    bool   `json:"resolved"`
	// Thread names it when it is resolved or opened again; empty if that cannot be done.
	Thread string `json:"-"`
	// Comment is the one of this review it began with, or 0.
	Comment int64  `json:"comment,omitempty"`
	Notes   []Note `json:"notes"` // the first one and the replies
}

// Note is one message of a discussion.
type Note struct {
	// ID names it when it is edited.
	ID        string    `json:"-"`
	Author    string    `json:"author"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"createdAt"`
	Link      string    `json:"link"`
}

// Message is one comment of the reviewer on its way to a request.
type Message struct {
	Body string
	// Line is where it belongs, or nil for a general one.
	Line *Line
	// Thread asks for a discussion that can be resolved, where a general one need not be one.
	Thread bool
}

// Line is a line of the diff between two commits of a request.
type Line struct {
	Head             string
	OldPath, NewPath string
	// OldNo is 0 for an added line, NewNo for a deleted one.
	OldNo, NewNo int
	// Base is the commit OldNo belongs to.
	Base string
	// Against finds the same line in the diff of another base, where the service compares
	// with that; an error if it is not in the diff. It may be nil.
	Against func(ctx context.Context, base string) (*Line, error)
}

// commitSHA is what a commit from another server must look like before git gets it.
var commitSHA = regexp.MustCompile("^[0-9a-f]{40}([0-9a-f]{24})?$")

// IsCommit tells whether a text is the full name of a commit.
func IsCommit(sha string) bool { return commitSHA.MatchString(sha) }

// Unclear tells that nobody knows whether something was written: it may have arrived
// although its answer did not.
func Unclear(err error) bool {
	for _, known := range []error{ErrNoAccess, ErrLimit, ErrRefused, ErrNotSafe} {
		if errors.Is(err, known) {
			return false
		}
	}
	return err != nil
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
	// ErrRefused means that the service understood a message and did not take it.
	ErrRefused = errors.New("not accepted")
	// ErrNotSafe means that a token would be sent in the open.
	ErrNotSafe = errors.New("a token is sent over https only")
)

const maxAnswer = 4 << 20

// Question is one request to an API.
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

// Post sends something and reads the answer. It is tried once: after a failure on the
// way it is not known whether it has arrived.
func Post(ctx context.Context, q Question, body, into any) error {
	return write(ctx, http.MethodPost, q, body, into)
}

// Put changes something and reads the answer.
func Put(ctx context.Context, q Question, body, into any) error {
	return write(ctx, http.MethodPut, q, body, into)
}

// Patch is Put for services that name it so.
func Patch(ctx context.Context, q Question, body, into any) error {
	return write(ctx, http.MethodPatch, q, body, into)
}

func write(ctx context.Context, method string, q Question, body, into any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("ask %s: %w", q.Service, err)
	}
	q.Follow = false
	return do(ctx, method, q, b, into)
}

// Get reads the answer to a question.
func Get(ctx context.Context, q Question, into any) error {
	return do(ctx, http.MethodGet, q, nil, into)
}

func do(ctx context.Context, method string, q Question, body []byte, into any) error {
	if q.Secret && !strings.HasPrefix(q.URL, "https://") {
		return ErrNotSafe
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, q.URL, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("ask %s: %w", q.Service, err)
	}
	if q.Header != nil {
		req.Header = q.Header
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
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
	case method != http.MethodGet && res.StatusCode >= 400 && res.StatusCode < 500:
		return fmt.Errorf("%s: %w (%s)%s", q.Service, ErrRefused, res.Status, reason(res.Body))
	case res.StatusCode != http.StatusOK && res.StatusCode != http.StatusCreated:
		return fmt.Errorf("ask %s: %s", q.Service, res.Status)
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, maxAnswer)).Decode(into); err != nil {
		return fmt.Errorf("ask %s: the answer is not that of its API", q.Service)
	}
	return nil
}

// reason is what an API says about a refusal, if it is short.
func reason(body io.Reader) string {
	var r struct {
		Message any `json:"message"`
		Errors  any `json:"errors"`
		Error   any `json:"error"` // GitLab, when a parameter is wrong
	}
	if json.NewDecoder(io.LimitReader(body, 1<<16)).Decode(&r) != nil {
		return ""
	}
	if r.Message == nil {
		r.Message = r.Error
	}
	if r.Message == nil {
		return ""
	}
	text := fmt.Sprint(r.Message)
	if r.Errors != nil {
		text += fmt.Sprintf(" %v", r.Errors)
	}
	if len(text) > 300 {
		text = strings.ToValidUTF8(text[:300], "") + "…"
	}
	return ": " + text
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

// EscapePath makes a path of a file a part of a link, also inside of Markdown.
func EscapePath(path string) string {
	parts := strings.Split(path, "/")
	for i, p := range parts {
		parts[i] = strings.NewReplacer("(", "%28", ")", "%29").Replace(url.PathEscape(p))
	}
	return strings.Join(parts, "/")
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
