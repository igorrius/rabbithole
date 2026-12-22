package linked

import (
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/lang"
	"github.com/igorrius/rabbithole/internal/syntax"
)

// leading returns the names of the calls that may lead into the repository.
func leading(t *testing.T, code files) string {
	t.Helper()
	php, _ := lang.Of("a.php")
	a := New(php, Config{CacheDir: t.TempDir()})
	if _, err := a.Analyzer.Load(t.Context(), code, nil); err != nil {
		t.Fatal(err)
	}
	a.src = code
	if err := a.export(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	leads := a.leads()
	g, _ := syntax.For("a.php")
	src := code["a.php"]
	sites, err := g.Sites("a.php", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, s := range sites {
		if leads(site{path: "a.php", Site: s}) {
			out = append(out, src[s.Off:s.Off+strings.IndexAny(src[s.Off:], "() ;")])
		}
	}
	return strings.Join(out, " ")
}

func TestCallsThatMayLeadIntoTheRepository(t *testing.T) {
	code := files{
		"a.php": `<?php
use App\Orders as Shop;
class A {
  use T { save as keep; }
  function f($x, $how) {
    strlen($x); $x->where(1); Str::upper($x); \trim($x);
    $x->SAVE(); $x->active(); $x->keep(); Str::shout(1); $how(); $x->$how();
    new Shop(); new static(); new Other(); \App\helper(1);
  }
}
`,
		"b.php": "<?php\nnamespace App;\nclass Orders { function save() {} function scopeActive($q) {} }\nfunction helper($x) {}\nStr::macro('shout', fn () => 1);\n",
	}
	if got, want := leading(t, code), `SAVE active keep shout $how $how Shop static helper`; got != want {
		t.Errorf("%s", got)
	}
	// One class takes any method, so any may lead to it; functions still do not.
	code["b.php"] = "<?php\nclass Any { function __call($n, $a) {} }\n"
	code["a.php"] = "<?php\nfunction g($x) { strlen($x); $x->where(1); Str::upper(1); }\n"
	if got := leading(t, code); got != "where upper" {
		t.Errorf("%s", got)
	}
}

func TestLostText(t *testing.T) {
	var l lost
	at := func(path string, line int) { l.add(site{path: path, Site: syntax.Site{Line: line}}) }
	at("b.php", 3)
	if got := l.text(9); got != "1 of 9 calls could not be followed, because it is not known what it is called on: b.php:3" {
		t.Error(got)
	}
	at("a.php", 1)
	at("a.php", 2)
	if got := l.text(9); !strings.HasPrefix(got, "3 of 9 calls") || !strings.HasSuffix(got, ", such as in a.php:1, b.php:3") {
		t.Error(got)
	}
}
