package syntax

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestMarksOfTypeScript(t *testing.T) {
	for _, tt := range []struct {
		name, file, src string
		want            []string
	}{
		{"forgotten error", "a.ts", "async function f() {\n  try {\n    await save();\n  } catch {}\n  try { await save(); } catch (e) {\n    // it is only a hint\n  }\n}", []string{"errors 4 The error is caught and forgotten"}},
		{"empty result", "a.ts", "async function f() {\n  try {\n    return await load();\n  } catch (e) {\n    return [];\n  }\n}", []string{"errors 5 The error is lost: the caller gets []"}},
		{"skipped step", "a.ts", "for (const x of xs) {\n  try {\n    send(x);\n  } catch {\n    continue;\n  }\n}", []string{"errors 4 A failed step is skipped"}},
		{"error that is told", "a.ts", "async function f() {\n  try { await save(); } catch (e) { toast(e); }\n  try { await save(); } catch { return false; }\n  try { await save(); } catch { setFailed(true); return null; }\n}", nil},
		{"missing value", "a.ts", "function f() {\n  try { return JSON.parse(localStorage.getItem(\"x\")!); } catch { return null; }\n}\nfunction g() {\n  try { return new URL(x).host; } catch { return \"\"; }\n}", nil},
		{"dropped promise", "a.ts", "save().catch(() => {});\nload().catch(() => null);\nsocket.close().catch(() => {});\nsave().catch(report);\nsave().catch(() => {}); // sent again later\nconst a = b.catch(() => []);", []string{"errors 1 What goes wrong in save", "errors 2 What goes wrong in load"}},
		{"results nobody looks at", "a.ts", "await Promise.allSettled(all);\nconst r = await Promise.allSettled(all);", []string{"errors 1 Promise.allSettled never fails"}},
		{"silenced compiler", "a.ts", "// @ts-ignore\nf(1);\n// @ts-expect-error the types of the library are wrong\nf(2);\n// The library has no types.\n// @ts-ignore\nf(3);", []string{"errors 1 @ts-ignore keeps the compiler"}},
		{"async callbacks", "a.ts", "xs.forEach(async (x) => { await send(x); });\nxs.filter(async (x) => await ok(x));\nawait Promise.all(xs.map(async (x) => send(x)));\nnew Promise(async (done) => { done(await load()); });\nxs.forEach((x) => { log(x); });", []string{"concurrency 1 forEach does not wait", "concurrency 2 filter does not wait", "concurrency 4 An error in the async function"}},
		{"async effect", "a.tsx", "function A() {\n  useEffect(async () => { await load(); }, []);\n}", []string{"concurrency 2 useEffect takes the promise"}},
		{"blob", "a.ts", "const u = URL.createObjectURL(b);", []string{"resources 1 The address of createObjectURL"}},
		{"blob that is given up", "a.ts", "const u = URL.createObjectURL(b);\nURL.revokeObjectURL(u);", nil},
		{"never runs", "a.ts", "function f(x) {\n  return 1;\n  log(x);\n}\nfunction g() {\n  return h();\n  function h() {}\n}\nif (true) {}\nif (a) {} else if (b) {} else if (a) {}\nif (a) { if (a) {} }", []string{"unused 3 This code never runs", "unused 9 This condition is always true", "unused 10 This condition was asked"}},
		{"secrets", "a.ts", "const apiKey = \"a8f5f167f44f4964e6c998dee827110c\";\nconst x = { password: \"hunter2hunter2\", label: \"Password 1 here\" };\nconst db = \"postgres://app:s3cretpw@db.prod.net/x\";\nconst token = process.env.TOKEN;", []string{"hardcode 1 The value of apiKey", "hardcode 2 The value of password", "hardcode 3 This address has a password"}},
		{"addresses", "a.tsx", "fetch(\"https://api.shop.io/v1\");\nfetch(`https://api.shop.io/${id}`);\nconst c = { baseURL: \"https://api.shop.io\" };\nconst l = <a href=\"https://shop.io\">x</a>;\nfetch(\"/api/x\");\nfetch(\"http://localhost:3000\");", []string{"hardcode 1 The address of api.shop.io", "hardcode 2 The address of api.shop.io", "hardcode 3 The address of api.shop.io"}},
		{"tests", "a.test.ts", "it.only(\"a\", () => { expect(1).toBe(1); });\ndescribe.skip(\"b\", () => {});\nit(\"c\", () => { save(); });\nit(\"d\", () => { assertSaved(); });\nit(\"e\", async () => { await screen.findByText(\"x\"); });\nit.each([1])(\"f\", (n) => { expect(n).toBe(1); });\nxit(\"g\", () => { expect(1).toBe(1); });", []string{"tests 1 Only this runs", "tests 2 b is always skipped", "tests 3 c checks nothing", "tests 7 g is always skipped"}},
		{"no words about tests", "a.test.ts", "const apiKey = \"a8f5f167f44f4964e6c998dee827110c\";\nit(\"a\", async () => { try { await x(); } catch {} expect(1).toBe(1); });", nil},
		{"generated", "a.ts", "/* eslint-disable */\n// This file was automatically generated.\nsave().catch(() => {});", nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			g, _ := For(tt.file)
			list, err := g.Findings(tt.file, []byte(tt.src))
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
			same := len(got) == len(tt.want)
			for _, w := range tt.want {
				same = same && slices.ContainsFunc(got, func(g string) bool { return strings.HasPrefix(g, w) })
			}
			if !same {
				t.Errorf("got  %q\nwant %q", got, tt.want)
			}
		})
	}
}
