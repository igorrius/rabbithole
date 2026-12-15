// Package cobramod finds commands of cobra.
package cobramod

import (
	"strings"

	"github.com/igorrius/rabbithole/internal/entries"
)

const command = "github.com/spf13/cobra.Command"

// Module is the module for commands.
type Module struct{}

// Info describes the module.
func (Module) Info() entries.Info {
	return entries.Info{
		ID: "cmd", Name: "Commands", Tag: "cmd",
		Description: "What cobra commands run: the functions in Run and RunE.",
		Libraries:   []string{"github.com/spf13/cobra"},
	}
}

// Interests of the module.
func (Module) Interests() entries.Interests {
	return entries.Interests{Literals: []string{command}}
}

// Detect finds commands.
func (Module) Detect(facts entries.Facts) ([]entries.Found, error) {
	var out []entries.Found
	for _, f := range facts.Facts {
		run, ok := f.Fields["RunE"]
		if !ok {
			if run, ok = f.Fields["Run"]; !ok {
				continue
			}
		}
		name := "?"
		if use, ok := f.Fields["Use"]; ok {
			if words := strings.Fields(use.String()); len(words) > 0 {
				name = words[0]
			}
		}
		out = append(out, entries.Found{Fact: f.ID, Label: name, Run: entries.Run{Value: run.ID}})
	}
	return out, nil
}
