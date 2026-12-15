// Package gitlab understands links to merge requests of GitLab on any domain and
// reads, never writes, what GitLab knows about them.
package gitlab

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// MR is a merge request a link leads to.
type MR struct {
	// Site is the address of GitLab, such as https://gitlab.example.com.
	Site string
	// Project is the path of the project with its groups.
	Project string
	Number  int
}

// IsLink tells a link from a git range.
func IsLink(arg string) bool {
	return strings.HasPrefix(arg, "https://") || strings.HasPrefix(arg, "http://")
}

// ParseLink reads a link to a merge request, also to one of its tabs or notes.
func ParseLink(link string) (MR, error) {
	bad := fmt.Errorf("%q is not a link to a GitLab merge request; expected https://<gitlab>/<group>/<project>/-/merge_requests/<number>", withoutUser(link))
	u, err := url.Parse(strings.TrimSpace(link))
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return MR{}, bad
	}
	project, rest, ok := strings.Cut(u.Path, "/-/merge_requests/")
	if !ok { // GitLab before 13
		if project, rest, ok = strings.Cut(u.Path, "/merge_requests/"); !ok {
			return MR{}, bad
		}
	}
	project = strings.Trim(project, "/")
	number, _, _ := strings.Cut(rest, "/")
	n, err := strconv.Atoi(number)
	if err != nil || n <= 0 || !strings.Contains(project, "/") {
		return MR{}, bad
	}
	return MR{Site: u.Scheme + "://" + strings.ToLower(u.Host), Project: project, Number: n}, nil
}

// withoutUser hides a name and a password in a link that is shown.
func withoutUser(link string) string {
	if u, err := url.Parse(link); err == nil && u.User != nil {
		u.User = nil
		return u.String()
	}
	return link
}

// Host is the name of the server without a port.
func (m MR) Host() string {
	u, err := url.Parse(m.Site)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

// Link leads to the merge request.
func (m MR) Link() string {
	return fmt.Sprintf("%s/%s/-/merge_requests/%d", m.Site, (&url.URL{Path: m.Project}).EscapedPath(), m.Number)
}

// Name is how people write it: project!123.
func (m MR) Name() string {
	return fmt.Sprintf("%s!%d", m.Project[strings.LastIndex(m.Project, "/")+1:], m.Number)
}

// Match tells how sure it is that a remote is the project of a merge request.
type Match int

// Matches from worst to best.
const (
	Other    Match = iota
	SamePath       // another host: an alias of ssh, or a separate host for it
	SameProject
)

// Match compares the address of a git remote with the project.
func (m MR) Match(remote string) Match {
	host, path := splitRemote(remote)
	path = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	// GitLab may live under a path, such as example.com/gitlab/group/project: ssh does not have it.
	same := strings.EqualFold(path, m.Project)
	if !same && strings.Contains(path, "/") {
		same = strings.HasSuffix(strings.ToLower(m.Project), "/"+strings.ToLower(path)) && strings.EqualFold(host, m.Host())
	}
	switch {
	case !same || host == "":
		return Other
	case strings.EqualFold(host, m.Host()):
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

// ParseSite reads the address of GitLab: its host, with or without https://, or any link to it.
func ParseSite(address string) (string, error) {
	if !strings.Contains(address, "://") {
		address = "https://" + address
	}
	u, err := url.Parse(address)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("%q is not an address of GitLab, such as https://gitlab.example.com", withoutUser(address))
	}
	if u.Scheme != "https" {
		return "", fmt.Errorf("%s: %w", u.Host, ErrNotSafe)
	}
	return "https://" + strings.ToLower(u.Host), nil
}
