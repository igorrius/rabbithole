package claude

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// minToken is a little less than the length of a real token. Anything shorter
// was cut off somewhere, and a wrong token would only be noticed much later.
const minToken = 100

var (
	// CSI and OSC sequences, then other two- and three-byte ones.
	escapes    = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b[ -/]*[0-~]`)
	tokenStart = regexp.MustCompile(`sk-ant-oat[0-9]{2}-[A-Za-z0-9_-]*`)
	tokenOnly  = regexp.MustCompile(`^sk-ant-oat[0-9]{2}-[A-Za-z0-9_-]{40,}$`)
)

// findToken finds the token in what `claude setup-token` drew on a terminal of
// the given width. It returns "" when the token may be incomplete.
func findToken(out []byte, width int) string {
	found := ""
	for _, line := range strings.Split(strings.ReplaceAll(string(out), "\r", "\n"), "\n") {
		for _, part := range strings.Split(escapes.ReplaceAllString(line, "\x00"), "\x00") {
			at := tokenStart.FindStringIndex(part)
			if at == nil || at[1]-at[0] < minToken || utf8.RuneCountInString(part[:at[1]]) >= width-1 {
				continue
			}
			found = part[at[0]:at[1]]
		}
	}
	return found
}
