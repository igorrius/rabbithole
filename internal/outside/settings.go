package outside

import (
	"fmt"
	"regexp"
	"slices"

	"github.com/igorrius/rabbithole/internal/diffparse"
	"github.com/igorrius/rabbithole/internal/lang"
)

// settingName is the name in what Settings of a language matches.
var settingName = regexp.MustCompile(`"([A-Z][A-Z0-9_]+)`)

// readsSetting are the patterns by language.
var readsSetting = func() map[string]*regexp.Regexp {
	out := map[string]*regexp.Regexp{}
	for _, l := range lang.All() {
		if l.Settings != "" {
			out[l.ID] = regexp.MustCompile(l.Settings)
		}
	}
	return out
}()

// NamesIn returns the environment variables that code of a language reads.
func NamesIn(l lang.Language, text string) []string {
	var out []string
	re := readsSetting[l.ID]
	if re == nil {
		return nil
	}
	for _, s := range re.FindAllString(text, -1) {
		if n := settingName.FindStringSubmatch(s)[1]; !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

// codeOf returns the language of production code.
func codeOf(p string) (lang.Language, bool) {
	l, ok := lang.Of(p)
	return l, ok && !l.IsTest(p) && !inTests(p)
}

// SettingNames lists the environment variables that added lines of code read.
func SettingNames(files []diffparse.FileDiff) []string {
	var out []string
	for _, f := range files {
		if l, ok := codeOf(f.NewPath); ok {
			for _, text := range addedLines(f) {
				out = append(out, NamesIn(l, text)...)
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func settings(f diffparse.FileDiff, unknown, told map[string]bool, say func(line int, text string)) {
	l, ok := codeOf(f.NewPath)
	if !ok {
		return
	}
	lines := addedLines(f)
	for _, n := range sortedLines(lines) {
		for _, name := range NamesIn(l, lines[n]) {
			if unknown[name] && !told[name] {
				told[name] = true
				say(n, fmt.Sprintf("Reads %s, which no other file of the repository mentions: is it set where this will run?", name))
			}
		}
	}
}
