package syntax

import (
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/igorrius/rabbithole/internal/gone"
	"github.com/igorrius/rabbithole/internal/lang"
)

// Templates of Laravel are files of PHP by their names, but their grammar sees only text
// in them. What Blade adds is read here; the PHP in it is given to the rules of PHP.

func isBlade(p string) bool { return strings.HasSuffix(p, ".blade.php") }

type bladeKind int

const (
	bladeDirective bladeKind = iota // @name(args)
	bladeEcho                       // {{ args }}
	bladeRaw                        // {!! args !!}
	bladeCode                       // @php … @endphp and <?php … ?>
	bladeNote                       // {{-- … --}}
	bladeText                       // what Blade leaves as it is
)

// bladePart is a piece of a template that is more than HTML.
type bladePart struct {
	kind       bladeKind
	name, args string
	from, to   int // bytes in the file
	inside     int // where args begin
}

type template struct {
	src   string
	parts []bladePart
}

var bladeName = regexp.MustCompile(`^@\w+(::\w+)?`)

func readBlade(src string) *template {
	t := &template{src: src}
	// upTo adds the part between two marks; one that is not closed goes to the end.
	upTo := func(kind bladeKind, name string, from, open int, end string) int {
		n := strings.Index(src[open:], end)
		to := len(src)
		if n < 0 {
			n = len(src) - open
		} else {
			to = open + n + len(end)
		}
		t.parts = append(t.parts, bladePart{kind: kind, name: name, args: src[open : open+n], from: from, to: to, inside: open})
		return to
	}
	for i := 0; i < len(src); {
		rest := src[i:]
		switch {
		case strings.HasPrefix(rest, "{{--"):
			i = upTo(bladeNote, "", i, i+4, "--}}")
		case strings.HasPrefix(rest, "@{{"):
			i = upTo(bladeText, "", i, i+3, "}}")
		case strings.HasPrefix(rest, "@{!!"):
			i = upTo(bladeText, "", i, i+4, "!!}")
		case strings.HasPrefix(rest, "{!!"):
			i = upTo(bladeRaw, "", i, i+3, "!!}")
		case strings.HasPrefix(rest, "{{{"):
			i = upTo(bladeEcho, "", i, i+3, "}}}")
		case strings.HasPrefix(rest, "{{"):
			i = upTo(bladeEcho, "", i, i+2, "}}")
		case strings.HasPrefix(rest, "<?php"):
			i = upTo(bladeCode, "", i, i+5, "?>")
		case strings.HasPrefix(rest, "<?="):
			i = upTo(bladeRaw, "", i, i+3, "?>")
		case strings.HasPrefix(rest, "@@"):
			i += 2 + len(strings.TrimPrefix(bladeName.FindString(rest[1:]), "@"))
		case rest[0] == '@' && (i == 0 || !wordByte(src[i-1])):
			name := bladeName.FindString(rest)
			if name == "" {
				i++
				continue
			}
			end := i + len(name)
			open := end + len(src[end:]) - len(strings.TrimLeft(src[end:], " \t"))
			p := bladePart{kind: bladeDirective, name: name[1:], from: i, to: end, inside: end}
			if open < len(src) && src[open] == '(' {
				if n := closing(src[open:]); n > 0 {
					p.args, p.inside, p.to = src[open+1:open+n], open+1, open+n+1
				}
			}
			switch {
			case p.name == "verbatim":
				i = upTo(bladeText, "", i, end, "@endverbatim")
				continue
			case p.name == "php" && p.to == end:
				i = upTo(bladeCode, "", i, end, "@endphp")
				continue
			case p.name == "php":
				p.kind = bladeCode
			}
			t.parts = append(t.parts, p)
			i = p.to
		default:
			i++
		}
	}
	return t
}

func wordByte(b byte) bool {
	return b == '_' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= 0x80
}

