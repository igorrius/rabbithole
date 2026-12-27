package syntax

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestProtectionOfPython(t *testing.T) {
	in := func(body string) string {
		return "class Orders:\n    def save(self, o):\n" + body + "\n        store(o)"
	}
	for _, tt := range []struct{ name, file, src, want string }{
		{"check", "a.py", in("{{        if o.qty <= 0:\n            raise ValueError('qty')}}"), "3 Orders.save does not check o.qty <= 0 any more"},
		{"check with a status", "a.py", in("{{        if not o.paid:\n            return jsonify(error='x'), 403}}"), "3 Orders.save does not check not o.paid any more"},
		{"check with an answer", "a.py", in("{{        if o.qty > 5:\n            return {'error': 'x'}}}"), "3 Orders.save does not check o.qty > 5 any more"},
		{"check of nothing", "a.py", in("{{        if o is None:\n            return}}"), "3 Orders.save does not check o is None any more"},
		{"check in elif", "a.py", in("        if a:\n            f()\n{{        elif not o:\n            abort(404)}}"), "5 Orders.save does not check not o any more"},
		{"check that does more now", "a.py", in("{{        if not o.paid:\n            raise E()\n}}        o.x = 1<<\n        if not o.paid:\n            if o.free:\n                o.paid = True\n            else:\n                raise E()>>"), ""},
		{"assert", "a.py", in("{{        assert o.qty > 0}}"), "3 Orders.save does not check o.qty > 0 any more"},
		{"assert for types", "a.py", in("{{        assert o is not None\n        assert isinstance(o, Order)}}"), ""},
		{"early return is no check", "a.py", in("{{        if o.saved:\n            return o}}"), ""},
		{"another way to check", "a.py", in("{{        if o.locked:\n            raise E()}}<<        if o.locked or o.old:\n            raise E()>>"), ""},
		{"call", "a.py", in("{{        self.check_access(o)}}"), "3 Orders.save does not call self.check_access any more"},
		{"call has moved", "a.py", in("{{        self.check_access(o)}}<<        rights.check_access(o)>>"), ""},
		{"condition that only calls", "a.py", in("{{        if not user.has_perm('save'):\n            raise PermissionDenied}}"), "3 Orders.save does not call user.has_perm any more"},
		{"status of an answer", "a.py", "def f():\n    r = requests.get(u, timeout=5)\n{{    r.raise_for_status()\n}}    return r.json()", "3 f does not call r.raise_for_status any more"},
		{"answer is gone too", "a.py", "def f():\n{{    r = requests.get(u, timeout=5)\n    r.raise_for_status()\n}}    return cached()", ""},
		{"unsafe yaml", "a.py", "def f(p):\n    return yaml.{{safe_load}}<<load>>(p)", "2 f does not call yaml.safe_load any more"},
		{"decorator", "a.py", "{{@login_required\n}}@require_POST\ndef save(request):\n    store(request)", "1 save does not have @login_required any more"},
		{"decorator for another", "a.py", "{{@login_required}}<<@permission_required('save')>>\ndef save(request):\n    store(request)", ""},
		{"dependency", "a.py", "@app.post('/orders')\ndef save(o: Order{{, user: User = Depends(get_current_user)}}):\n    store(o)", "2 save does not have Depends(get_current_user) any more"},
		{"dependency as a type", "a.py", "@app.post('/orders')\ndef save(o: Order, user: {{User = Depends(get_current_user)}}<<CurrentUser>>):\n    store(o)", ""},
		{"dependency of a route", "a.py", "@app.post('/orders'{{, dependencies=[Depends(verify_token)]}})\ndef save(o: Order):\n    store(o)", "1 save does not have Depends(verify_token) any more"},
		{"any dependency", "a.py", "def save(o: Order{{, db: Session = Depends(get_db)}}):\n    store(o)", ""},
		{"permission classes", "a.py", "class V(APIView):\n    permission_classes = [{{IsAuthenticated}}<<AllowAny>>]", "2 V does not ask for IsAuthenticated any more"},
		{"mixin", "a.py", "class V({{LoginRequiredMixin, }}View):\n    x = 1", "1 V does not inherit LoginRequiredMixin any more"},
		{"middleware", "settings.py", "MIDDLEWARE = [\n    'a.GZipMiddleware',\n{{    'django.middleware.csrf.CsrfViewMiddleware',\n}}]", "3 settings.py does not have CsrfViewMiddleware any more"},
		{"transaction", "a.py", "def f(o):\n    {{with transaction.atomic():}}<<if True:>>\n        store(o)", "2 f does not run in transaction.atomic any more"},
		{"transaction as a decorator", "a.py", "{{@transaction.atomic\n}}def f(o):\n    store(o)", "1 f does not run in transaction.atomic any more"},
		{"transaction in another way", "a.py", "{{@transaction.atomic\n}}def f(o):\n    {{store(o)}}<<with transaction.atomic():\n        store(o)>>", ""},
		{"row lock", "a.py", "def f(x):\n    return Order.objects{{.select_for_update()}}.get(id=x)", "2 f does not call select_for_update any more"},
		{"lock", "a.py", "def f(self):\n    {{with self._lock:}}<<if self.on:>>\n        self.n += 1", "2 f does not hold self._lock any more"},
		{"lock in another way", "a.py", "def f(self):\n    {{self._lock.acquire()\n    try:\n        self.n += 1\n    finally:\n        self._lock.release()}}<<with self._lock:\n        self.n += 1>>", ""},
		{"finally", "a.py", "def f(p):\n    c = connect(p)\n    {{try:\n        copy(c)\n    finally:\n        c.close()}}<<copy(c)>>", "3 f does not call c.close() at the end any more"},
		{"with instead of finally", "a.py", "def f(p):\n    {{c = open(p)\n    try:\n        copy(c)\n    finally:\n        c.close()}}<<with open(p) as c:\n        copy(c)>>", ""},
		{"file that is left", "a.py", "import os\ndef f(p):\n    {{try:\n        copy(p)\n    finally:\n        os.unlink(p)}}<<copy(p)>>", "3 f does not call os.unlink() at the end any more"},
		{"except", "a.py", "def f():\n    {{try:\n        load()\n    except E as e:\n        log.error(e)}}<<load()>>", "2 f does not catch errors any more"},
		{"except that only raises", "a.py", "def f():\n    {{try:\n        load()\n    except E as e:\n        raise F() from e}}<<load()>>", ""},
		{"time limit", "a.py", "def f():\n    return requests.get(u{{, timeout=5}})", "2 f has no time limit any more: timeout is gone"},
		{"generated", "a.py", "# Generated by the protocol buffer compiler.  DO NOT EDIT!\ndef f(o):\n{{    if not o:\n        raise E()\n}}    store(o)", ""},
		{"weaker test", "test_a.py", "def test_a():\n    assert f(1)\n{{    assert f(2)\n}}", "2 test_a checks less than before: 1 of 2 checks is gone"},
		{"parametrized test", "test_a.py", "<<@pytest.mark.parametrize('x', [1, 2])\n>>def test_a(<<x>>):\n    assert f({{1}}<<x>>)\n{{    assert f(2)\n}}", ""},
		{"lost test", "tests/test_a.py", "class TestA:\n    def test_a(self):\n        assert f()\n{{\n    def test_b(self):\n        assert g()\n}}", "5 TestA.test_b is gone, and no new test has come for it"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			old := onlyNew.ReplaceAllString(phpOld.ReplaceAllString(tt.src, "$1"), "")
			now := phpOld.ReplaceAllString(onlyNew.ReplaceAllString(tt.src, "$1"), "")
			if got := lostIn(t, tt.file, old+"\n", now+"\n"); got != tt.want {
				t.Errorf("got  %q\nwant %q", got, tt.want)
			}
		})
	}
}

