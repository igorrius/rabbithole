package syntax

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestMarksOfPython(t *testing.T) {
	for _, tt := range []struct {
		name, file, src string
		want            []string
	}{
		{"forgotten error", "a.py", "try:\n    save()\nexcept Exception:\n    pass\ntry:\n    save()\nexcept Exception:\n    # it is only a hint\n    pass\ntry:\n    save()\nexcept (OSError, m.Refused) as e: ...", []string{"errors 12 The error is caught and forgotten", "errors 3 The error is caught and forgotten"}},
		{"empty result", "a.py", "def f():\n    try:\n        return load()\n    except Exception:\n        return []", []string{"errors 5 The error is lost: the caller gets []"}},
		{"skipped step", "a.py", "for x in xs:\n    try:\n        send(x)\n    except Exception:\n        continue", []string{"errors 4 A failed step is skipped"}},
		{"error that is told", "a.py", "def f():\n    try:\n        save()\n    except Exception as e:\n        log.error(e)\n    try:\n        save()\n    except Exception:\n        return False\n    try:\n        save()\n    except Exception:\n        log.exception('x')\n        return None", nil},
		{"missing value", "a.py", "def f(x):\n    try:\n        return Order.objects.get(id=x)\n    except Order.DoesNotExist:\n        return None\n    try:\n        return cache[x]\n    except (KeyError, ValueError):\n        pass\n    try:\n        f.close()\n    except Exception:\n        pass\n    try:\n        import ujson\n    except Exception:\n        pass", nil},
		{"documented", "a.py", "def f():\n    \"\"\"Failures are ignored: the cache is optional.\"\"\"\n    try:\n        warm()\n    except Exception:\n        pass", nil},
		{"bare except", "a.py", "try:\n    save()\nexcept:\n    log.error('x')\ntry:\n    save()\nexcept:\n    undo()\n    raise\ntry:\n    save()\nexcept:\n    sys.exit(1)\ntry:\n    save()\nexcept:\n    pass", []string{"errors 16 The error is caught", "errors 3 A bare except"}},
		{"suppressed", "a.py", "from contextlib import suppress\nwith suppress(Exception):\n    save()\nwith suppress(KeyError):\n    del a[1]\nwith suppress(Exception):\n    f.close()", []string{"errors 2 The error is caught and forgotten"}},
		{"leaving finally", "a.py", "def f():\n    try:\n        save()\n    finally:\n        for x in xs:\n            break\n        return 1", []string{"errors 7 This return in finally"}},
		{"no error", "a.py", "raise NotImplemented\nraise NotImplemented('x')\ndef f():\n    raise NotImplementedError", []string{"errors 1 NotImplemented is no error", "errors 2 NotImplemented is no error", "unused 2 This code never runs"}},
		{"silenced checker", "a.py", "import yaml  # type: ignore\nf(1)  # type: ignore\n\ng(1)  # type: ignore[arg-type]\n\nh(1)  # type: ignore  # the stub is wrong", []string{"errors 2 # type: ignore hides"}},
		{"results nobody looks at", "a.py", "import asyncio\nasync def f():\n    await asyncio.gather(a(), return_exceptions=True)\n    r = await asyncio.gather(a(), return_exceptions=True)\n    await asyncio.gather(a())", []string{"errors 3 With return_exceptions=True"}},
		{"tasks", "a.py", "import asyncio\nasync def f(tg):\n    asyncio.create_task(g())\n    t = asyncio.create_task(g())\n    tg.create_task(g())\n    await asyncio.create_task(g())", []string{"concurrency 3 Nothing keeps this task"}},
		{"blocking", "a.py", "import time, requests\nfrom subprocess import run\nasync def f():\n    time.sleep(1)\n    requests.get(url)\n    run(['ls'])\n    await asyncio.to_thread(time.sleep, 1)\n    def g():\n        time.sleep(1)\ndef h():\n    time.sleep(1)", []string{"concurrency 4 time.sleep stops everything", "concurrency 5 requests.get stops everything", "concurrency 6 run stops everything"}},
		{"shared default", "a.py", "def f(a, xs=[], *, d: dict = {}):\n    xs.append(a)\n    return d.get(a)\ndef g(xs=[]):\n    return len(xs)\ndef h(xs=[]):\n    xs = list(xs)\n    xs.append(1)", []string{"concurrency 1 There is one list for all calls, and f changes it"}},
		{"requests without a limit", "a.py", "import requests\nfrom requests import post as send\nimport urllib.request\nimport httpx\nrequests.get(url)\nsend(url, json=x)\nurllib.request.urlopen(url)\nrequests.get(url, timeout=5)\nrequests.get(url, **kw)\nhttpx.get(url)\ns = requests.Session()\ndef f():\n    s.get(url)\ndef g(s):\n    s.get(url)", []string{"resources 13 This has no time limit", "resources 5 This has no time limit", "resources 6 This has no time limit", "resources 7 This has no time limit"}},
		{"open files", "a.py", "def f(p):\n    f = open(p)\n    return json.load(f)\ndef g(p):\n    f = open(p)\n    f.close()\ndef h(p):\n    f = open(p)\n    return f\ndef i(p):\n    f = open(p)\n    keep(f)\ndef j(p):\n    f = open(p)\n    x = f.read()\n    return x\ndef k(p):\n    f = open(p)\n    with f:\n        pass", []string{"resources 14 f is never closed", "resources 2 f is never closed"}},
		{"lock", "a.py", "def f():\n    lock.acquire()\n    work()\n    lock.release()\ndef g():\n    lock.acquire()\n    try:\n        work()\n    finally:\n        lock.release()\ndef h():\n    lock.acquire()", []string{"resources 2 If something fails before lock.release()"}},
		{"never runs", "a.py", "def f(x):\n    return 1\n    g(x)\ndef h():\n    raise NotImplementedError\n    yield\nif True:\n    f()\nif a:\n    f()\nelif b:\n    f()\nelif a:\n    f()\nif False:\n    from x import y\nif a:\n    if a:\n        f()\nif m():\n    f()\nelif m():\n    f()\nwhile True:\n    f()", []string{"unused 13 This condition was asked", "unused 3 This code never runs", "unused 7 This condition is always true"}},
		{"assert of a tuple", "a.py", "assert (a, 'a is missing')\nassert (a), 'a'\nassert a, 'a'", []string{"unused 1 This assert can never fail"}},
		{"left over", "a.py", "import pdb\nbreakpoint()\npdb.set_trace()\nprint(1)", []string{"unused 2 breakpoint() stops", "unused 3 pdb.set_trace() stops"}},
		{"secrets", "a.py", "API_KEY = 'a8f5f167f44f4964e6c998dee827110c'\nSECRET_KEY = os.environ['SECRET_KEY']\nconnect(password='hunter2hunter2')\nc = {'password': 'hunter2hunter2', 'db': 'postgres://app:s3cretpw@db.prod.net/x'}\ndef f(token='abc12345678'): ...\nx = os.getenv('API_KEY', 'hunter2hunter2')\napp.config['SECRET_KEY'] = 'hunter2hunter2'\ndef g():\n    'postgres://app:s3cretpw@db.prod.net/x'",
			[]string{"hardcode 1 The value of API_KEY", "hardcode 3 The value of password", "hardcode 4 The value of password", "hardcode 4 This address has a password", "hardcode 5 The value of token", "hardcode 6 The value of API_KEY", "hardcode 7 The value of SECRET_KEY"}},
		{"addresses", "a.py", "import httpx\nhttpx.get('https://api.shop.io/v1')\nhttpx.post(f'https://api.shop.io/{x}')\nc = httpx.Client(base_url='https://api.shop.io')\nl = 'https://shop.io'\nhttpx.request('GET', 'https://api.shop.io')\nhttpx.get('http://localhost')\nd.get('https://shop.io')", []string{"hardcode 2 The address of api.shop.io", "hardcode 3 The address of api.shop.io", "hardcode 4 The address of api.shop.io", "hardcode 6 The address of api.shop.io"}},
		{"tests", "test_a.py", "def test_a():\n    save()\ndef test_b():\n    assert True\ndef test_c():\n    with pytest.raises(ValueError):\n        save()\n@pytest.mark.skip\ndef test_d():\n    assert a\n@pytest.mark.skip(reason='no server')\ndef test_e():\n    assert a\ndef test_f():\n    pytest.skip()\ndef test_does_not_raise():\n    save()\ndef helper():\n    save()\nclass TestX(TestCase):\n    def test_g(self):\n        self.assertEqual(a, 1)\n    def test_h(self):\n        self.assertTrue(True)\ndef test_i():\n    check_all()",
			[]string{"tests 1 test_a checks nothing", "tests 15 test_f is always skipped", "tests 23 test_h checks nothing", "tests 3 test_b checks nothing", "tests 8 test_d is always skipped"}},
		{"checks that check nothing", "test_a.py", "def test_a():\n    m.assert_called_once\n    m.assert_called_once()\n    assert m.called_once_with(1)\n    assert (a, 'x')\n    with pytest.raises(Exception):\n        f()\n    with pytest.raises(Exception, match='x'):\n        f()\n    with pytest.raises(Exception) as e:\n        f()",
			[]string{"tests 2 assert_called_once is not called", "tests 4 called_once_with() is no check", "tests 5 This assert can never fail", "tests 6 Any mistake passes this check"}},
		{"no words about tests", "test_a.py", "import requests\nPASSWORD = 'hunter2hunter2'\ndef test_a():\n    requests.get('https://api.shop.io')\n    try:\n        f()\n    except Exception:\n        pass\n    assert a", nil},
		{"generated", "a.py", "# Generated by the protocol buffer compiler.  DO NOT EDIT!\nbreakpoint()", nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			g, _ := For(tt.file)
			list, err := g.Findings(tt.file, []byte(tt.src+"\n"))
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, f := range list {
				if f.Kind != "floating" {
					got = append(got, fmt.Sprintf("%s %d %s", f.Kind, f.Line, f.Text))
				}
			}
			slices.Sort(got)
			if !slices.EqualFunc(got, tt.want, strings.HasPrefix) {
				t.Errorf("got  %q\nwant %q", got, tt.want)
			}
		})
	}
}
