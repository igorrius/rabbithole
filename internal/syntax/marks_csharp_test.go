package syntax

import (
	"slices"
	"strings"
	"testing"
)

func TestMarksOfCSharp(t *testing.T) {
	// Code of a method starts at line 3, that of a class at line 2.
	method := func(code string) string { return "class A {\n  int F(Order o) {\n" + code + "\n  }\n}\n" }
	async := func(code string) string {
		return "class A {\n  async Task<int> F(Order o) {\n" + code + "\n  }\n}\n"
	}
	class := func(code string) string { return "class A {\n" + code + "\n}\n" }
	const xunit = "using Xunit;\nusing FluentAssertions;\nusing NSubstitute;\n"
	for _, tt := range []struct {
		name, file, src string
		want            []string
	}{
		{"forgotten error", "A.cs", method("try { Save(); } catch (IOException) { }\ntry { Save(); } catch { }\ntry { Save(); } catch (IOException) {\n // it is only a hint\n}\ntry { Save(); } catch (IOException ex) when (ex.HResult == 1) { }"),
			[]string{"errors 3 The error is caught and forgotten", "errors 4 The error is caught and forgotten"}},
		{"empty result", "A.cs", method("try { return Load(); } catch (IOException e) {\nreturn null;\n}\ntry { return Load(); } catch { return new List<int>(); }\ntry { return Load(); } catch { return default; }\ntry { return Load(); } catch { return Array.Empty<int>(); }\ntry { return Load(); } catch { return []; }"),
			[]string{"errors 4 The error is lost: the caller gets null", "errors 6 The error is lost: the caller gets new List<int>()", "errors 7 The error is lost: the caller gets default", "errors 8 The error is lost: the caller gets Array.Empty<int>()", "errors 9 The error is lost: the caller gets []"}},
		{"missing value", "A.cs", method("try { return int.Parse(s); } catch (FormatException) { return 0; }\ntry { stream.Close(); } catch (IOException) { }\ntry { await Send(); } catch (OperationCanceledException) { }"), nil},
		{"error that is told", "A.cs", method("try { Save(); } catch (Exception e) { log.LogError(e, \"x\"); return null; }\ntry { Save(); } catch (Exception e) { throw new Broken(\"x\", e); }\ntry { Save(); } catch { undo(); throw; }"), nil},
		{"lost cause", "A.cs", method("try { Save(); } catch (Exception e) {\nthrow new Broken(\"not saved\");\n}"), []string{"errors 4 The new error does not say what caused it"}},
		{"lost trace", "A.cs", method("try { Save(); } catch (Exception e) {\nlog(e);\nthrow e;\n}"), []string{"errors 5 throw e forgets where the error comes from"}},
		{"nobody can wait", "A.cs", class("async void Save() { await F(); }\nasync void OnClick(object sender, EventArgs e) { await F(); }\nprotected override async void OnStart() { await F(); }\nasync Task Good() { await F(); }\npublic async void Button_Click() { await F(); }"), []string{"errors 2 Nobody can wait for Save"}},
		{"async in ForEach", "A.cs", method("list.ForEach(async x => await Send(x));\nParallel.ForEach(list, async x => await Send(x));\nawait Parallel.ForEachAsync(list, async (x, t) => await Send(x));\nlist.ForEach(x => Send(x));"), []string{"concurrency 3 ForEach does not wait", "concurrency 4 ForEach does not wait"}},
		{"task of a task", "A.cs", method("Task.Factory.StartNew(async () => await Send(o));\nTask.Factory.StartNew(async () => await Send(o)).Unwrap();\nTask.Run(async () => await Send(o));"), []string{"concurrency 3 StartNew gives a task of a task"}},
		{"blocking", "A.cs", async("var a = LoadAsync(o).Result;\nSaveAsync(o).Wait();\nLoadAsync(o).GetAwaiter().GetResult();\nThread.Sleep(5);\nvar b = found.Result;\nvar f = () => Thread.Sleep(5);"),
			[]string{"concurrency 3 .Result keeps a thread waiting", "concurrency 4 .Wait() keeps a thread waiting", "concurrency 5 .GetResult() keeps a thread waiting", "concurrency 6 Thread.Sleep() keeps a thread waiting"}},
		{"blocking where nothing is async", "A.cs", method("return LoadAsync(o).Result;"), nil},
		{"a client each time", "A.cs", method("using var c = new HttpClient();\nusing (var d = new HttpClient()) { }\nshared = new HttpClient();"), []string{"resources 3 A new HttpClient each time", "resources 4 A new HttpClient each time"}},
		{"open file", "A.cs", method("var f = File.OpenRead(p);\nreturn f.ReadByte();"), []string{"resources 3 f is never closed: using"}},
		{"closed or handed on", "A.cs", method("using var a = File.OpenRead(p);\nusing (var b = File.OpenRead(p)) { }\nvar c = File.OpenRead(p); c.Dispose();\nvar d = File.OpenRead(p); Use(d);\nawait using var e = new FileStream(p, m);\nvar f = File.OpenRead(p); return f;"), nil},
		{"closed by using later", "A.cs", async("var f = File.OpenRead(p);\nawait using (f.ConfigureAwait(false)) { f.ReadByte(); }"), nil},
		{"code for some systems", "A.cs", method("return a\n#if !WINDOWS\n.B()\n#endif\n.C();"), nil},
		{"lock without finally", "A.cs", async("await gate.WaitAsync(token);\nSave();\ngate.Release();"), []string{"resources 3 If something fails before gate.Release()"}},
		{"lock with finally", "A.cs", async("await gate.WaitAsync();\ntry { Save(); } finally { gate.Release(); }\ntask.Wait();"), nil},
		{"shared random", "A.cs", class("static readonly Random Dice = new Random();\nreadonly Random own = new Random();"), []string{"concurrency 2 All threads share this Random"}},
		{"left over", "A.cs", method("Debugger.Break();"), []string{"unused 3 Debugger.Break() stops the program"}},
		{"always the same", "A.cs", method("if (true) { Save(); }\nif (a == 1) { Save(); } else if (a == 1) { Load(); }\nreturn 1;\nSave();"), []string{"unused 3 This condition is always true", "unused 4 This condition was asked already", "unused 6 This code never runs"}},
		{"local function after return", "A.cs", method("return G();\nint G() => 1;"), nil},
		{"secrets and addresses", "A.cs", class("const string ApiKey = \"k3jh45kj3h45kj\";\nstring F() => config[\"DB_PASSWORD\"] ?? \"h4x0rh4x0r\";\nstring G() => Environment.GetEnvironmentVariable(\"API_SECRET\") ?? \"h4x0rh4x0r\";\nUri u = new Uri(\"https://api.shop.io/v1\");\npublic string Password { get; set; } = \"h4x0rh4x0r\";"),
			[]string{"hardcode 2 The value of ApiKey looks like a secret", "hardcode 3 The value of DB_PASSWORD looks like a secret", "hardcode 4 The value of API_SECRET looks like a secret", "hardcode 5 The address of api.shop.io", "hardcode 6 The value of Password looks like a secret"}},
		{"tests", "tests/ATests.cs", xunit + "class ATests {\n[Fact] public void Saves() { Save(); }\n[Fact] public void Adds() { Assert.Equal(2, Add(1)); }\n[Fact] public void Holds() { Assert.True(true); }\n[Fact] public void DoesNotThrow() { Save(); }\n[Fact(Skip = \"slow\")] public void Slow() { Assert.Equal(1, 1); }\n[Test, Ignore] public void Old() { Assert.Equal(1, 1); }\n[Fact] public void Is() { x.Should().Be(1); }\n}\n",
			[]string{"tests 10 Old is always skipped", "tests 5 Saves checks nothing", "tests 7 Holds checks nothing"}},
		{"checks that check nothing", "tests/ATests.cs", xunit + "class ATests {\n[Fact] public void A() {\nx.Should();\nx.Should().Be(1);\nmock.Received();\nmock.Received().Save();\nAssert.ThrowsAsync<Broken>(() => SaveAsync());\nAssert.ThrowsAny<Exception>(() => Save());\nAssert.Throws<Broken>(() => Save());\n}\n[Fact] public async Task B() { await Assert.ThrowsAsync<Broken>(() => SaveAsync()); }\n}\n",
			[]string{"tests 10 Nothing waits for this check", "tests 11 Any mistake passes this check", "tests 6 x.Should() alone checks nothing", "tests 8 mock.Received() alone checks nothing"}},
		{"habit", "tests/ATests.cs", xunit + "class ATests {\n[Fact] public void A() {\n" + strings.Repeat("Assert.ThrowsAny<Exception>(() => Save());\n", 5) + "}\n}\n", nil},
		{"made by a program", "A.cs", "// <auto-generated/>\n" + method("try { Save(); } catch { }"), nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := marksOf(t, tt.file, tt.src)
			slices.Sort(got)
			if !slices.EqualFunc(got, tt.want, strings.HasPrefix) {
				t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}
		})
	}
}

