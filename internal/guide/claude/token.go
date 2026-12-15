package claude

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

const minToken = 60 // shorter matches are examples or cut-off text

var (
	// CSI and OSC sequences, then other two- and three-byte ones.
	escapes    = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b[ -/]*[0-~]`)
	tokenStart = regexp.MustCompile(`sk-ant-oat[0-9]{2}-[A-Za-z0-9_-]*`)
	tokenPart  = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	tokenOnly  = regexp.MustCompile(`^sk-ant-oat[0-9]{2}-[A-Za-z0-9_-]{40,}$`)
)

// findToken finds the token in what `claude setup-token` drew on a terminal of
// the given width. A token longer than a line continues on the next ones.
func findToken(out []byte, width int) string {
	text := strings.ReplaceAll(escapes.ReplaceAllString(string(out), "\x00"), "\r", "")
	lines := strings.Split(text, "\n")
	found := ""
	for i, line := range lines {
		for _, raw := range strings.Split(line, "\x00") {
			token := tokenStart.FindString(raw)
			if token == "" {
				continue
			}
			for j, prev := i, line; strings.HasSuffix(clean(prev), tail(token)) && full(prev, width) && j+1 < len(lines); j++ {
				next := clean(lines[j+1])
				if !tokenPart.MatchString(next) {
					break
				}
				token += next
				prev = lines[j+1]
			}
			if len(token) >= minToken {
				found = token
			}
		}
	}
	return found
}

func clean(line string) string { return strings.TrimSpace(strings.ReplaceAll(line, "\x00", "")) }

// full reports whether a line reaches the right edge, give or take a margin.
func full(line string, width int) bool {
	return utf8.RuneCountInString(strings.TrimRight(strings.ReplaceAll(line, "\x00", ""), " ")) >= width-4
}

func tail(s string) string { return s[max(0, len(s)-8):] }
