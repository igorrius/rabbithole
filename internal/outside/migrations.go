package outside

import (
	"cmp"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/igorrius/rabbithole/internal/diffparse"
)

func isMigration(p string) bool {
	dir := strings.ToLower(path.Dir(p))
	return strings.HasSuffix(p, ".sql") && !strings.HasSuffix(p, ".down.sql") && !inTests(p) && strings.Contains(dir, "migrat")
}

var (
	// backwards starts the part of a file that undoes a migration.
	backwards = regexp.MustCompile(`(?i)^--\s*(\+goose\s+down|\+migrate\s+down|migrate:down)`)

	name         = `((?:["\w]+\.)?["\w]+)`
	createTable  = regexp.MustCompile(`(?i)^create\s+(?:temp\w*\s+|unlogged\s+)?table\s+(?:if\s+not\s+exists\s+)?` + name)
	dropTable    = regexp.MustCompile(`(?i)^drop\s+table\s+(?:if\s+exists\s+)?` + name)
	alterTable   = regexp.MustCompile(`(?i)^alter\s+table\s+(?:if\s+exists\s+)?(?:only\s+)?` + name + `\s+(.*)$`)
	renameTable  = regexp.MustCompile(`(?i)^rename\s+to\s+` + name)
	renameColumn = regexp.MustCompile(`(?i)^rename\s+(?:column\s+)?` + name + `\s+to\s`)
	dropColumn   = regexp.MustCompile(`(?i)^drop\s+(?:column\s+)?(?:if\s+exists\s+)?` + name)
	addColumn    = regexp.MustCompile(`(?i)^add\s+(?:column\s+)?(?:if\s+not\s+exists\s+)?` + name + `\s+(.*)$`)
	addRule      = regexp.MustCompile(`(?i)^add\s+(?:constraint\s+\S+\s+)?(foreign\s+key|check|unique|primary\s+key)\b`)
	alterColumn  = regexp.MustCompile(`(?i)^alter\s+(?:column\s+)?` + name + `\s+(set\s+not\s+null|(?:set\s+data\s+)?type\b)`)
	createIndex  = regexp.MustCompile(`(?i)^create\s+(unique\s+)?index\s+(concurrently\s+)?.*?\bon\s+(?:only\s+)?` + name + `\s*(?:using\s+\w+\s*)?\((.*)$`)
	everyRow     = regexp.MustCompile(`(?i)^(update|delete\s+from|truncate(?:\s+table)?)\s+(?:only\s+)?` + name)
	hasWhere     = regexp.MustCompile(`(?i)\b(where|from\s+\S+.*\bwhere|using)\b`)
	fillsItself  = regexp.MustCompile(`(?i)\b(default|generated|(?:small|big)?serial\d?)\b`)
	notNull      = regexp.MustCompile(`(?i)\bnot\s+null\b`)
	notValid     = regexp.MustCompile(`(?i)\bnot\s+valid\b|\busing\s+index\b`)
	ruleWords    = regexp.MustCompile(`(?i)^(constraint|foreign|check|unique|primary|exclude|partition)$`)
)

type statement struct {
	text     string // on one line, without comments
	from, to int
}

func migration(f diffparse.FileDiff, src string, postgres bool, say func(line int, text string)) {
	added := addedLines(f)
	if f.Status == diffparse.StatusModified {
		// A change of comments alone does not matter.
		for _, n := range sortedLines(added) {
			if t := strings.TrimSpace(added[n]); t != "" && !strings.HasPrefix(t, "--") {
				say(n, "Changes a migration that exists already: where it has run, it will not run again")
				return
			}
		}
		return
	}
	list := statements(src)
	fresh := map[string]bool{} // tables without rows: made, or built anew, here
	for _, s := range list {
		if m := createTable.FindStringSubmatch(s.text); m != nil {
			fresh[plain(m[1])] = true
		}
	}
	for _, s := range list {
		if m := alterTable.FindStringSubmatch(s.text); m != nil {
			if to := renameTable.FindStringSubmatch(m[2]); to != nil && fresh[plain(m[1])] {
				fresh[plain(to[1])] = true
			}
		}
	}
	// Whether a lock hurts depends on the size of the table, which is not known here,
	// so all of them are one marker.
	var locked []string
	at := 0
	lock := func(line int, table string) {
		if !postgres {
			return
		}
		at = cmp.Or(at, line)
		if !slices.Contains(locked, table) {
			locked = append(locked, table)
		}
	}
	for _, s := range list {
		once := map[string]bool{}
		tell := func(format string, args ...any) {
			if text := fmt.Sprintf(format, args...); !once[text] {
				once[text] = true
				say(s.from, text)
			}
		}
		if m := dropTable.FindStringSubmatch(s.text); m != nil && !fresh[plain(m[1])] {
			tell("Drops the table %s: its data is gone, and code that still uses it fails", plain(m[1]))
		}
		if m := createIndex.FindStringSubmatch(s.text); m != nil && !fresh[plain(m[3])] {
			if m[1] != "" {
				tell("Makes %s unique by %s: it fails if there are duplicates already", plain(m[3]), inside(m[4]))
			}
			if m[2] == "" {
				lock(s.from, plain(m[3]))
			}
		}
		if m := everyRow.FindStringSubmatch(s.text); m != nil && !fresh[plain(m[2])] && !hasWhere.MatchString(s.text) {
			if strings.EqualFold(m[1], "update") {
				tell("Changes every row of %s", plain(m[2]))
			} else {
				tell("Deletes every row of %s", plain(m[2]))
			}
		}
		if m := alterTable.FindStringSubmatch(s.text); m != nil && !fresh[plain(m[1])] {
			for _, action := range actions(m[2]) {
				alteration(plain(m[1]), action, tell, func() { lock(s.from, plain(m[1])) })
			}
		}
	}
	if len(locked) > 0 {
		say(at, fmt.Sprintf("Locks %s while all rows are read: if there are many, build indexes CONCURRENTLY and add constraints as NOT VALID first", strings.Join(locked, ", ")))
	}
}