func TestPromisesOfPython(t *testing.T) {
	for src, want := range map[string]string{
		`def f(self, a, b=1, *c: str, d: int, e=2, **g): pass`:                          `keyword **|keyword a|keyword b|keyword d|keyword e|param a ?|param b? ?|param c? str|param d int|result ?`,
		`def f(a, /, b): pass`:                                                          `keyword b|param a ?|param b ?|result ?`,
		`def f(a: t.Optional["Order"], b: Union[int, str] = None) -> List[int]: ...; x`: `keyword a|keyword b|param a Order | None|param b? int | str | None|result list[int]`,
		`def f(a: float, b: Sequence[int], c: Any, d: Annotated[int, Query()]): x`:      `keyword a|keyword b|keyword c|keyword d|param a float | int|param b Sequence[int] | list[int] | tuple[int] | tuple[int,...]|param c ?|param d int|result ?`,
		`def f() -> Order | None: x`:                                                    `nil None|result Order`,
		`def f() -> None: x`:                                                            `result void`,
		"def f(a):\n    if a:\n        return None\n    return 1":                       `keyword a|nil None|param a ?|result ?`,
		"def f(a):\n    if a:\n        return\n    g()":                                 `keyword a|param a ?|result ?`,
		"def f(a):\n    if a:\n        return\n    yield 1\n    return 2":               `keyword a|param a ?|result ?`,
		"def f() -> A:\n    raise E()":                                                  `result A|stop raise an error`,
		"def f() -> A:\n    raise NotImplementedError":                                  `result A`,
		"def f() -> A:\n    try:\n        raise E()\n    except E:\n        raise F()":  `result A`,
		"def f() -> A:\n    sys.exit(1)":                                                `result A|stop end the program`,
		"def f() -> A:\n    def g():\n        raise E()\n    return g":                  `result A`,
		"async def f() -> A:\n    return 1":                                             `async|result A`,
	} {
		g, _ := For("a.py")
		file, err := g.Read("a.py", "a.py", []byte(src+"\n"))
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, f := range file.Decls[0].Facts {
			if slices.Contains([]string{"param", "result", "nil", "stop", "keyword", "async"}, f.Kind) {
				got = append(got, strings.TrimSpace(f.Kind+" "+f.Text))
			}
		}
		slices.Sort(got)
		if s := strings.Join(got, "|"); s != want {
			t.Errorf("%s\ngot  %s\nwant %s", src, s, want)
		}
	}
}

