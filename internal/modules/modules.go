// Package modules knows which entry point modules there are and which are on.
package modules

import (
	"slices"

	"github.com/igorrius/rabbithole/internal/entries"
	"github.com/igorrius/rabbithole/internal/entries/cobramod"
	"github.com/igorrius/rabbithole/internal/entries/csharphttpmod"
	"github.com/igorrius/rabbithole/internal/entries/grpcmod"
	"github.com/igorrius/rabbithole/internal/entries/httpmod"
	"github.com/igorrius/rabbithole/internal/entries/javahttpmod"
	"github.com/igorrius/rabbithole/internal/entries/nodehttpmod"
	"github.com/igorrius/rabbithole/internal/entries/phproutemod"
	"github.com/igorrius/rabbithole/internal/entries/pyhttpmod"
	"github.com/igorrius/rabbithole/internal/entries/reactroutermod"
	"github.com/igorrius/rabbithole/internal/entries/rusthttpmod"
	"github.com/igorrius/rabbithole/internal/entries/saramamod"
)

// Builtin lists the modules that come with rabbithole.
func Builtin() []entries.Module {
	return []entries.Module{httpmod.Module{}, cobramod.Module{}, grpcmod.Module{}, saramamod.Module{}, reactroutermod.Module{}, nodehttpmod.Module{}, pyhttpmod.Module{}, phproutemod.Module{}, rusthttpmod.Module{}, javahttpmod.Module{}, csharphttpmod.Module{}}
}

// For returns the modules for a language, by its ID.
func For(all []entries.Module, language string) []entries.Module {
	return slices.DeleteFunc(slices.Clone(all), func(m entries.Module) bool { return !m.Info().For(language) })
}

// Enabled returns the modules that are not turned off.
func Enabled(all []entries.Module, off []string) []entries.Module {
	return slices.DeleteFunc(slices.Clone(all), func(m entries.Module) bool { return slices.Contains(off, m.Info().ID) })
}
