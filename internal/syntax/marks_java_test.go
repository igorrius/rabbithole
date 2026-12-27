package syntax

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// marksOf returns the findings of a file as "kind line text", without dropped calls.
func marksOf(t *testing.T, file, src string) []string {
	t.Helper()
	g, _ := For(file)
	found, err := g.Findings(file, []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, f := range found {
		if f.Kind != "floating" {
			out = append(out, fmt.Sprintf("%s %d %s", f.Kind, f.Line, f.Text))
		}
	}
	return out
}

func TestMarksOfJava(t *testing.T) {
	// Code of a method starts at line 3, that of a class at line 2.
	method := func(code string) string {
		return "class A {\n  int f(Order o) throws Exception {\n" + code + "\n  }\n}\n"
	}
	class := func(code string) string { return "class A {\n" + code + "\n}\n" }
	const test = "import org.junit.jupiter.api.Test;\nimport org.assertj.core.api.Assertions;\nimport org.mockito.Mockito;\n"
	for _, tt := range []struct {
		name, file, src string
		want            []string
	}{
		{"forgotten error", "A.java", method("try { save(); } catch (IOException e) { }\ntry { save(); } catch (IOException e) {\n // it is only a hint\n}\ntry { save(); } catch (IOException ignored) { }"), []string{"errors 3 The error is caught and forgotten"}},
		{"empty result", "A.java", method("try { return load(); } catch (IOException e) {\nreturn null;\n}\ntry { return load(); } catch (Exception e) { return List.of(); }\ntry { return load(); } catch (Exception e) { return Optional.empty(); }"),
			[]string{"errors 4 The error is lost: the caller gets null", "errors 6 The error is lost: the caller gets List.of()", "errors 7 The error is lost: the caller gets Optional.empty()"}},
		{"skipped step", "A.java", method("for (var x : xs) {\ntry { send(x); } catch (Exception e) { continue; }\n}"), []string{"errors 4 A failed step is skipped"}},
		{"printed error", "A.java", method("try { save(); } catch (IOException e) {\ne.printStackTrace();\n}"), []string{"errors 4 The error goes to the console only"}},
		{"error that is told", "A.java", method("try { save(); } catch (IOException e) { log.warn(\"x\", e); return null; }\ntry { save(); } catch (IOException e) { return false; }\ntry { save(); } catch (IOException e) { throw new Broken(e); }"), nil},
		{"missing value", "A.java", method("try { return Integer.parseInt(s); } catch (NumberFormatException e) { return null; }\ntry { in.close(); } catch (IOException e) { }\ntry { return Class.forName(s); } catch (Exception e) { return null; }"), nil},
		{"documented", "A.java", class("/** Failures are ignored: the cache is optional. */\nvoid f() {\ntry { warm(); } catch (Exception e) { }\n}"), nil},
		{"lost cause", "A.java", method("try { save(); } catch (IOException e) {\nthrow new Broken(\"not saved\");\n}\ntry { save(); } catch (IOException e) { log.warn(e); throw new Broken(\"x\"); }\ntry { find(); } catch (NoSuchElementException e) { throw new Missing(\"x\"); }"), []string{"errors 4 The new error does not say what caused it"}},
		{"interrupted", "A.java", method("try { Thread.sleep(5); } catch (InterruptedException e) {\nlog.warn(\"x\");\n}\ntry { Thread.sleep(5); } catch (InterruptedException e) { Thread.currentThread().interrupt(); }\ntry { Thread.sleep(5); } catch (InterruptedException e) { return; }\ntry { Thread.sleep(5); } catch (InterruptedException e) { throw new Broken(e); }"), []string{"concurrency 3 The request to stop is forgotten"}},
		{"return in finally", "A.java", method("try { save(); } finally {\nreturn 1;\n}"), []string{"errors 4 This return in finally throws away"}},
		{"lambda in finally", "A.java", method("try { save(); } finally { run(() -> { return 1; }); for (var x : xs) { break; } }"), nil},
		{"lost task", "A.java", method("executor.submit(() -> save(o));\nexecutor.submit(() -> { try { save(o); } catch (Exception e) { log.warn(e); } });\nvar f = executor.submit(() -> save(o));\nform.submit(() -> save(o));"), []string{"errors 3 What goes wrong in this task is lost"}},
		{"private with a proxy", "A.java", "import org.springframework.transaction.annotation.Transactional;\nclass A {\n  @Transactional\n  private void f() { save(); }\n  @Transactional\n  public void g() { save(); }\n}\n", []string{"errors 3 @Transactional does nothing on a private method"}},
		{"lock without finally", "A.java", method("lock.lock();\nsave();\nlock.unlock();"), []string{"resources 3 If something fails before lock.unlock()"}},
		{"lock that only waits", "A.java", method("lock.lock();\nlock.unlock();\nstate.lock(5);\nstate.unlock(5);"), nil},
		{"interruption is kept", "A.java", method("boolean stopped = false;\ntry { Thread.sleep(5); } catch (InterruptedException e) { stopped = true; }"), nil},
		{"lock with finally", "A.java", method("lock.lock();\ntry { save(); } finally { lock.unlock(); }"), nil},
		{"wait without a loop", "A.java", class("synchronized void f() throws Exception {\nif (!ready) {\nwait();\n}\n}\nsynchronized void g() throws Exception { while (!ready) { wait(); } }"), []string{"concurrency 4 wait() can return although nothing has happened"}},
		{"shared format", "A.java", class("static final SimpleDateFormat DAY = new SimpleDateFormat(\"yyyy\");\nfinal SimpleDateFormat own = new SimpleDateFormat(\"yyyy\");\nstatic final DateTimeFormatter GOOD = DateTimeFormatter.ISO_DATE;"), []string{"concurrency 2 All threads share this SimpleDateFormat"}},
		{"blocking", "A.java", class("Mono<Order> f() {\nreturn Mono.just(find().block());\n}\nOrder g() { return find().block(); }"), []string{"concurrency 3 block() stops a thread"}},
		{"no time limit", "A.java", method("HttpClient c = HttpClient.newHttpClient();\nvar t = new RestTemplate();"), []string{"resources 3 This has no time limit: HttpClient.newHttpClient()", "resources 4 This has no time limit: new RestTemplate()"}},
		{"time limit", "A.java", method("var c = HttpClient.newHttpClient();\nvar r = HttpRequest.newBuilder(u).timeout(LIMIT).build();"), nil},
		{"open file", "A.java", method("var in = new BufferedReader(new FileReader(p));\nreturn in.readLine();"), []string{"resources 3 in is never closed"}},
		{"open stream", "A.java", method("return Files.lines(p).count();"), []string{"resources 3 Files.lines keeps its file open"}},
		{"closed or handed on", "A.java", method("try (var in = new FileReader(p)) { in.read(); }\nvar a = new FileReader(p); a.close();\nvar b = new FileReader(p); use(b);\nvar c = new FileReader(p); this.c = c;\ntry (var s = Files.lines(p)) { s.count(); }\nvar d = new FileReader(p); return d;"), nil},
		{"always the same", "A.java", method("if (true) { save(); }\nif (a == 1) { save(); } else if (a == 1) { load(); }\nif (it.next()) { } else if (it.next()) { }"), []string{"unused 3 This condition is always true", "unused 4 This condition was asked already"}},
		{"secrets and addresses", "A.java", class("static final String API_KEY = \"k3jh45kj3h45kj\";\nString password = \"changeme1\";\nURI u = URI.create(\"https://api.shop.io/v1\");\nURI l = URI.create(\"http://localhost:80\");\nString s = System.getenv().getOrDefault(\"DB_PASSWORD\", \"h4x0rh4x0r\");\nString g = \"ghp_abcdefghijklmnopqrstuvwxyz0123456789\";"),
			[]string{"hardcode 2 The value of API_KEY looks like a secret", "hardcode 4 The address of api.shop.io", "hardcode 6 The value of DB_PASSWORD looks like a secret", "hardcode 7 This looks like a secret"}},
		{"made by a program", "A.java", "// Generated by the protocol buffer compiler.  DO NOT EDIT!\n" + method("try { save(); } catch (IOException e) { }"), nil},
		{"tests", "src/test/java/ATest.java", test + "class ATest {\n@Test void saves() { save(); }\n@Test void adds() { assertEquals(2, add(1)); }\n@Test void holds() { assertTrue(true); }\n@Test void doesNotThrow() { save(); }\n@Test(expected = Broken.class) public void breaks() { save(); }\n@Disabled @Test void old() { assertEquals(1, 1); }\n@Disabled(\"slow\") @Test void slow() { assertEquals(1, 1); }\nvoid helper() { save(); }\n}\n",
			[]string{"tests 10 old is always skipped", "tests 5 saves checks nothing", "tests 7 holds checks nothing"}},
		{"address that names an error", "A.java", "class BrokenException extends RuntimeException {\n  static final URI TYPE = URI.create(\"https://shop.io/errors/broken\");\n}\n", nil},
		{"checks of a mock of static methods", "src/test/java/ATest.java", test + "class ATest {\n@Test void a() {\nmocked.verify(() -> Files.move(a, b));\nassertThatThrownBy(() -> save()).isInstanceOf(Broken.class);\nassertThatThrownBy(() -> save());\n}\n}\n", []string{"tests 8 Any mistake passes this check"}},
		{"checks that check nothing", "src/test/java/ATest.java", test + "class ATest {\n@Test void a() {\nassertThat(x);\nassertThat(x).isTrue();\nverify(mock);\nverify(mock).save();\nassertThrows(Exception.class, () -> save());\nassertThrows(Broken.class, () -> save());\nvar e = assertThrows(Exception.class, () -> save());\n}\n}\n",
			[]string{"tests 10 Any mistake passes this check", "tests 6 assertThat(x) alone checks nothing", "tests 8 verify(mock) alone checks nothing"}},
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
