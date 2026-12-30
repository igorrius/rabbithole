package rusthttpmod

import (
	"slices"
	"testing"

	"github.com/igorrius/rabbithole/internal/entries"
	"github.com/igorrius/rabbithole/internal/syntax"
)

func detect(t *testing.T, src string) []string {
	t.Helper()
	g, _ := syntax.For("a.rs")
	facts, err := g.Facts("a.rs", []byte(src), Module{}.Interests())
	if err != nil {
		t.Fatal(err)
	}
	found, err := Module{}.Detect(entries.Facts{Version: entries.Version, Facts: facts})
	if err != nil {
		t.Fatal(err)
	}
	at := map[string]string{}
	for _, f := range facts {
		if f.Kind != entries.FactCall {
			continue
		}
		if f.Decorates != nil {
			at[f.Decorates.ID] = f.Decorates.Text
		} else {
			at[f.Call.Args[0].ID] = f.Call.Args[0].Text
		}
	}
	var out []string
	for _, f := range found {
		out = append(out, f.Label+" "+at[f.Run.Value])
	}
	slices.Sort(out)
	return out
}

func TestRoutes(t *testing.T) {
	for name, c := range map[string]struct {
		src  string
		want []string
	}{
		"axum": {`use axum::{routing::{self, get}, Router};
use axum::routing::post as create;
fn app(state: S) -> Router {
    let r = Router::new()
        .route("/orders", get(list).post(handlers::add))
        .route("/closure", routing::delete(|| async { 1 }))
        .route("/made", create(add))
        .route("/any", axum::routing::any(all))
        .nest("/api", api())
        .route(PATH, get(list))
        .with_state(state);
    r.route("/late", get(list))
}`, []string{"ANY /any all", "DELETE /closure || async { 1 }", "GET /late list", "GET /orders list", "POST /made add", "POST /orders handlers::add"}},
		"actix": {`use actix_web::{get, web, App};
/// Answers.
#[get("/ping")]
#[tracing::instrument]
pub async fn ping() {}
#[actix_web::post("/pong")]
async fn pong() {}
fn cfg(c: &mut web::ServiceConfig) {
    c.route("/a", web::get().to(list))
        .service(web::resource("/r").route(web::put().to(put)).route(web::post().to(h::post)));
}`, []string{"GET /a list", "GET /ping ping", "POST /pong pong", "POST /r h::post", "PUT /r put"}},
		"rocket": {`#[macro_use] extern crate rocket;
#[get("/<id>")]
fn one(id: u8) {}
#[launch]
fn rocket() -> _ { rocket::build().mount("/", routes![one]) }`, []string{"GET /<id> one"}},
		"mounted twice": {`use actix_web::{web, App};
fn app() { App::new().service(web::scope("/v1").configure(cfg)).service(web::scope("v2/").configure(cfg)); }
fn cfg(c: &mut web::ServiceConfig) { c.route("/a", web::get().to(list)).route("b", web::get().to(list)); }`,
			[]string{"GET /v1/a list", "GET /v1/b list", "GET /v2/a list", "GET /v2/b list"}},
		"others": {`use mine::{get, post};
#[get("/no")]
fn no() {}
fn f(m: Map) { m.route("/no", get(list)); m.route("/no", other(list)); m.get("/no"); }`, nil},
	} {
		if got := detect(t, c.src); !slices.Equal(got, c.want) {
			t.Errorf("%s:\n%q, not\n%q", name, got, c.want)
		}
	}
}