func TestProtectionOfCSharp(t *testing.T) {
	// The code begins at line 3.
	in := func(body string) string {
		return "class Orders {\n  void Save(Order o) {\n" + body + "\n    store.Put(o);\n  }\n}"
	}
	lostCases(t, []struct{ name, file, src, want string }{
		{"check", "Orders.cs", in("{{    if (o.Qty <= 0) throw new ArgumentException(\"qty\");}}"), "3 Orders.Save does not check o.Qty <= 0 any more"},
		{"check with an answer", "Orders.cs", in("{{    if (o.Qty > 5) return BadRequest();}}"), "3 Orders.Save does not check o.Qty > 5 any more"},
		{"check of nothing", "Orders.cs", in("{{    if (o is null) return;}}"), "3 Orders.Save does not check o is null any more"},
		{"check of the model", "Orders.cs", in("{{    if (!ModelState.IsValid) return View(o);}}"), "3 Orders.Save does not check ModelState.IsValid any more"},
		{"early return is no check", "Orders.cs", in("{{    if (o.Saved) return o;}}"), ""},
		{"throw expression", "Orders.cs", in("    var c = Find(o.Customer){{ ?? throw new Missing()}};"), "3 Orders.Save does not check Find(o.Customer) ?? any more"},
		{"guard", "Orders.cs", in("{{    ArgumentNullException.ThrowIfNull(o);}}"), "3 Orders.Save does not call ArgumentNullException.ThrowIfNull any more"},
		{"guard in another way", "Orders.cs", in("{{    ArgumentNullException.ThrowIfNull(o);}}<<    Guard.Against.Null(o);>>"), ""},
		{"attribute of a method", "Orders.cs", "class Orders {\n{{  [Authorize(Roles = \"x\")]\n}}  void Save(Order o) { store.Put(o); }\n}", "2 Orders.Save does not have [Authorize] any more"},
		{"one attribute of a list", "Orders.cs", "class Orders {\n  [HttpPost{{, ValidateAntiForgeryToken}}]\n  void Save(Order o) { store.Put(o); }\n}", "2 Orders.Save does not have [ValidateAntiForgeryToken] any more"},
		{"attribute of a class", "Orders.cs", "{{[Authorize]\n}}class Orders {\n  void Save(Order o) { store.Put(o); }\n}", "1 Orders does not have [Authorize] any more"},
		{"attribute of a property", "Order.cs", "using System.ComponentModel.DataAnnotations;\nclass Order {\n{{  [Required]\n}}  public string Email { get; set; }\n}", "3 Order.Email does not have [Required] any more"},
		{"attribute of a component", "Order.cs", "using System.ComponentModel.DataAnnotations;\nrecord Order({{[Required] }}string Email, [Required] string Name);", "2 Order.Email does not have [Required] any more"},
		{"pipeline", "Program.cs", "var app = builder.Build();\n{{app.UseAuthorization();\n}}app.Run();", "2 Program.cs does not call app.UseAuthorization any more"},
		{"minimal route", "Program.cs", "app.MapPost(\"/orders\", Save){{.RequireAuthorization()}};", "1 Program.cs does not call RequireAuthorization any more"},
		{"transaction", "Orders.cs", in("{{    using var tx = db.Database.BeginTransaction();}}"), "3 Orders.Save does not run in a transaction any more"},
		{"lock", "Orders.cs", in("    {{lock (gate)}} { n++; }"), "3 Orders.Save does not hold a lock on gate any more"},
		{"lock in another way", "Orders.cs", in("    {{lock (gate) { n++; }}}<<sem.Wait(); try { n++; } finally { sem.Release(); }>>"), ""},
		{"lock and its release", "Orders.cs", in("    {{sem.Wait(); try { n++; } finally { sem.Release(); }}}<<n++; Log(sem);>>"), "3 Orders.Save does not hold a lock on sem any more"},
		{"question that sounds like a demand", "Orders.cs", in("{{    if (RequiresFilter(o)) Filter(o);\n    stop.ThrowIfCancellationRequested();}}"), ""},
		{"using", "Orders.cs", in("    {{var c = Connect();\n    try { Copy(c); } finally { c.Dispose(); }}}<<using var c = Connect();\n    Copy(c);>>"), ""},
		{"finally", "Orders.cs", in("    var c = Connect();\n    {{try { Copy(c); } finally { c.Dispose(); }}}<<Copy(c);>>"), "4 Orders.Save does not call c.Dispose() at the end any more"},
		{"catch", "Orders.cs", in("    {{try { Load(); } catch (IOException e) { log.Warn(e); }}}<<Load();>>"), "3 Orders.Save does not catch errors any more"},
		{"catch that only throws", "Orders.cs", in("    {{try { Load(); } catch { Undo(); throw; }}}<<Load();>>"), ""},
		{"time limit", "Orders.cs", in("    var c = new HttpClient { {{Timeout = Limit, }}BaseAddress = u };"), "3 Orders.Save has no time limit any more: Timeout is gone"},
		{"weaker test", "tests/ATests.cs", "class ATests {\n  [Fact] void A() {\n    F(1).Should().Be(1);\n{{    Assert.Equal(1, F(2));\n}}  }\n}", "4 ATests.A checks less than before: 1 of 2 checks is gone"},
		{"test with parameters", "tests/ATests.cs", "class ATests {\n  [{{Fact}}<<Theory, InlineData(1), InlineData(2)>>] void A() {\n    Assert.True(F(1));\n{{    Assert.True(F(2));\n}}  }\n}", ""},
		{"lost test", "tests/ATests.cs", "class ATests {\n  [Fact] void A() { Assert.True(F(1)); }\n{{  [Fact] void B() { Assert.True(G(1)); }\n}}\n}", "3 ATests.B is gone, and no new test has come for it"},
	})
}

