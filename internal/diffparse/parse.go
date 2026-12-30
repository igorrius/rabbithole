// Package diffparse turns `git diff` unified output into structured file diffs.
package diffparse

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
)

// Status of a file in the diff.
type Status string

const (
	StatusAdded    Status = "added"
	StatusDeleted  Status = "deleted"
	StatusModified Status = "modified"
	StatusRenamed  Status = "renamed"
	StatusBinary   Status = "binary"
	StatusMode     Status = "mode"
)

// LineKind of a hunk line.
type LineKind string

const (
	KindCtx LineKind = "ctx"
	KindAdd LineKind = "add"
	KindDel LineKind = "del"
)

// Line is one line of a hunk. OldNo is 0 for additions, NewNo is 0 for deletions.
type Line struct {
	Kind  LineKind `json:"kind"`
	OldNo int      `json:"oldNo"`
	NewNo int      `json:"newNo"`
	Text  string   `json:"text"`
	NoEOL bool     `json:"noEol,omitempty"`
}

// Hunk is one @@ block.
type Hunk struct {
	// ID stays the same as long as the code does, also when the hunk is at other lines.
	ID string `json:"id"`
	// OldID is what ID was up to v0.95.1: it changed with the line numbers.
	OldID    string `json:"-"`
	Header   string `json:"header"`
	OldStart int    `json:"oldStart"`
	OldLines int    `json:"oldLines"`
	NewStart int    `json:"newStart"`
	NewLines int    `json:"newLines"`
	Lines    []Line `json:"lines"`
}

// FileDiff is the diff of one file. OldPath is empty for added files, NewPath for deleted ones.
type FileDiff struct {
	OldPath string `json:"oldPath"`
	NewPath string `json:"newPath"`
	Status  Status `json:"status"`
	Added   int    `json:"added"`
	Deleted int    `json:"deleted"`
	Hunks   []Hunk `json:"hunks"`
}

// Path returns the path identifying the file (new path, or old path for deletions).
func (f FileDiff) Path() string {
	if f.NewPath != "" {
		return f.NewPath
	}
	return f.OldPath
}

// Parse parses `git diff` output.
func Parse(raw []byte) ([]FileDiff, error) {
	var (
		files []FileDiff
		cur   *FileDiff
		hunk  *Hunk
		oldNo int
		newNo int
		mode  bool // saw old/new mode lines
	)
	finishHunk := func() {
		if cur != nil && hunk != nil {
			hunk.ID, hunk.OldID = hunkID(cur.Path(), "", hunk), hunkID(cur.Path(), hunk.Header, hunk)
			cur.Hunks = append(cur.Hunks, *hunk)
		}
		hunk = nil
	}
	finishFile := func() {
		finishHunk()
		if cur == nil {
			return
		}
		if cur.Status == StatusModified && mode && len(cur.Hunks) == 0 {
			cur.Status = StatusMode
		}
		tellApart(cur.Hunks)
		files = append(files, *cur)
		cur, mode = nil, false
	}

	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 64*1024), 64*1024*1024)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "diff --git ") {
			finishFile()
			oldP, newP := splitGitHeader(strings.TrimPrefix(line, "diff --git "))
			cur = &FileDiff{OldPath: oldP, NewPath: newP, Status: StatusModified}
			continue
		}
		if cur == nil {
			continue
		}
		if hunk != nil {
			switch {
			case strings.HasPrefix(line, "\\"):
				if n := len(hunk.Lines); n > 0 {
					hunk.Lines[n-1].NoEOL = true
				}
				continue
			case strings.HasPrefix(line, "@@"):
				// next hunk, handled below
			case len(line) > 0 && (line[0] == ' ' || line[0] == '+' || line[0] == '-'),
				line == "":
				text := clean(line)
				l := Line{Text: text}
				switch {
				case line == "" || line[0] == ' ':
					l.Kind, l.OldNo, l.NewNo = KindCtx, oldNo, newNo
					oldNo++
					newNo++
				case line[0] == '+':
					l.Kind, l.NewNo = KindAdd, newNo
					newNo++
					cur.Added++
				default:
					l.Kind, l.OldNo = KindDel, oldNo
					oldNo++
					cur.Deleted++
				}
				hunk.Lines = append(hunk.Lines, l)
				continue
			}
		}
		switch {
		case strings.HasPrefix(line, "@@"):
			finishHunk()
			h, err := parseHunkHeader(line)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", cur.Path(), err)
			}
			hunk = &h
			oldNo, newNo = h.OldStart, h.NewStart
		case strings.HasPrefix(line, "new file mode"):
			cur.Status, cur.OldPath = StatusAdded, ""
		case strings.HasPrefix(line, "deleted file mode"):
			cur.Status, cur.NewPath = StatusDeleted, ""
		case strings.HasPrefix(line, "old mode"), strings.HasPrefix(line, "new mode"):
			mode = true
		case strings.HasPrefix(line, "rename from "):
			cur.Status, cur.OldPath = StatusRenamed, unquote(strings.TrimPrefix(line, "rename from "))
		case strings.HasPrefix(line, "rename to "):
			cur.Status, cur.NewPath = StatusRenamed, unquote(strings.TrimPrefix(line, "rename to "))
		case strings.HasPrefix(line, "Binary files "), line == "GIT binary patch":
			cur.Status = StatusBinary
		case strings.HasPrefix(line, "--- "):
			if p := strings.TrimPrefix(line, "--- "); p != "/dev/null" {
				cur.OldPath = strings.TrimPrefix(unquote(p), "a/")
			}
		case strings.HasPrefix(line, "+++ "):
			if p := strings.TrimPrefix(line, "+++ "); p != "/dev/null" {
				cur.NewPath = strings.TrimPrefix(unquote(p), "b/")
			}
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	finishFile()
	return files, nil
}

