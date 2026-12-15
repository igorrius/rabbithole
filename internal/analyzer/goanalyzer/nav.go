package goanalyzer

import "github.com/igorrius/rabbithole/internal/analyzer"

func (a *Analyzer) EntryPoints() []analyzer.Entry { return nil }

func (a *Analyzer) Definition(path string, line, col int) (analyzer.Symbol, bool) {
	return analyzer.Symbol{}, false
}

func (a *Analyzer) References(id analyzer.SymbolID, limit int) ([]analyzer.Location, int) {
	return nil, 0
}