func TestPromisesOfCSharp(t *testing.T) {
	for src, want := range map[string]string{
		`int F(string a, int b = 1, params string[] c) { return 1; }`: `keyword a|keyword b|param a string|param b? int | short | ushort | byte | sbyte | char|param c? string[]|result int | short | ushort | byte | sbyte | char`,
		`Order? F(int? a) { return x; }`:                              `keyword a|nil null|param a int | short | ushort | byte | sbyte | char | null|result Order`,
		`async Task<Order?> F() { return x; }`:                        `async|nil null|result Order`,
		`Task F() { return x; }`:                                      `async|result void`,
		`System.Threading.Tasks.ValueTask<A.Order> F() => x;`:         `async|result Order`,
		`Order F() => throw new E();`:                                 `result Order|stop throw an error`,
		`Order F() { throw new NotImplementedException(); }`:          `result Order`,
		`Order F() { try { G(); } catch { throw; } return null; }`:    `nil null|result Order`,
		`void F(this A a) { Environment.Exit(1); }`:                   `keyword a|param a A|result void|stop end the program`,
	} {
		if got := promised(t, "A.cs", "class A {\n"+src+"\n}\n"); got != want {
			t.Errorf("%s\ngot  %s\nwant %s", src, got, want)
		}
	}
}

