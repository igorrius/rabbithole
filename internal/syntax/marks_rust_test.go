package syntax

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestMarksOfRust(t *testing.T) {
	// The code of a function starts at line 2.
	fn := func(code string) string { return "fn f(x: Order) -> Result<i32, Error> {\n" + code + "\n}\n" }
	async := func(code string) string { return "async fn f(x: Order) -> Result<i32, Error> {\n" + code + "\n}\n" }
	tests := func(code string) string { return "#[cfg(test)]\nmod tests {\n" + code + "\n}\n" }
	for _, tt := range []struct {
		name, file, src string
		want            []string
	}{
		{"forgotten error", "a.rs", fn("if let Err(_) = save(x) {}\nmatch save(x) {\nOk(v) => use_it(v),\nErr(_) => {}\n}\nmatch save(x) { Ok(v) => use_it(v), Err(_e) => () }\nif let Err(_) = save(x) {\n// it is only a hint\n}"),
			[]string{"errors 2 The error is caught and forgotten", "errors 5 The error is caught and forgotten", "errors 7 The error is caught and forgotten"}},
		{"as if all went well", "a.rs", fn("match load(x) {\nOk(v) => v,\nErr(_) => return Ok(Vec::new()),\n}\nmatch load(x) { Ok(v) => v, Err(e) => { log(e); return Ok(()) } }\nmatch load(x) { Ok(v) => Some(v), Err(_) => None }"), []string{"errors 4 The error is lost: the caller gets Ok(Vec::new())"}},
		{"skipped step", "a.rs", fn("for a in x { let v = match load(a) { Ok(v) => v,\nErr(_) => continue };\n}"), []string{"errors 3 A failed step is skipped"}},
		{"no harm", "a.rs", fn("if let Err(_) = tx.send(1) {}\nif let Err(_) = fs::remove_file(p) {}\nmatch s.parse::<i32>() { Ok(v) => v, Err(_) => return Ok(0) };\nif let Err(Error::Missing) = save(x) {}"), nil},
		{"result thrown away", "a.rs", async("let _ = tx.commit().await;\nfile.write_all(b).ok();\nlet _ = db.insert(x).await;\nlet _ = map.insert(1, 2);\nlet _ = tx.send(1);\nlet a = tx.commit().await;"),
			[]string{"errors 2 Nobody learns when commit() fails", "errors 3 Nobody learns when write_all() fails", "errors 4 Nobody learns when insert() fails"}},
		{"last words", "a.rs", fn("let _ = stdout.write_all(b);\nio::stderr().write_all(b).ok();"), nil},
		{"keys of tests", "src/test_keys.rs", "const API_KEY: &str = \"k3y0123456789\";\n", nil},
		{"error becomes a value", "a.rs", async("let a = sqlx::query(q).fetch_all(&db).await.unwrap_or_default();\nlet b = cache.get(k).await.unwrap_or_default();"), []string{"errors 2 When fetch_all() fails, this goes on with an empty value"}},
		{"lost cause", "a.rs", fn("load(x).map_err(|_| anyhow!(\"not loaded\"))?;\nload(x).map_err(|e| anyhow!(\"not loaded: {e}\"))?;\nload(x).map_err(|_| StatusCode::NOT_FOUND)?;\ns.parse::<i32>().map_err(|_| anyhow!(\"no number\"))?;"), []string{"errors 2 The new error does not say what caused it"}},
		{"panic instead of an error", "a.rs", async("let a = client.get(u).send().await.unwrap();\nlet b = std::fs::read_to_string(p).unwrap();\nm.lock().unwrap().go();\nlet d = \"1\".parse::<i32>().unwrap();\nlet e = task.await.unwrap();\nlet g = File::open(p).expect(\"it was made above\");"),
			[]string{"errors 2 This panics when send() fails", "errors 3 This panics when read_to_string() fails"}},
		{"panic is the only way", "a.rs", "fn main() -> Result<(), E> { File::open(p).unwrap(); }\nfn g() -> i32 { File::open(p).unwrap(); 1 }\n", nil},
		{"left over", "a.rs", fn("dbg!(x);\ntodo!()"), []string{"unused 2 dbg!() is left over", "errors 3 This is not written yet"}},
		{"lost task", "a.rs", fn("tokio::spawn(async move {\nsave(x).await?;\nOk::<(), Error>(())\n});\ntokio::spawn(async move { if let Err(e) = save(x).await { log(e) } });\nlet h = tokio::spawn(async move { save(x).await?; Ok(()) });"), []string{"errors 2 What goes wrong in this task is lost"}},
		{"blocking", "a.rs", "use std::thread;\n" + async("thread::sleep(d);\nstd::thread::sleep(d);\ntokio::time::sleep(d).await;\nspawn_blocking(move || thread::sleep(d)).await;\nreqwest::blocking::get(u)?;"),
			[]string{"concurrency 3 thread::sleep keeps", "concurrency 4 std::thread::sleep keeps", "concurrency 7 reqwest::blocking::get keeps"}},
		{"blocking in a thread", "a.rs", fn("std::thread::sleep(d);"), nil},
		{"lock over await", "a.rs", async("let g = m.lock().unwrap();\nsend(*g).await;"), []string{"concurrency 2 g keeps the lock"}},
		{"lock given back", "a.rs", async("let g = m.lock().unwrap();\ndrop(g);\nsend(1).await;\nlet n = m.lock().unwrap().len();\nsend(n).await;\nlet h = m.lock().await;\nsend(*h).await;\n{ let i = m.lock().unwrap(); }\nsend(2).await;"), nil},
		{"shared", "a.rs", "static mut COUNT: u32 = 0;\nstatic OK: u32 = 0;\nunsafe impl Send for A {}\n// SAFETY: it has no pointers\nunsafe impl Sync for B {}\nunsafe impl Sync for A {}\nextern \"C\" { static mut environ: *const u8; }\n", []string{"concurrency 1 Every thread may change COUNT", "concurrency 3 Nothing says why"}},
		{"unsafe", "a.rs", fn("unsafe { *p };\n// SAFETY: p is not null\nlet a = unsafe { *p };"), []string{"errors 2 Nothing says why this unsafe code"}},
		{"unsafe as a habit", "a.rs", fn(strings.Repeat("unsafe { *p };\n", 5)), nil},
		{"silenced", "a.rs", "#[allow(unused_must_use)]\nfn a() {}\n#[allow(unused_must_use, reason = \"x\")]\nfn b() {}\n#[allow(dead_code)]\nfn c() {}\n", []string{"errors 1 #[allow(unused_must_use)] keeps"}},
		{"file with an old end", "a.rs", fn("let f = OpenOptions::new().write(true).create(true).open(p)?;\nlet g = OpenOptions::new().write(true).create(true).truncate(true).open(p)?;"), []string{"errors 2 If the file is there already"}},
		{"no time limit", "a.rs", "use reqwest::Client;\nfn a() { Client::new(); redis::Client::new(); }\n", []string{"resources 2 This has no time limit"}},
		{"time limit", "a.rs", "use reqwest::Client;\nfn a() { Client::new().get(u).timeout(d); }\n", nil},
		{"conditions", "a.rs", fn("if true { a(); }\nif a { b(); } else if c { d(); } else if a {\ne();\n}\nreturn Ok(1);\nb();"), []string{"unused 2 This condition is always true", "unused 3 This condition was asked already", "unused 7 This code never runs"}},
		{"hardcoded", "a.rs", "const API_KEY: &str = \"k3y0123456789\";\nfn a() {\nclient.get(\"https://api.shop.io/x\");\nlet c = Config { password: \"hunter2hunter2\".to_string() };\nenv::var(\"JWT_SECRET\").unwrap_or_else(|_| \"abc123def456\".into());\n}\n",
			[]string{"hardcode 1 The value of API_KEY", "hardcode 3 The address of api.shop.io", "hardcode 4 The value of password", "hardcode 5 The value of JWT_SECRET"}},
		{"code of tests", "a.rs", tests("fn help() -> Result<(), E> { File::open(p).unwrap(); let _ = tx.commit().await; client.get(\"https://api.shop.io/x\"); }"), nil},
		{"tests", "a.rs", tests("#[test]\nfn nothing() { save(1); }\n#[test]\nfn some() { assert_eq!(save(1), 2); }\n#[test]\nfn fails() { save(1).unwrap(); }\n#[test]\n#[ignore]\nfn left_out() { assert!(a()); }\n#[test]\n#[ignore = \"slow\"]\nfn told() { assert!(a()); }\n#[test]\n#[should_panic]\nfn any() { save(1); }\n#[test]\n#[should_panic(expected = \"x\")]\nfn one() { save(1); }\n#[test]\nfn asks() {\nmatches!(save(1), Ok(_));\n}\n#[test]\nfn does_not_panic() { save(1); }"),
			[]string{"tests 4 tests.nothing checks nothing", "tests 10 tests.left_out is always skipped", "tests 16 Any panic passes", "tests 23 matches!() alone checks nothing"}},
		{"generated", "a.rs", "// @generated by prost\n" + fn("dbg!(x);"), nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			g, _ := For(tt.file)
			found, err := g.Findings(tt.file, []byte(tt.src))
			if err != nil {
				t.Fatal(err)
			}
			checkFindings(t, found, tt.want)
		})
	}
}