// closing returns where the parenthesis that s begins with is closed, or -1.
func closing(s string) int {
	depth := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			if depth--; depth == 0 {
				return i
			}
		case '\'', '"':
			quote := s[i]
			for i++; i < len(s) && s[i] != quote; i++ {
				if s[i] == '\\' {
					i++
				}
			}
		}
	}
	return -1
}

func (t *template) line(at int) int { return strings.Count(t.src[:at], "\n") + 1 }

// leavesAlone matches code that ends something. Where that is in a template depends on
// directives, which the rules of PHP do not see.
var leavesAlone = regexp.MustCompile(`\b(return|continue|break|exit|die|throw|abort|dd)\b`)

// php is the template as PHP with the same lines: its code, and with all of it also what
// it shows and asks.
func (t *template) php(all bool) []byte {
	var b strings.Builder
	at := 0
	blank := func(to int) {
		if to > at {
			b.WriteString(strings.Repeat("\n", strings.Count(t.src[at:to], "\n")))
			at = to
		}
	}
	for _, p := range t.parts {
		before, after := "", ""
		switch {
		case p.kind == bladeCode:
			before, after = "<?php ", "; ?>"
			if leavesAlone.MatchString(p.args) && strings.Count(p.args, "{") == strings.Count(p.args, "}") {
				before, after = "<?php { ", "; } ?>"
			}
		case !all:
			continue
		case p.kind == bladeEcho || p.kind == bladeRaw:
			before, after = "<?php f(", "); ?>"
		case p.kind == bladeNote:
			before, after = "<?php /* ", " */ ?>"
			p.args = strings.ReplaceAll(p.args, "*/", "")
		case p.kind == bladeDirective && p.args != "" && (p.name == "dd" || p.name == "dump"):
			before, after = "<?php "+p.name+"(", "); ?>"
		case p.kind == bladeDirective && p.args != "" && p.name == "if":
			before, after = "<?php if (", ") {} ?>"
		default:
			continue
		}
		blank(p.inside)
		b.WriteString(before + p.args + after)
		at = p.inside + strings.LastIndex(t.src[p.inside:p.to], "\n") + 1 // its lines are written
		at = max(at, p.inside)
	}
	blank(len(t.src))
	return []byte(b.String())
}

// Marks of Blade itself.
var (
	// bladePlain have an end and are no conditions.
	bladePlain = of("section", "push", "pushOnce", "prepend", "prependOnce", "foreach", "forelse", "for", "while", "component", "slot", "once", "fragment",
		"verbatim", "php", "script", "assets", "teleport", "persist", "volt", "lang", "componentFirst", "style", "filter")
	// bladeEnds are conditions with an end of another name.
	bladeEnds = map[string]string{"hasSection": "endif", "sectionMissing": "endif", "hasStack": "endif"}
	// bladeGuards show something only to some people, also those of spatie/laravel-permission.
	bladeGuards = regexp.MustCompile(`^(else)?(can|canany|auth|role|hasrole|hasanyrole|hasallroles|hasexactroles|permission|haspermission|hasanypermission)$`)
	bladeRights = regexp.MustCompile(`(?i)\b(can|canAny|allows|has(Any|All)?(Permission|Role|Access|Scope|Abilit)\w*|is(Admin|Allowed|Authori[sz]ed|Granted|Authenticated)|current_user_can|user_can)\(` +
		`|\bis_?admin\b|\b(auth\([^()]*\)->|Auth::)(check|user)\(\)\s*($|&&)`)
	bladeRefusal = regexp.MustCompile(`!\s*[$\w\\]|\|\||(?i)\b(cannot|cant|denies)\(`)

	// bladeValue is a value as it is; what a call returns may be markup on purpose.
	bladeValue  = regexp.MustCompile(`^\$\w+((\??->\w+(\([^()]*\))?|\[[^\[\]()]*\])*(\??->\w+|\[[^\[\]()]*\]))?$`)
	bladeOr     = regexp.MustCompile(`\s*\?\?\s*('[^']*'|"[^"]*"|null)$`)
	bladeMarkup = regexp.MustCompile(`^\$(slot|attributes|component|__\w+)\b`)
	// bladeCleans make a value safe, bladeKeeps leave it as unsafe as it was.
	bladeCleans = regexp.MustCompile(`^(?:e|clean|strip_tags|htmlspecialchars|htmlentities|Purifier::clean|Purify::clean|sanitize\w*|wp_kses\w*|esc_\w+)\(\s*([^(),]+?)\s*(?:,.*)?\)$`)
	bladeKeeps  = regexp.MustCompile(`^(?:nl2br|trim|html_entity_decode|htmlspecialchars_decode)\(\s*([^(),]+?)\s*(?:,.*)?\)$`)

	bladeToken  = regexp.MustCompile(`csrf_(field|token)\(`)
	bladeFields = regexp.MustCompile(`(?i)<(input|select|textarea)\b`)
	formStart   = regexp.MustCompile(`(?i)<form\b`)
	formEnd     = regexp.MustCompile(`(?i)</form\s*>`)
	sentByCode  = regexp.MustCompile(`(?i)(wire:submit|@submit|(x|v)-on:submit|onsubmit)\b`)
	elsewhere   = regexp.MustCompile(`(?i)^(https?:)?//`)

	tagStart = regexp.MustCompile(`</?[a-zA-Z]`)
	htmlTag  = regexp.MustCompile(`<[^<>]*>`)
	letter   = regexp.MustCompile(`\pL`)
	telling  = regexp.MustCompile(`(?i)\b(href|action|src|name|value|onclick|wire:\w+|x-\w+)\s*[=.]|@(include|livewire|each|component|click)|<x-|<livewire`)
	varName  = regexp.MustCompile(`\$\w+`)
)