func alteration(table, action string, tell func(format string, args ...any), lock func()) {
	if m := renameTable.FindStringSubmatch(action); m != nil {
		tell("Renames %s: the version that runs until the deployment ends still uses the old name", table)
		return
	}
	if m := renameColumn.FindStringSubmatch(action); m != nil {
		if !ruleWords.MatchString(m[1]) {
			tell("Renames %s.%s: the version that runs until the deployment ends still uses the old name", table, plain(m[1]))
		}
		return
	}
	if m := addRule.FindStringSubmatch(action); m != nil {
		if strings.EqualFold(m[1], "unique") && !notValid.MatchString(action) {
			tell("Makes %s unique: it fails if there are duplicates already", table)
		}
		if !notValid.MatchString(action) {
			lock()
		}
		return
	}
	if m := addColumn.FindStringSubmatch(action); m != nil && !ruleWords.MatchString(m[1]) {
		if notNull.MatchString(m[2]) && !fillsItself.MatchString(m[2]) {
			tell("Adds %s.%s as NOT NULL without a default: it fails if the table has rows", table, plain(m[1]))
		}
		return
	}
	if m := alterColumn.FindStringSubmatch(action); m != nil {
		if strings.Contains(strings.ToLower(m[2]), "null") {
			tell("Makes %s.%s NOT NULL: it fails if a row has none", table, plain(m[1]))
			lock()
		} else {
			tell("Changes the type of %s.%s: the table may be rewritten, and is locked meanwhile", table, plain(m[1]))
		}
		return
	}
	if m := dropColumn.FindStringSubmatch(action); m != nil && !ruleWords.MatchString(m[1]) && !strings.EqualFold(m[1], "default") && !strings.EqualFold(m[1], "not") {
		tell("Drops %s.%s: its data is gone, and code that still uses it fails", table, plain(m[1]))
	}
}

// actions splits what one ALTER TABLE does at commas outside of parentheses.
func actions(s string) []string {
	var out []string
	depth, from := 0, 0
	for i, r := range s {
		switch r {
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				out = append(out, strings.TrimSpace(s[from:i]))
				from = i + 1
			}
		}
	}
	return append(out, strings.TrimSpace(s[from:]))
}

// inside is the text up to the parenthesis that closes one opened before it.
func inside(s string) string {
	depth := 1
	for i, r := range s {
		switch r {
		case '(':
			depth++
		case ')':
			if depth--; depth == 0 {
				return strings.TrimSpace(s[:i])
			}
		}
	}
	return s
}

func plain(s string) string {
	return strings.TrimPrefix(strings.ToLower(strings.ReplaceAll(s, `"`, "")), "public.")
}

func sortedLines(m map[int]string) []int {
	out := make([]int, 0, len(m))
	for n := range m {
		out = append(out, n)
	}
	slices.Sort(out)
	return out
}

var dollar = regexp.MustCompile(`^\$\w*\$`)

// statements splits a script. Texts in quotes and bodies of functions are emptied,
// comments are left out, and so is what undoes the migration.
func statements(src string) []statement {
	var out []statement
	var b strings.Builder
	line, from := 1, 0
	flush := func() {
		if text := strings.Join(strings.Fields(b.String()), " "); text != "" {
			out = append(out, statement{text, cmp.Or(from, line), line})
		}
		b.Reset()
		from = 0
	}
	write := func(s string) {
		if from == 0 && strings.TrimSpace(s) != "" {
			from = line
		}
		b.WriteString(s)
	}
	for i := 0; i < len(src); {
		rest := src[i:]
		skip := func(end string, n int) int { // how long a piece up to end is
			if j := strings.Index(rest[n:], end); j >= 0 {
				return n + j + len(end)
			}
			return len(rest)
		}
		n := 1
		switch tag := dollar.FindString(rest); {
		case strings.HasPrefix(rest, "--"):
			if backwards.MatchString(rest) {
				flush()
				return out
			}
			n = max(skip("\n", 0)-1, 1)
		case strings.HasPrefix(rest, "/*"):
			n = skip("*/", 2)
		case rest[0] == '\'':
			n = skip("'", 1)
			write("''")
		case tag != "":
			n = skip(tag, len(tag))
			write("$$")
		case rest[0] == ';':
			flush()
		default:
			write(rest[:1])
		}
		line += strings.Count(rest[:n], "\n")
		i += n
	}
	flush()
	return out
}