// splitGitHeader splits "a/OLD b/NEW" (possibly quoted). For unquoted equal paths
// containing spaces it relies on the symmetric layout.
func splitGitHeader(s string) (string, string) {
	if strings.HasPrefix(s, "\"") {
		if q, err := strconv.QuotedPrefix(s); err == nil {
			rest := strings.TrimSpace(s[len(q):])
			return strings.TrimPrefix(unquote(q), "a/"), strings.TrimPrefix(unquote(rest), "b/")
		}
	}
	if n := len(s); n >= 5 && (n-5)%2 == 0 {
		half := (n - 5) / 2
		if s[2:2+half] == s[n-half:] && strings.HasPrefix(s, "a/") && s[2+half:n-half] == " b/" {
			return s[2 : 2+half], s[n-half:]
		}
	}
	if i := strings.Index(s, " b/"); i >= 0 {
		return strings.TrimPrefix(s[:i], "a/"), s[i+3:]
	}
	return s, s
}

func unquote(s string) string {
	if strings.HasPrefix(s, "\"") {
		if u, err := strconv.Unquote(s); err == nil {
			return u
		}
	}
	return s
}

func clean(line string) string {
	if line != "" {
		line = line[1:]
	}
	line = strings.TrimSuffix(line, "\r")
	return strings.ToValidUTF8(line, "�")
}

func parseHunkHeader(line string) (Hunk, error) {
	h := Hunk{Header: line}
	end := strings.Index(line[2:], "@@")
	if end < 0 {
		return h, fmt.Errorf("bad hunk header %q", line)
	}
	parts := strings.Fields(line[2 : 2+end])
	if len(parts) != 2 {
		return h, fmt.Errorf("bad hunk header %q", line)
	}
	var err error
	if h.OldStart, h.OldLines, err = rangePair(strings.TrimPrefix(parts[0], "-")); err != nil {
		return h, err
	}
	if h.NewStart, h.NewLines, err = rangePair(strings.TrimPrefix(parts[1], "+")); err != nil {
		return h, err
	}
	return h, nil
}

func rangePair(s string) (int, int, error) {
	start, count, hasCount := strings.Cut(s, ",")
	a, err := strconv.Atoi(start)
	if err != nil {
		return 0, 0, fmt.Errorf("bad range %q", s)
	}
	b := 1
	if hasCount {
		if b, err = strconv.Atoi(count); err != nil {
			return 0, 0, fmt.Errorf("bad range %q", s)
		}
	}
	return a, b, nil
}

// tellApart gives hunks of a file with the same code IDs that depend on their lines:
// a mark on one of them must never pass over to another.
func tellApart(hunks []Hunk) {
	times := map[string]int{}
	for _, h := range hunks {
		times[h.ID]++
	}
	for i, h := range hunks {
		if times[h.ID] > 1 {
			hunks[i].ID = h.OldID
		}
	}
}

func hunkID(path, header string, h *Hunk) string {
	sum := sha256.New()
	sum.Write([]byte(path + "\x00" + header + "\x00"))
	for _, l := range h.Lines {
		sum.Write([]byte(string(l.Kind) + l.Text + "\n"))
	}
	return hex.EncodeToString(sum.Sum(nil))[:16]
}