const (
	tokenOfForm = "@csrf of a form"
	noToken     = "POST without @csrf"
)

func protectionBlade(v *view, p, as string) []*gone.Function {
	if lang.IsTest(p) {
		return nil
	}
	t := readBlade(string(v.src))
	var out []*gone.Function
	if err := v.g.parse(p, t.php(false), func(v *view) { out = protectionOfPHP(v, p, as) }); err != nil || len(out) == 0 {
		return nil
	}
	f := out[0] // the template as a whole
	f.From, f.To = 1, t.line(len(t.src))
	for _, name := range varName.FindAllString(t.src, -1) {
		f.Names[name] = true
	}
	t.guards(f)
	t.escapes(f)
	return append(out, t.forms(f)...)
}

// guards notes what is shown under conditions, and those that ask for a right.
func (t *template) guards(f *gone.Function) {
	ends := set{}
	for _, p := range t.parts {
		if p.kind == bladeDirective && strings.HasPrefix(p.name, "end") {
			ends[p.name] = true
		}
	}
	type open struct {
		end   string
		guard int // of f.Things; -1: it asks for no right
	}
	var stack []open
	f.Shown = map[string]gone.Shown{}
	at := 0
	show := func(to int) {
		for _, s := range strings.Split(tagStart.ReplaceAllString(t.src[at:to], "\n$0"), "\n") {
			if s = strings.Join(strings.Fields(s), " "); !tells(s) {
				continue
			}
			x := f.Shown[s]
			f.Shown[s] = gone.Shown{Times: x.Times + 1, Conditions: x.Conditions + len(stack)}
			for _, o := range stack {
				if o.guard >= 0 {
					f.Things[o.guard].Names = append(f.Things[o.guard].Names, s)
				}
			}
		}
	}
	guard := func(p bladePart) int {
		asks := bladeGuards.MatchString(p.name) || (p.name == "if" || p.name == "elseif") && bladeRights.MatchString(p.args) && !bladeRefusal.MatchString(p.args)
		if !asks {
			return -1
		}
		text := "@" + p.name
		if p.args != "" {
			text += "(" + shorten(p.args) + ")"
		}
		f.Things = append(f.Things, gone.Thing{Kind: gone.Guard, Text: text, Line: t.line(p.from)})
		return len(f.Things) - 1
	}
	for _, p := range t.parts {
		if p.kind == bladeNote {
			show(p.from)
			at = p.to
			continue
		}
		if p.kind != bladeDirective {
			continue
		}
		end := bladeEnds[p.name]
		if end == "" {
			end = "end" + p.name
		}
		switch {
		case strings.HasPrefix(p.name, "end"):
			i := len(stack) - 1
			for i >= 0 && stack[i].end != p.name {
				i--
			}
			if i < 0 {
				continue
			}
			show(p.from)
			stack = stack[:i]
		case strings.HasPrefix(p.name, "else"):
			if len(stack) == 0 {
				continue
			}
			show(p.from)
			stack[len(stack)-1].guard = guard(p)
		case ends[end] && !bladePlain[p.name] && (p.name != "empty" || p.args != ""):
			show(p.from)
			stack = append(stack, open{end, guard(p)})
		default:
			continue
		}
		at = p.to
	}
	show(len(t.src))
}

