package javahttpmod

import (
	"slices"
	"testing"

	"github.com/igorrius/rabbithole/internal/entries"
	"github.com/igorrius/rabbithole/internal/syntax"
)

func TestRoutes(t *testing.T) {
	for name, c := range map[string]struct {
		src  string
		want []string
	}{
		"spring": {`package shop;
import org.springframework.web.bind.annotation.*;
@RestController
@RequestMapping("/api/")
class Web {
  @GetMapping(value = {"/a", "b/{id:\\d+}"}, produces = "x") String a() { return ""; }
  @RequestMapping(path = "/c", method = {RequestMethod.POST, PUT}) void c() {}
  @PostMapping void d() {}
  @RequestMapping("/any") void e() {}
  @GetMapping(Paths.F) void f() {}
  @Override public String toString() { return ""; }
}
@FeignClient("x") interface Client { @GetMapping("/no") String no(); }`,
			[]string{"ANY /api/any e", "GET /api/a a", `GET /api/b/{id:\d+} a`, "POST /api d", "POST /api/c c", "PUT /api/c c"}},
		"jax-rs": {`import jakarta.ws.rs.GET;
import jakarta.ws.rs.Path;
@Path("orders") public class Orders {
  @GET public String list() { return ""; }
  @GET @Path("/{id}") public String one() { return ""; }
  @jakarta.ws.rs.DELETE @Path("/{id}") public void drop() {}
}`, []string{"DELETE /orders/{id} drop", "GET /orders list", "GET /orders/{id} one"}},
		"others": {`import mine.GetMapping;
class A { @GetMapping("/no") void no() {} @GET void neither() {} }`, nil},
	} {
		g, _ := syntax.For("A.java")
		facts, err := g.Facts("A.java", []byte(c.src), Module{}.Interests())
		if err != nil {
			t.Fatal(err)
		}
		found, err := Module{}.Detect(entries.Facts{Version: entries.Version, Facts: facts})
		if err != nil {
			t.Fatal(err)
		}
		at := map[string]string{}
		for _, f := range facts {
			at[f.Decorates.ID] = f.Decorates.Text
		}
		var got []string
		for _, f := range found {
			got = append(got, f.Label+" "+at[f.Run.Value])
		}
		slices.Sort(got)
		slices.Sort(c.want)
		if !slices.Equal(got, c.want) {
			t.Errorf("%s:\n%q, not\n%q", name, got, c.want)
		}
	}
}
