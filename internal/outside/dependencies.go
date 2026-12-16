package outside

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/mod/modfile"
	"golang.org/x/mod/module"
	"golang.org/x/mod/semver"
)

func goModule(name string, old, now []byte, say func(line int, text string)) {
	if old == nil {
		return // a new module has new dependencies only
	}
	was, err := modfile.ParseLax(name, old, nil)
	if err != nil {
		return
	}
	is, err := modfile.Parse(name, now, nil)
	if err != nil {
		return
	}
	if was.Go != nil && is.Go != nil && semver.Compare("v"+is.Go.Version, "v"+was.Go.Version) > 0 {
		say(is.Go.Syntax.Start.Line, fmt.Sprintf("Needs Go %s now, it was %s", is.Go.Version, was.Go.Version))
	}
	before, majors := map[string]string{}, map[string]string{}
	for _, r := range was.Require {
		before[r.Mod.Path] = r.Mod.Version
		prefix, _, _ := module.SplitPathVersion(r.Mod.Path)
		majors[prefix] = semver.Major(r.Mod.Version)
	}
	for _, r := range is.Require {
		line := r.Syntax.Start.Line
		old, had := before[r.Mod.Path]
		prefix, _, _ := module.SplitPathVersion(r.Mod.Path)
		switch {
		case had && semver.Compare(r.Mod.Version, old) < 0:
			say(line, fmt.Sprintf("%s goes back from %s to %s", r.Mod.Path, old, r.Mod.Version))
		case had || r.Indirect:
		case majors[prefix] != "" && majors[prefix] != semver.Major(r.Mod.Version):
			say(line, fmt.Sprintf("%s goes from %s to %s: a major version may break what uses it", prefix, majors[prefix], semver.Major(r.Mod.Version)))
		default:
			say(line, fmt.Sprintf("New dependency %s %s", r.Mod.Path, r.Mod.Version))
		}
	}
	for _, r := range is.Replace {
		same := func(o *modfile.Replace) bool { return o.Old == r.Old && o.New == r.New }
		if !slices.ContainsFunc(was.Replace, same) {
			say(r.Syntax.Start.Line, strings.TrimSpace(fmt.Sprintf("%s is replaced by %s %s", r.Old.Path, r.New.Path, r.New.Version)))
		}
	}
}

var firstNumber = regexp.MustCompile(`\d+`)

func nodePackage(old, now []byte, say func(line int, text string)) {
	type pkg struct {
		Dependencies map[string]string `json:"dependencies"`
	}
	var was, is pkg
	if old == nil || json.Unmarshal(old, &was) != nil || json.Unmarshal(now, &is) != nil {
		return
	}
	lines := strings.Split(string(now), "\n")
	for name, version := range is.Dependencies {
		quoted := fmt.Sprintf("%q", name)
		line := 1 + slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(strings.TrimSpace(l), quoted) })
		before, had := was.Dependencies[name]
		a, b := firstNumber.FindString(before), firstNumber.FindString(version)
		switch {
		case !had:
			say(line, "New dependency "+name+" "+version)
		case a != b && a != "" && b != "":
			say(line, fmt.Sprintf("%s goes from %s to %s: a major version may break what uses it", name, a, b))
		}
	}
}