// tells reports whether a piece of a template is more than a box around something.
func tells(s string) bool {
	return telling.MatchString(s) || strings.Contains(s, "{{") || strings.Contains(s, "{!!") || letter.MatchString(htmlTag.ReplaceAllString(s, ""))
}

func shorten(s string) string {
	const longest = 80
	r := []rune(strings.Join(strings.Fields(s), " "))
	if len(r) > longest {
		return string(r[:longest]) + "…"
	}
	return string(r)
}

// escapes notes values that are made safe, and those that are shown as they are.
func (t *template) escapes(f *gone.Function) {
	value := func(s string) string {
		s = bladeOr.ReplaceAllString(strings.Join(strings.Fields(s), " "), "")
		if !bladeValue.MatchString(s) || bladeMarkup.MatchString(s) {
			return ""
		}
		return s
	}
	raw := map[string]int{}
	bare := func(s string, n int) string { return s + " as it is, " + strconv.Itoa(n) }
	for _, p := range t.parts {
		if p.kind != bladeRaw {
			continue
		}
		s := strings.TrimSpace(p.args)
		if m := bladeKeeps.FindStringSubmatch(s); m != nil {
			s = m[1]
		}
		if s = value(s); s != "" {
			raw[s]++
			f.Names[bare(s, raw[s])] = true
		}
	}
	for _, p := range t.parts {
		s := strings.TrimSpace(p.args)
		switch p.kind {
		case bladeEcho:
		case bladeRaw:
			m := bladeCleans.FindStringSubmatch(s)
			if m == nil {
				continue
			}
			s = m[1]
		default:
			continue
		}
		if s = value(s); s != "" {
			f.Things = append(f.Things, gone.Thing{Kind: gone.Care, Verb: "escape", Text: s, Root: bare(s, raw[s]+1), Line: t.line(p.from)})
		}
	}
}

