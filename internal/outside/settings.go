package outside

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/igorrius/rabbithole/internal/diffparse"
)

// ReadsSetting matches Go code that reads an environment variable: os.Getenv, a
// function with a similar name, or a struct tag. git grep understands it, too.
const ReadsSetting = `([Gg]et[Ee]nv|[Ll]ookup[Ee]nv)\("[A-Z][A-Z0-9_]+"|env:"[A-Z][A-Z0-9_]+`

var (
	readsSetting = regexp.MustCompile(ReadsSetting)
	settingName  = regexp.MustCompile(`"([A-Z][A-Z0-9_]+)`)
)

// NamesIn returns the environment variables in a text ReadsSetting has found.
func NamesIn(text string) []string {
	var out []string
	for _, s := range readsSetting.FindAllString(text, -1) {
		if n := settingName.FindStringSubmatch(s)[1]; !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

func isCode(p string) bool {
	return strings.HasSuffix(p, ".go") && !strings.HasSuffix(p, "_test.go") && !inTests(p)
}

// SettingNames lists the environment variables that added lines of Go code read.
func SettingNames(files []diffparse.FileDiff) []string {
	var out []string
	for _, f := range files {
		if isCode(f.NewPath) {
			for _, text := range addedLines(f) {
				out = append(out, NamesIn(text)...)
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func settings(f diffparse.FileDiff, unknown map[string]bool, say func(line int, text string)) {
	if !isCode(f.NewPath) {
		return
	}
	lines := addedLines(f)
	told := map[string]bool{}
	for _, n := range sortedLines(lines) {
		for _, name := range NamesIn(lines[n]) {
			if unknown[name] && !told[name] {
				told[name] = true
				say(n, fmt.Sprintf("Reads %s, which no other file of the repository mentions: is it set where this will run?", name))
			}
		}
	}
}