func TestProtectionOfRust(t *testing.T) {
	// The code begins at line 3.
	in := func(body string) string {
		return "impl Orders {\n  async fn save(&self, o: Order) -> Result<(), Error> {\n" + body + "\n    self.store.put(o)\n  }\n}"
	}
	lostCases(t, []struct{ name, file, src, want string }{
		{"check", "a.rs", in("{{    if o.qty <= 0 { return Err(Error::Qty); }}}"), "3 Orders.save does not check o.qty <= 0 any more"},
		{"check with a macro", "a.rs", in("{{    ensure!(o.qty > 0, \"qty\");}}"), "3 Orders.save does not check o.qty > 0 any more"},
		{"check that bails", "a.rs", in("{{    if o.old() { bail!(\"old\"); }}}"), "3 Orders.save does not check o.old() any more"},
		{"check with an answer", "a.rs", in("{{    if o.qty > 5 { return StatusCode::BAD_REQUEST.into_response(); }}}"), "3 Orders.save does not check o.qty > 5 any more"},
		{"let else", "a.rs", in("{{    let Some(id) = o.id else { return Err(Error::Id); };}}"), "3 Orders.save does not check let Some(id) = o.id any more"},
		{"let else in another way", "a.rs", in("{{    let Some(id) = o.id else { return Err(Error::Id); };}}<<    let id = o.id.ok_or(Error::Id)?;>>"), ""},
		{"nothing found", "a.rs", in("    let c = find(o.customer){{.ok_or(Error::Missing)?}};"), "3 Orders.save does not check find(o.customer).ok_or() any more"},
		{"early return is no check", "a.rs", in("{{    if o.saved { return Ok(()); }}}"), ""},
		{"handed on", "a.rs", in("{{    if let Err(e) = send(o).await { return Err(e.into()); }}}<<    send(o).await?;>>"), ""},
		{"macro instead", "a.rs", in("{{    if o.qty <= 0 { bail!(\"qty\"); }}}<<    ensure!(o.qty > 0);>>"), ""},
		{"long chain", "a.rs", in("    let c = o\n      .customer()\n      {{.ok_or(Error::Missing)?}};"), "5 Orders.save does not check o.customer().ok_or() any more"},
		{"call", "a.rs", in("{{    self.access.check_access(&o)?;}}"), "3 Orders.save does not call self.access.check_access any more"},
		{"checked sum", "a.rs", in("    let n = {{o.qty.checked_mul(o.price)}}<<o.qty * o.price>>;"), "3 Orders.save does not call o.qty.checked_mul any more"},
		{"attribute", "a.rs", "{{#[has_role(\"admin\")]\n}}async fn drop_all() { store.clear(); }", "1 drop_all does not have #[has_role] any more"},
		{"rule of a field", "a.rs", "struct Order {\n{{  #[validate(email)]\n}}  email: String,\n}", "2 Order.email does not have #[validate] any more"},
		{"hidden field", "a.rs", "struct User {\n{{  #[serde(skip_serializing)]\n}}  password: String,\n}", "2 User.password does not have #[serde(skip_serializing)] any more"},
		{"extractor", "a.rs", "async fn list({{user: AuthUser, }}db: State<Db>) -> Json<Order> {\n  db.all()\n}", "1 list does not take AuthUser any more"},
		{"layer", "a.rs", "fn app() -> Router {\n  Router::new().route(\"/x\", get(x)){{.layer(middleware::from_fn(require_auth))}}\n}", "2 app does not call layer(middleware::from_fn(require_auth)) any more"},
		{"transaction", "a.rs", in("    {{let mut tx = self.db.begin().await?;}}<<let tx = &self.db;>>"), "3 Orders.save does not run in a transaction any more"},
		{"lock", "a.rs", in("{{    let g = self.gate.lock().await;}}"), "3 Orders.save does not hold a lock on self.gate any more"},
		{"handled error", "a.rs", in("    {{if let Err(e) = send(&o).await { warn!(\"{e}\"); }}}<<send(&o).await?;>>"), "3 Orders.save does not handle errors itself any more"},
		{"handled in another way", "a.rs", in("    {{if let Err(e) = send(&o).await { warn!(\"{e}\"); }}}<<send(&o).await.unwrap_or_else(|e| warn!(\"{e}\"));>>"), ""},
		{"time limit", "a.rs", in("    {{timeout(LIMIT, send(&o)).await??}}<<send(&o).await?>>;"), "3 Orders.save has no time limit any more: timeout is gone"},
		{"status", "a.rs", in("    let r = client.get(u).send().await?{{.error_for_status()?}};"), "3 Orders.save does not call error_for_status any more"},
		{"same name for two traits", "a.rs", "<<impl From<A> for O { fn from(a: A) -> O { O(a.0) } }\n>>impl From<B> for O { fn from(b: B) -> O { assert!(b.0 > 0); O(b.0) } }", ""},
		{"weaker test", "a.rs", "#[cfg(test)]\nmod tests {\n#[test]\nfn a() {\n  assert!(f(1));\n{{  assert_eq!(f(2), 3);\n}}}\n}", "6 tests.a checks less than before: 1 of 2 checks is gone"},
		{"snapshot instead", "a.rs", "#[cfg(test)]\nmod tests {\n#[test]\nfn a() {\n{{  assert!(f(1));\n  assert_eq!(f(2), 3);\n}}<<  insta::assert_snapshot!(f(1));\n>>}\n}", ""},
		{"lost test", "a.rs", "#[cfg(test)]\nmod tests {\n#[test]\nfn a() { assert!(f(1)); }\n{{#[test]\nfn b() { assert!(g(1)); }\n}}}", "5 tests.b is gone, and no new test has come for it"},
	})
}