// forms returns one function for each form: another one that has a token does not help it.
func (t *template) forms(f *gone.Function) []*gone.Function {
	src := t.withoutNotes()
	var tokens []int
	for _, p := range t.parts {
		if p.kind == bladeDirective && p.name == "csrf" || (p.kind == bladeEcho || p.kind == bladeRaw) && bladeToken.MatchString(p.args) {
			tokens = append(tokens, p.from)
		}
	}
	var out []*gone.Function
	seen := map[string]int{}
	end := 0
	for _, at := range formStart.FindAllStringIndex(src, -1) {
		if at[0] < end {
			continue
		}
		tag, attrs := htmlAttributes(src[at[1]:])
		end = len(src)
		if x := formEnd.FindStringIndex(src[at[1]+tag:]); x != nil {
			end = at[1] + tag + x[1]
		}
		name := "The form"
		if action := strings.TrimSpace(strings.NewReplacer("{{", "", "}}", "", "{!!", "", "!!}", "").Replace(attrs["action"])); action != "" {
			name += " to " + shorten(action)
		}
		scope := f.Scope
		if seen[name]++; seen[name] > 1 {
			scope += "~" + strconv.Itoa(seen[name])
		}
		form := &gone.Function{Scope: scope, Group: path.Dir(f.Scope), Name: name, From: t.line(at[0]), To: t.line(end), Names: map[string]bool{}}
		has := false
		tokens = slices.DeleteFunc(tokens, func(x int) bool {
			if x < at[0] || x >= end {
				return false
			}
			has = true
			form.Things = append(form.Things, gone.Thing{Kind: gone.Plain, Text: tokenOfForm, Line: t.line(x)},
				gone.Thing{Kind: gone.Care, Verb: "have", Text: "@csrf", Root: noToken, Names: []string{"@csrf"}, Line: t.line(x)})
			return true
		})
		if !has && strings.EqualFold(attrs["method"], "post") && !elsewhere.MatchString(attrs["action"]) && !sentByCode.MatchString(src[at[0]:at[1]+tag]) {
			form.Names[noToken] = true
		}
		out = append(out, form)
	}
	// Fields without a form belong to one in another template.
	if len(out) > 0 || !bladeFields.MatchString(src) {
		return out
	}
	f.Names[noToken] = true
	for _, x := range tokens {
		if strings.HasPrefix(src[x:], "@csrf") || strings.Contains(src[x:min(x+40, len(src))], "csrf_field") {
			delete(f.Names, noToken)
			f.Things = append(f.Things, gone.Thing{Kind: gone.Plain, Text: "@csrf", Line: t.line(x)},
				gone.Thing{Kind: gone.Care, Verb: "have", Text: "@csrf", Root: noToken, Names: []string{"@csrf", tokenOfForm}, Line: t.line(x)})
		}
	}
	return out
}

// withoutNotes is the source with spaces for its comments and for what is shown as text.
func (t *template) withoutNotes() string {
	b := []byte(t.src)
	for _, p := range t.parts {
		if p.kind == bladeNote || p.kind == bladeText {
			for i := p.from; i < p.to; i++ {
				if b[i] != '\n' {
					b[i] = ' '
				}
			}
		}
	}
	return string(b)
}

// htmlAttributes reads a tag from the end of its name. Values may have Blade in them,
// with quotes and ">" of its own. n is where the tag ends.
func htmlAttributes(s string) (n int, attrs map[string]string) {
	attrs = map[string]string{}
	// skip returns where the piece of Blade at i ends, or i.
	skip := func(i int) int {
		for open, end := range map[string]string{"{{": "}}", "{!!": "!!}"} {
			if strings.HasPrefix(s[i:], open) {
				if to := strings.Index(s[i:], end); to > 0 {
					return i + to + len(end)
				}
			}
		}
		return i
	}
	name := ""
	for i := 0; i < len(s); {
		if to := skip(i); to > i {
			i = to
			continue
		}
		switch c := s[i]; {
		case c == '>':
			return i + 1, attrs
		case c == '@':
			i += len(bladeName.FindString(s[i:]))
			if i < len(s) && s[i] == '(' {
				i += max(closing(s[i:]), 0)
			}
			if s[min(i, len(s)-1)] != '=' {
				i++
			}
		case c == '=':
			for i++; i < len(s) && (s[i] == ' ' || s[i] == '\n'); i++ {
			}
			if i == len(s) {
				break
			}
			quote, from := s[i], i
			if quote == '"' || quote == '\'' {
				from++
				i++
			} else {
				quote = 0
			}
			for i < len(s) && s[i] != quote && (quote != 0 || !strings.ContainsRune(" \t\r\n>", rune(s[i]))) {
				i = max(skip(i), i+1)
			}
			i = min(i, len(s))
			attrs[strings.ToLower(name)] = s[from:i]
			if quote != 0 {
				i++
			}
			name = ""
		case wordByte(c):
			from := i
			for i < len(s) && (wordByte(s[i]) || s[i] == '-' || s[i] == ':' || s[i] == '.') {
				i++
			}
			name = s[from:i]
		default:
			i++
		}
	}
	return len(s), attrs
}
