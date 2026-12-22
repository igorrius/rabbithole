package csharphttpmod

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
		"controllers": {`namespace Shop;
[ApiController, Route("api/[controller]")]
public class OrdersController : ControllerBase {
  [HttpGet] public int List() => 1;
  [HttpGet("{id:int}", Name = "one"), Authorize] public async Task<int> One(int id) { return 1; }
  [HttpPost][Route("add")] public void Add() { }
  [HttpDelete("/abs")] public void Drop() { }
  [Route("[action]")] public void Any() { }
  [HttpPut(Paths.X)] public void Constant() { }
  public void None() { }
}
class HomeController { [HttpPost] public void ByName() { } [Microsoft.AspNetCore.Mvc.HttpGet("home")] public void Home() { } }`,
			[]string{"ANY /api/Orders/Any Any", "DELETE /abs Drop", "GET /api/Orders List", "GET /api/Orders/{id:int} One", "GET /home Home", "POST /api/Orders/add Add"}},
		"minimal": {`var app = builder.Build();
app.MapGet("/orders", (IStore s) => s.All());
app.MapPost("/orders", Handlers.Create).WithName("x");
var api = app.MapGroup("/api").RequireAuthorization();
var v1 = api.MapGroup("v1");
v1.MapPut("/x", Run);
app.MapGroup("/y").MapDelete("/{id}", Run);
app.MapGet(path, Run);
cache.MapGet("x");
static void Run() { }`,
			[]string{"DELETE /y/{id} Run", "GET /orders (IStore s) => s.All()", "POST /orders Handlers.Create", "PUT /api/v1/x Run"}},
	} {
		g, _ := syntax.For("A.cs")
		facts, err := g.Facts("A.cs", []byte(c.src), Module{}.Interests())
		if err != nil {
			t.Fatal(err)
		}
		found, err := Module{}.Detect(entries.Facts{Version: entries.Version, Facts: facts})
		if err != nil {
			t.Fatal(err)
		}
		at := map[string]string{}
		for _, f := range facts {
			if f.Decorates != nil {
				at[f.Decorates.ID] = f.Decorates.Text
			} else {
				at[f.Call.Args[1].ID] = f.Call.Args[1].Text
			}
		}
		var got []string
		for _, f := range found {
			got = append(got, f.Label+" "+at[f.Run.Value])
		}
		slices.Sort(got)
		if !slices.Equal(got, c.want) {
			t.Errorf("%s:\n%q, not\n%q", name, got, c.want)
		}
	}
}
