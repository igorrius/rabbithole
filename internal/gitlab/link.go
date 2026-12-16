// Package gitlab understands links to merge requests of GitLab on any domain and
// reads what GitLab knows about them; it writes only comments the reviewer sends.
package gitlab

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/igorrius/rabbithole/internal/forge"
)

// MR is a merge request a link leads to.
type MR struct {
	// Site is the address of GitLab, such as https://gitlab.example.com.
	Site string
	// Project is the path of the project with its groups.
	Project string
	Number  int
}

// ParseLink reads a link to a merge request, also to one of its tabs or notes.
func ParseLink(link string) (MR, error) {
	bad := fmt.Errorf("%q is not a link to a GitLab merge request; expected https://<gitlab>/<group>/<project>/-/merge_requests/<number>", forge.WithoutUser(link))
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

// Host is the name of the server without a port.
func (m MR) Host() string { return forge.Host(m.Site) }

// Link leads to the merge request.
func (m MR) Link() string {
	return fmt.Sprintf("%s/%s/-/merge_requests/%d", m.Site, (&url.URL{Path: m.Project}).EscapedPath(), m.Number)
}

// FileLink leads to a line of a file in a commit.
func (m MR) FileLink(commit, path string, line int) string {
	return fmt.Sprintf("%s/%s/-/blob/%s/%s#L%d", m.Site, (&url.URL{Path: m.Project}).EscapedPath(), commit, forge.EscapePath(path), line)
}

// Name is how people write it: project!123.
func (m MR) Name() string {
	return fmt.Sprintf("%s!%d", m.Project[strings.LastIndex(m.Project, "/")+1:], m.Number)
}

// Match compares the address of a git remote with the project.
func (m MR) Match(remote string) forge.Match { return forge.MatchRemote(m.Host(), m.Project, remote) }

// Address is the one of GitLab.
func (m MR) Address() string { return m.Site }

// Path is the project with its groups.
func (m MR) Path() string { return m.Project }

// ID is the number of the merge request.
func (m MR) ID() int { return m.Number }

// Ref is where GitLab keeps the commits of the merge request.
func (m MR) Ref() string { return fmt.Sprintf("refs/merge-requests/%d/head", m.Number) }
