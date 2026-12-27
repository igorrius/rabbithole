package syntax

import (
	"slices"
	"strings"
	"testing"
)

// lostCases compares both versions of a source: {{…}} is in the old one only, <<…>> in the new.
func lostCases(t *testing.T, cases []struct{ name, file, src, want string }) {
	t.Helper()
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			old := onlyNew.ReplaceAllString(phpOld.ReplaceAllString(tt.src, "$1"), "")
			now := phpOld.ReplaceAllString(onlyNew.ReplaceAllString(tt.src, "$1"), "")
			if got := lostIn(t, tt.file, old+"\n", now+"\n"); got != tt.want {
				t.Errorf("got  %q\nwant %q", got, tt.want)
			}
		})
	}
}

func TestProtectionOfJava(t *testing.T) {
	// The code begins at line 3.
	in := func(body string) string {
		return "class Orders {\n  void save(Order o) {\n" + body + "\n    store.put(o);\n  }\n}"
	}
	lostCases(t, []struct{ name, file, src, want string }{
		{"check", "Orders.java", in("{{    if (o.qty() <= 0) {\n      throw new IllegalArgumentException(\"qty\");\n    }}}"), "3 Orders.save does not check o.qty() <= 0 any more"},
		{"check with an answer", "Orders.java", in("{{    if (o.qty() > 5) return ResponseEntity.badRequest().build();}}"), "3 Orders.save does not check o.qty() > 5 any more"},
		{"check of nothing", "Orders.java", in("{{    if (o == null) return;}}"), "3 Orders.save does not check o == null any more"},
		{"check in else", "Orders.java", in("    if (a) { f(); }{{ else if (o.old()) { throw new Old(); }}}"), "3 Orders.save does not check o.old() any more"},
		{"early return is no check", "Orders.java", in("{{    if (o.saved()) return o;}}"), ""},
		{"another way to check", "Orders.java", in("{{    if (o.locked()) throw new E();}}<<    if (o.locked() || o.old()) throw new E();>>"), ""},
		{"nothing found", "Orders.java", in("    var c = customers.findById(o.customer()){{.orElseThrow()}}<<.orElse(null)>>;"), "3 Orders.save does not check customers.findById().orElseThrow() any more"},
		{"nothing found in another way", "Orders.java", in("    var c = customers.findById(o.customer()){{.orElseThrow()}}<<.orElse(null);\n    if (c == null) throw new E()>>;"), ""},
		{"call", "Orders.java", in("{{    access.checkAccess(o);}}"), "3 Orders.save does not call access.checkAccess any more"},
		{"call has moved", "Orders.java", in("{{    access.checkAccess(o);}}<<    rights.checkAccess(o);>>"), ""},
		{"condition that only calls", "Orders.java", in("{{    if (!user.hasRole(\"x\")) throw new Denied();}}"), "3 Orders.save does not call user.hasRole any more"},
		{"annotation of a method", "Orders.java", "class Orders {\n{{  @PreAuthorize(\"hasRole('X')\")\n}}  void save(Order o) { store.put(o); }\n}", "2 Orders.save does not have @PreAuthorize any more"},
		{"annotation of a class", "Orders.java", "{{@RolesAllowed(\"X\")\n}}class Orders {\n  void save(Order o) { store.put(o); }\n}", "1 Orders does not have @RolesAllowed any more"},
		{"annotation of a parameter", "Orders.java", "class Orders {\n  void save({{@Valid }}@RequestBody Order o) { store.put(o); }\n}", "2 Orders.save does not have @Valid any more"},
		{"annotation of a field", "Order.java", "import jakarta.validation.constraints.*;\nclass Order {\n  @NotNull String id;\n{{  @NotBlank\n}}  String email;\n}", "4 Order.email does not have @NotBlank any more"},
		{"annotation of a component", "Order.java", "import jakarta.validation.constraints.*;\nrecord Order({{@NotBlank }}String email, @NotBlank String name) {}", "2 Order.email does not have @NotBlank any more"},
		{"annotation for tools", "Order.java", "import org.jetbrains.annotations.NotNull;\nclass Order {\n{{  @NotNull\n}}  String email;\n}", ""},
		{"rules of the web", "Security.java", "class Security {\n  void chain(HttpSecurity http) {\n    http.authorizeHttpRequests(a -> a.anyRequest().{{authenticated}}<<permitAll>>());\n  }\n}", "3 Security.chain does not call authenticated any more"},
		{"transaction", "Orders.java", "class Orders {\n{{  @Transactional\n}}  void save(Order o) { store.put(o); }\n}", "2 Orders.save does not run in @Transactional any more"},
		{"transaction for the class", "Orders.java", "<<@Transactional\n>>class Orders {\n{{  @Transactional\n}}  void save(Order o) { store.put(o); }\n}", ""},
		{"synchronized", "Orders.java", in("    {{synchronized (this)}} { n++; }"), "3 Orders.save does not hold a lock on this any more"},
		{"synchronized method", "Orders.java", "class Orders {\n  {{synchronized }}void add() { n++; }\n}", "2 Orders.add does not hold a lock on this any more"},
		{"lock in another way", "Orders.java", "class Orders {\n  {{synchronized }}void add() { <<lock.lock(); try { >>n++;<< } finally { lock.unlock(); }>> }\n}", ""},
		{"finally", "Orders.java", in("    var c = connect();\n    {{try { copy(c); } finally { c.close(); }}}<<copy(c);>>"), "4 Orders.save does not call c.close() at the end any more"},
		{"time in finally", "Orders.java", in("    {{try { copy(c); } finally { log.debug(clock.millis()); }}}<<copy(c); log.info(clock);>>"), ""},
		{"try instead of finally", "Orders.java", in("    {{var c = connect();\n    try { copy(c); } finally { c.close(); }}}<<try (var c = connect()) { copy(c); }>>"), ""},
		{"catch", "Orders.java", in("    {{try { load(); } catch (IOException e) { log.warn(e); }}}<<load();>>"), "3 Orders.save does not catch errors any more"},
		{"catch that only throws", "Orders.java", in("    {{try { load(); } catch (IOException e) { throw new E(e); }}}<<load();>>"), ""},
		{"time limit", "Orders.java", in("    var r = HttpRequest.newBuilder(u){{.timeout(LIMIT)}}.build();"), "3 Orders.save has no time limit any more: timeout is gone"},
		{"overload before it", "Orders.java", "class Orders {\n<<  void save(int id) { store.put(id); }\n>>  void save(Order o) {\n    check(o);\n    store.put(o);\n  }\n}", ""},
		{"check in an overload", "Orders.java", "class Orders {\n<<  void save(int id) { store.put(id); }\n>>  void save(Order o) {\n{{    check(o);\n}}    store.put(o);\n  }\n}", "4 Orders.save does not call check any more"},
		{"generated", "Orders.java", "// Generated by the protocol buffer compiler.  DO NOT EDIT!\n" + in("{{    if (o == null) return;}}"), ""},
		{"weaker test", "src/test/java/ATest.java", "class ATest {\n  @Test void a() {\n    assertThat(f(1)).isTrue();\n{{    assertThat(f(2)).isTrue();\n}}  }\n}", "4 ATest.a checks less than before: 1 of 2 checks is gone"},
		{"test with parameters", "src/test/java/ATest.java", "class ATest {\n  @{{Test}}<<ParameterizedTest>> void a() {\n    assertTrue(f(1));\n{{    assertTrue(f(2));\n}}  }\n}", ""},
		{"lost test", "src/test/java/ATest.java", "class ATest {\n  @Test void a() { assertTrue(f(1)); }\n{{  @Test void b() { assertTrue(g(1)); }\n}}}", "3 ATest.b is gone, and no new test has come for it"},
	})
}