func TestCallsOfPython(t *testing.T) {
	g, _ := For("a.py")
	for src, want := range map[string]bool{
		"f()": true, "await f()": false, "if f(): pass": true, "if not f(): pass": true, "x = 1 + f()": true, "f().id": true, "g(f())": false, "[f()]": false,
		"x = f(); await x": false, "x = f(); x.id": true, "a, b = f()": true, "for x in f(): pass": true, "x = 1 if f() else 2": true, "x = f() if a else 2": false,
		"async with f(): pass": false, "return f()": false, "f'{f()}'": true, "x = f()['a']": true, "lambda: f()": false, "async for x in f(): pass": false,
	} {
		if got := g.Unwaited("a.py", []byte(src+"\n"), 1, strings.Index(src, "f()")+1); got != want {
			t.Errorf("%s: %v", src, got)
		}
	}
	for src, want := range map[string]string{"f(1, b=2)": "1 [b] true", "f(*a, b=2)": "0 [b] false", "f(x(c=1), **k)": "1 [] false"} {
		given, _ := g.Given("a.py", []byte(src+"\n"), 1, 1)
		if got := fmt.Sprint(given.Positional, given.Names, given.All); got != want {
			t.Errorf("%s: %s", src, got)
		}
	}
	if got := fmt.Sprint(g.Touched("a.py", []byte("f(\n    1,\n)\n"), map[int]bool{2: true})); got != "[1]" {
		t.Errorf("touched: %s", got)
	}
}

func TestOutsideOfPython(t *testing.T) {
	g, _ := For("a.py")
	for _, tt := range []struct {
		path, name, text string
		want             bool
	}{
		{"shop/a.py", "money", "def money(): pass", false},
		{"shop/a.py", "money", "@app.get('/')\ndef money(): pass", true},
		{"shop/a.py", "money", "# comment\n@functools.lru_cache(maxsize=None)\ndef money(): pass", false},
		{"shop/a.py", "Money", "class Money: pass", false},
		{"shop/a.py", "Money", "@dataclass(frozen=True)\nclass Money(Generic[T], BaseModel, metaclass=M):\n    class Meta(X): pass", false},
		{"shop/a.py", "Money", "class Money(models.Model): pass", true},
		{"shop/a.py", "Bad", "class Bad(ShopError): pass", false},
		{"shop/a.py", "limit", "def limit():\n    class A(X): pass", false},
		{"shop/a.py", "LIMIT", "LIMIT = 5", false},
		{"shop/a.py", "app", "app = FastAPI()", true},
		{"shop/a.py", "__version__", "__version__ = '1'", true},
		{"shop/settings.py", "LIMIT", "LIMIT = 5", true},
		{"shop/migrations/0001.py", "forward", "def forward(): pass", true},
	} {
		if got := g.Outside(tt.path, tt.name, tt.text); got != tt.want {
			t.Errorf("%s %s: %v", tt.path, tt.text, got)
		}
	}
	for text, want := range map[string]bool{"def _f(self): pass": true, "def f(self): pass": false, "def __init__(self): pass": false} {
		if got := g.Inner(text, "class A:\n"); got != want {
			t.Errorf("%s: %v", text, got)
		}
	}
	if g.Inner("def _f(self): pass", "class A(Base):\n") {
		t.Error("the base may ask for it")
	}
}
