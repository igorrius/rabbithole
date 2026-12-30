package linked

import (
	"strings"
	"testing"
)

func TestRustPrefixes(t *testing.T) {
	const actix = "use actix_web::{web::{self, delete, get, post, resource, scope, ServiceConfig}, App, HttpServer};\n"
	const axum = "use axum::{routing::{get, post}, Router};\n"
	for _, x := range []struct {
		name string
		src  files
		want string
	}{
		{"actix: scopes within scopes", files{"src/lib.rs": actix + `
pub fn config(cfg: &mut ServiceConfig, limit: &RateLimit) {
    cfg.service(
        scope("/api/v4")
            .wrap(limit.message())
            .route("", get().to(root))
            .service(scope("/site").route("", get().to(site)).route("/", post().to(slash)).route("/banner", delete().to(a)))
            .service(scope("/community/").route("/banner", delete().to(b)))
            .service(resource("/search").wrap(limit.search()).route(get().to(search)))
            .route("/modlog", get().to(modlog)),
    );
    cfg.route("/health", get().to(health));
}`}, "DELETE /api/v4/community/banner|DELETE /api/v4/site/banner|GET /api/v4|GET /api/v4/modlog|GET /api/v4/search|GET /api/v4/site|GET /health|POST /api/v4/site/"},
		{"actix: functions of other files and crates", files{
			"Cargo.toml":                  "[workspace]\nmembers = [\"server\", \"crates/routes\"]\n",
			"server/Cargo.toml":           "[package]\nname = \"server\"\n",
			"server/src/main.rs":          actix + "mod admin;\nuse shop_routes::orders;\n#[actix_web::main]\nasync fn main() -> R {\n    HttpServer::new(move || {\n        App::new()\n            .service(scope(\"/api\").configure(orders::config).configure(|cfg| shop_routes::extra(cfg, &limit)))\n            .service(web::scope(\"/admin\").configure(admin::config))\n    }).bind(\"0:80\")?.run().await\n}\n",
			"server/src/admin.rs":         actix + "use actix_web::get;\n#[get(\"/users\")]\nasync fn users() {}\npub fn config(cfg: &mut ServiceConfig) { cfg.service(users); }\n",
			"crates/routes/Cargo.toml":    "[package]\nname = \"shop-routes\"\n",
			"crates/routes/src/lib.rs":    actix + "pub mod orders;\npub fn extra(cfg: &mut ServiceConfig, l: &L) { more(cfg); }\nfn more(c: &mut ServiceConfig) { c.route(\"/more\", get().to(m)); }\n",
			"crates/routes/src/orders.rs": actix + "pub fn config(cfg: &mut ServiceConfig) { cfg.service(resource(\"/orders\").route(get().to(list))); }\n",
		}, "GET /admin/users|GET /api/more|GET /api/orders"},
		{"actix: all names of a module", files{"src/lib.rs": "use actix_web::{guard, web::*};\nfn config(cfg: &mut ServiceConfig) {\n    cfg.service(scope(\"/api\").service(resource(\"/search\").wrap(limit()).route(get().to(search))));\n}\n"}, "GET /api/search"},
		{"axum: routers in variables", files{"src/main.rs": axum + `
fn app(state: S) -> Router {
    let orders = Router::new().route("/", get(list)).route("/{id}", get(one));
    let mut api = Router::new().nest("/orders", orders);
    if state.debug {
        api = api.route("/debug", get(debug));
    }
    let api = api.layer(trace()).merge(open());
    let app = Router::new().route("/ping", get(ping));
    app.nest("/api", api.clone()).nest("/v2", api)
}
fn open() -> Router { return Router::new().route("/open", post(open_it)); }
async fn main() {
    let app = app(S::new());
    axum::serve(listener, app.into_make_service()).await.unwrap();
}`}, "GET /api/debug|GET /api/orders|GET /api/orders/{id}|GET /ping|GET /v2/debug|GET /v2/orders|GET /v2/orders/{id}|POST /api/open|POST /v2/open"},
		{"axum: a name used again", files{"src/main.rs": axum + `
fn app() -> Router {
    let router = Router::new().route("/a", get(a));
    let router = Router::new().nest("/api", router).route("/b", get(b));
    router
}`}, "GET /api/a|GET /b"},
		{"axum: modules, names handed on, methods", files{
			"Cargo.toml":         "[package]\nname = \"shop\"\n",
			"src/main.rs":        axum + "use shop::api;\nfn main() { let app = Router::new().nest(\"/api\", api::router()); serve(app); }\n",
			"src/lib.rs":         "pub mod api;\n",
			"src/api/mod.rs":     axum + "mod orders;\nmod users;\npub use self::users::router as users_router;\npub fn router() -> Router {\n    Router::new().nest(\"/orders\", orders::Orders::new().router()).nest(\"/users\", users_router()).merge(inner::router())\n}\nmod inner {\n    use super::*;\n    pub fn router() -> Router { Router::new().route(\"/inner\", get(x)).nest(\"/deep\", super::deep()) }\n}\nfn deep() -> Router { Router::new().route(\"/x\", get(x)) }\n",
			"src/api/orders.rs":  axum + "impl Orders {\n    pub fn router(self) -> Router { Router::new().route(\"/\", get(list)).nest(\"/items\", Self::items()).nest(\"/tags\", self.tags()) }\n    fn items() -> Router { Router::new().route(\"/{id}\", get(item)) }\n    fn tags(&self) -> Router { Router::new().route(\"/{tag}\", get(tag)) }\n}\n",
			"src/api/users.rs":   axum + "pub fn router() -> Router { Router::new().route(\"/{id}\", get(user)) }\n",
			"src/api/unused.txt": "",
		}, "GET /api/deep/x|GET /api/inner|GET /api/orders|GET /api/orders/items/{id}|GET /api/orders/tags/{tag}|GET /api/users/{id}"},
		{"prefixes that are constants, or not known", files{
			"src/lib.rs":   axum + "mod paths;\nuse paths::ADMIN;\nconst API: &str = \"/api\";\nfn app(base: &str) -> Router {\n    Router::new().nest(API, a()).nest(ADMIN, b()).nest(paths::V2, c()).nest(base, d()).nest(&format!(\"/x/{}\", base), e()).route(paths::PING, get(ping))\n}\nfn a() -> Router { Router::new().route(\"/a\", get(x)) }\nfn b() -> Router { Router::new().route(\"/b\", get(x)) }\nfn c() -> Router { Router::new().route(\"/c\", get(x)) }\nfn d() -> Router { Router::new().route(\"/d\", get(x)) }\nfn e() -> Router { Router::new().route(\"/e\", get(x)) }\n",
			"src/paths.rs": "pub const ADMIN: &str = \"/admin\";\npub static V2: &'static str = \"/v2\";\npub const PING: &str = \"/ping\";\n",
		}, "GET /admin/b|GET /api/a|GET /ping|GET /v2/c|GET /x/…/e|GET …/d"},
		{"rocket", files{
			"src/main.rs": "#[macro_use] extern crate rocket;\nmod api;\n#[get(\"/\")]\nfn index() {}\n#[get(\"/<id>\")]\nfn one(id: u8) {}\n#[get(\"/?<page>\")]\nfn many(page: u8) {}\n#[launch]\nfn rocket() -> _ {\n    let base = config();\n    rocket::build().mount(\"/\", routes![index]).mount(\"/orders\", routes![one, many]).mount([base, \"/api\"].concat(), api::routes()).attach(api::stage())\n}\n",
			"src/api.rs":  "use rocket::Route;\nuse rocket::fairing::AdHoc;\npub fn routes() -> Vec<Route> {\n    let mut own = routes![ping];\n    let mut all = Vec::new();\n    all.append(&mut own);\n    all.append(&mut more());\n    all\n}\nfn more() -> Vec<Route> { routes![self::pong,] }\n#[rocket::get(\"/ping\")]\nfn ping() {}\n#[rocket::post(\"/pong\", data = \"<x>\")]\nfn pong() {}\n#[rocket::get(\"/late\")]\nfn late() {}\npub fn stage() -> AdHoc { AdHoc::on_ignite(\"x\", |rocket| async { rocket.mount(\"/stage\", rocket::routes![late]) }) }\n",
		}, "GET /|GET /orders/<id>|GET /orders?<page>|GET /stage/late|GET …/api/ping|POST …/api/pong"},
		{"rocket: macros for the whole crate", files{
			"src/main.rs": "#[macro_use]\nextern crate rocket;\nmod api;\nfn rocket() -> _ { rocket::build().mount(\"/api\", api::routes()) }\n",
			"src/api.rs":  "pub fn routes() -> Vec<rocket::Route> { routes![list] }\n#[get(\"/orders\")]\nfn list() {}\n",
		}, "GET /api/orders"},
		{"rocket: functions named like the variable", files{
			"src/main.rs":   "#[macro_use] extern crate rocket;\nmod orders;\nfn rocket() -> _ { rocket::build().mount(\"/api\", routes()) }\nfn routes() -> Vec<Route> {\n    let mut routes = Vec::new();\n    routes.append(&mut orders::routes());\n    routes.append(&mut routes![\n        other, // legacy\n        own]);\n    routes\n}\n#[get(\"/own\")]\nfn own() {}\n#[get(\"/other\")]\nfn other() {}\n",
			"src/orders.rs": "pub fn routes() -> Vec<rocket::Route> { routes![list] }\n#[get(\"/orders\")]\nfn list() {}\n",
		}, "GET /api/orders|GET /api/other|GET /api/own"},
		{"others: attributes of the same name", files{
			"src/main.rs": "extern crate rocket;\nmod api;\n",
			"src/api.rs":  "#[get(\"/orders\")]\nfn list() {}\n",
		}, ""},
		{"axum: a prefix that may be empty", files{"src/main.rs": axum + `
fn app(path: &str) -> Router {
    let routes = Router::new().route("/", get(a)).route("/b", get(b));
    let routes = if path.is_empty() { routes } else { Router::new().nest(path, routes) };
    routes.fallback(teapot)
}`}, "GET /|GET /b"},
		{"tests mount nothing", files{"src/lib.rs": axum + `
pub fn router() -> Router { Router::new().route("/a", get(a)) }
#[cfg(test)]
mod tests {
    use super::*;
    fn app() -> Router { Router::new().nest("/test", router()).route("/made-up", get(a)) }
}`}, "GET /a"},
		{"routers that hold each other", files{"src/lib.rs": axum + `
fn a() -> Router { Router::new().route("/a", get(x)).nest("/b", b()) }
fn b() -> Router { Router::new().route("/b", get(x)).nest("/a", a()) }`}, "GET …/a|GET …/b/b"},
	} {
		if got := strings.Join(labelsOf(t, "a.rs", x.src), "|"); got != x.want {
			t.Errorf("%s:\n%s, not\n%s", x.name, got, x.want)
		}
	}
}