// promised are the facts callers of the first function in a file rely on.
func promised(t *testing.T, file, src string) string {
	t.Helper()
	g, _ := For(file)
	f, err := g.Read(file, file, []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, d := range f.Decls {
		if d.Sym.Kind == "type" {
			continue
		}
		for _, f := range d.Facts {
			if slices.Contains([]string{"param", "result", "nil", "stop", "keyword", "async"}, f.Kind) {
				got = append(got, strings.TrimSpace(f.Kind+" "+f.Text))
			}
		}
		break
	}
	slices.Sort(got)
	return strings.Join(got, "|")
}

func TestPromisesOfJava(t *testing.T) {
	for src, want := range map[string]string{
		`int f(final String a, List<Order> b, int... c) { return 1; }`:                   `param a String|param b List<Order> | ArrayList<Order> | LinkedList<Order>|param c? int | short | byte | char|result int | short | byte | char`,
		`void f(java.util.Map<K, V> a) { }`:                                              `param a Map<K,V> | HashMap<K,V> | LinkedHashMap<K,V> | TreeMap<K,V> | ConcurrentHashMap<K,V> | EnumMap<K,V> | SortedMap<K,V> | NavigableMap<K,V>|result void`,
		`@Nullable Order f() { return x; }`:                                              `nil null|result Order`,
		`Order f() { if (a) return null; return x; }`:                                    `nil null|result Order`,
		`Order f() { throw new E(); }`:                                                   `result Order|stop throw an error`,
		`Order f() { try { throw new E(); } catch (E e) { throw new F(e); } }`:           `result Order`,
		`Order f() { run(() -> { throw new E(); }); return g(() -> { return null; }); }`: `result Order`,
		`void f() { System.exit(1); }`:                                                   `result void|stop end the program`,
		`Mono<Order> f() { return x; }`:                                                  `async|result Order`,
		`A(int a) { }`:                                                                   `param a int | short | byte | char|result ?`,
	} {
		if got := promised(t, "A.java", "class A {\n"+src+"\n}\n"); got != want {
			t.Errorf("%s\ngot  %s\nwant %s", src, got, want)
		}
	}
}

func TestOutsideOfJava(t *testing.T) {
	g, _ := For("A.java")
	for _, tt := range []struct {
		name, text string
		want       bool
	}{
		{"Money", "public final class Money { }", false},
		{"Money", "/** @see X */\n@Data\n@Builder(toBuilder = true)\npublic class Money<T extends X> implements Serializable, Comparable<Money> { }", false},
		{"Money", "@Service\nclass Money { }", true},
		{"Money", "class Money extends Base { }", true},
		{"Money", "class Money implements Runnable { }", true},
		{"Bad", "class Bad extends ShopException { }", false},
		{"Money", "record Money(@NotNull int a) { }", false},
		{"Money", "interface Money { }", false},
		{"Money", "interface Money extends JpaRepository<A, B> { }", true},
		{"A.f", "private void f() { }", false},
		{"A.f", "@PostConstruct private void f() { }", true},
		{"A.readObject", "private void readObject(ObjectInputStream in) { }", true},
		{"package-info", "class package-info { }", false},
	} {
		if got := g.Outside("src/main/java/A.java", tt.name, tt.text); got != tt.want {
			t.Errorf("%s: %v", tt.text, got)
		}
	}
	for text, want := range map[string]bool{"private static void f() { }": true, "/** private */ void f() { }": false, "public void f() { private(); }": false, "@SuppressWarnings(\"x\")\n  private void f() { }": true} {
		if got := g.Inner(text, "class A { }"); got != want {
			t.Errorf("%s: %v", text, got)
		}
	}
}