func TestGivenOfCSharp(t *testing.T) {
	g, _ := For("A.cs")
	src := []byte("class A {\n  void F() { a.Save(1, to: 2); }\n}\n")
	got, ok := g.Given("A.cs", src, 2, 16)
	if !ok || got.Positional != 1 || !slices.Equal(got.Names, []string{"to"}) || !got.All {
		t.Errorf("%+v %v", got, ok)
	}
}

func TestOutsideOfCSharp(t *testing.T) {
	g, _ := For("A.cs")
	for _, tt := range []struct {
		name, text string
		want       bool
	}{
		{"Money", "public sealed class Money { }", false},
		{"Money", "/// <summary>x</summary>\n[Serializable]\npublic class Money<T> : IEquatable<Money>, IDisposable where T : class { }", false},
		{"Money", "[ApiController, Route(\"x\")]\nclass Money { }", true},
		{"Money", "class Money : Base { }", true},
		{"Money", "class Money(int a) : IJob { }", true},
		{"Money", "record Money(int A) : Base(A);", true},
		{"Money", "record Money(int A);", false},
		{"Bad", "class Bad : ShopException { }", false},
		{"Kind", "enum Kind : byte { A }", false},
		{"Texts", "static class Texts { public static string Cut(this string s) => s; }", true},
		{"Money", "partial class Money { }", true},
		{"Program", "class Program { }", true},
		{"A.F", "private void F() { }", false},
		{"A.Awake", "private void Awake() { }", true},
	} {
		if got := g.Outside("src/A.cs", tt.name, tt.text); got != tt.want {
			t.Errorf("%s: %v", tt.text, got)
		}
	}
}