func TestPromisesOfRust(t *testing.T) {
	for src, want := range map[string]string{
		"pub fn f(&self, a: &'a str, mut b: std::path::PathBuf, _c: impl Into<String>) -> Result<Vec<Order>, Error> {}": "param a &str | &String|param b PathBuf|param c impl Into<String> | String | &str|result Result<Vec<Order>>",
		"async fn f() -> i32 { 1 }":                                         "async|result i32",
		"fn f() -> impl Future<Output = i32> + Send { g() }":                "async|result i32",
		"fn f<T: Send>(a: T) { if a > 1 { panic!(\"x\"); } }":               "param a ?|result void|stop panic",
		"fn f() { g(|| panic!()); unimplemented!() }":                       "result void",
		"fn f() { assert!(ok()); debug_assert!(x); std::process::exit(1) }": "result void|stop end the program|stop panic",
	} {
		if got := promised(t, "a.rs", src); got != want {
			t.Errorf("%s\ngot  %s\nwant %s", src, got, want)
		}
	}
}

func TestOutsideOfRust(t *testing.T) {
	g, _ := For("a.rs")
	for text, want := range map[string]bool{
		"pub fn save() {}": false, "/// It saves.\n#[inline]\n#[must_use]\nfn save() {}": false, "#[derive(Debug, Clone)]\npub struct Order;": false,
		"#[no_mangle]\npub extern \"C\" fn save() {}": true, "#[get(\"/x\")]\nasync fn save() {}": true, "pub extern \"C\" fn save() {}": true,
		"#[allow(dead_code)]\nfn save() {}": true, "#[tracing::instrument(skip(a))]\nfn save() {}": false, "#[macro_export]\nmacro_rules! save { () => {} }": true,
	} {
		if got := g.Outside("src/a.rs", "save", text); got != want {
			t.Errorf("%q: %v", text, got)
		}
	}
	if !g.Outside("src/main.rs", "main", "fn main() {}") || !g.Outside("examples/a.rs", "save", "fn save() {}") {
		t.Error("the program and examples are run from outside")
	}
	if g.Inner("fn fmt(&self) {}", "") || !g.Inner("pub(crate) fn save(&self) {}", "") {
		t.Error("only a method that says pub is certainly none of a trait")
	}
	if !g.Exports("/// x\npub async fn a() {}") || g.Exports("pub(crate) fn a() {}") {
		t.Error("pub is for other crates, pub(crate) is not")
	}
}

func checkFindings(t *testing.T, found []Finding, want []string) {
	t.Helper()
	found = slices.DeleteFunc(found, func(f Finding) bool { return f.Kind == "floating" })
	slices.SortStableFunc(found, func(a, b Finding) int { return a.Line - b.Line })
	var got []string
	for _, f := range found {
		got = append(got, fmt.Sprintf("%s %d %s", f.Kind, f.Line, f.Text))
	}
	if !slices.EqualFunc(got, want, strings.HasPrefix) {
		t.Errorf("got  %s\nwant %s", strings.Join(got, "\n     "), strings.Join(want, "\n     "))
	}
}
