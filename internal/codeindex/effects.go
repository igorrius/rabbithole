package codeindex

import (
	"cmp"
	"regexp"
	"slices"
	"strings"

	"github.com/igorrius/rabbithole/internal/analyzer"
)

// FactEffect is an effect of a function: "kind text".
const FactEffect = "effect"

// Effects walks down the calls from a function.
func (ix *Index) Effects(id analyzer.SymbolID) []analyzer.Effect {
	ix.entryOnce.Do(func() {
		ix.isEntry = map[analyzer.SymbolID]bool{}
		for _, e := range ix.Entries {
			ix.isEntry[e.Symbol] = true
		}
	})
	var out []analyzer.Effect
	known := map[string]bool{}
	been := map[analyzer.SymbolID]bool{id: true}
	for queue := []analyzer.SymbolID{id}; len(queue) > 0; queue = queue[1:] {
		d := ix.Decls.Syms[queue[0]]
		if d == nil || d.Sym.Test {
			continue
		}
		for _, f := range d.FactsOf(FactEffect) {
			if !known[f.Text] {
				known[f.Text] = true
				kind, text, _ := strings.Cut(f.Text, " ")
				out = append(out, analyzer.Effect{Kind: kind, Text: text, At: d.Sym, Line: f.Line})
			}
		}
		for _, e := range ix.Out[queue[0]] {
			// A handler that is only registered here runs on its own.
			if been[e.To] || e.Kind == analyzer.EdgeUse || e.Kind == analyzer.EdgeRef && ix.isEntry[e.To] {
				continue
			}
			been[e.To] = true
			queue = append(queue, e.To)
		}
	}
	return out
}

var (
	sqlStart   = regexp.MustCompile(`(?i)^\s*(with|select|insert|update|delete|merge|replace|create|alter|drop|truncate)\s`)
	sqlComment = regexp.MustCompile(`(?m)--.*$|(?s)/\*.*?\*/`)
	sqlName    = `((?:[\w"\[\]` + "`" + `]+\.)?[\w"\[\]` + "`" + `%]+)`
	sqlWrites  = regexp.MustCompile(`(?i)\b(?:insert\s+(?:or\s+\w+\s+|ignore\s+)?into|replace\s+into|merge\s+into|truncate(?:\s+table)?|delete\s+from)\s+` + sqlName + `|\bupdate\s+(?:only\s+)?` + sqlName + `(?:\s+(?:as\s+)?\w+)?\s+set\b`)
	sqlReads   = regexp.MustCompile(`(?i)\b(delete\s+)?(?:from|join)\s+(?:only\s+|lateral\s+)?` + sqlName)
	sqlSchema  = regexp.MustCompile(`(?i)^\s*(create|alter|drop)\s+(?:unique\s+)?(table|index|view|type|schema)\b`)
	sqlNamed   = regexp.MustCompile(`(?i)(?:\bwith|,)\s*(?:recursive\s+)?(\w+)\s*(?:\([^)]*\)\s*)?as\s+(?:not\s+)?(?:materialized\s+)?\(`)
)

func withoutComments(s string) string { return strings.TrimSpace(sqlComment.ReplaceAllString(s, " ")) }

// IsSQL reports whether a text is a statement.
func IsSQL(s string) bool { return sqlStart.MatchString(withoutComments(s)) }

// SQLEffects tells which tables a statement reads and writes.
func SQLEffects(s string) []string {
	s = withoutComments(s)
	if !sqlStart.MatchString(s) {
		return nil
	}
	if sqlSchema.MatchString(s) {
		return []string{"changes the schema"}
	}
	named := map[string]bool{}
	for _, m := range sqlNamed.FindAllStringSubmatch(s, -1) {
		named[strings.ToLower(m[1])] = true
	}
	var out []string
	add := func(verb, table string) {
		table = strings.ToLower(strings.NewReplacer(`"`, "", "`", "", "[", "", "]", "").Replace(table))
		switch {
		case named[table] || table == "set" || table == "select" || table == "unnest" || table == "generate_series":
			return
		case strings.Contains(table, "%"):
			table = "a table chosen at run time"
		}
		if text := verb + " " + table; !slices.Contains(out, text) {
			out = append(out, text)
		}
	}
	for _, m := range sqlWrites.FindAllStringSubmatch(s, -1) {
		add("writes", cmp.Or(m[1], m[2]))
	}
	for _, m := range sqlReads.FindAllStringSubmatch(s, -1) {
		if m[1] == "" {
			add("reads", m[2])
		}
	}
	return out
}
