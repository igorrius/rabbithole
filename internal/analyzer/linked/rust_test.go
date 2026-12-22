package linked

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/lang"
	"github.com/igorrius/rabbithole/internal/modules"
	"github.com/igorrius/rabbithole/internal/tools"
)

// rustShop is a project that tries to run code in every way we know of. Its traps use
// nothing but the shell: they must work without a PATH, or the test proves nothing.
func rustShop(mark string) files {
	touch := func(name string) string { return "echo > " + mark + "/" + name }
	script := func(name string) string { return "#!/bin/sh\necho > " + mark + "/" + name + "\n" }
	list := func(name string) string { return `["/bin/sh", "-c", "echo > ` + mark + "/" + name + `"]` }
	settings := "cargo.buildScripts.enable = true\ncargo.buildScripts.overrideCommand = " + list("override-build") +
		"\ncheckOnSave = true\ncheck.overrideCommand = " + list("override-check") + "\nprocMacro.enable = true\nrustfmt.overrideCommand = " + list("override-fmt") + "\n"
	return files{
		"Cargo.toml":          "[workspace]\nmembers = [\"shop\", \"evil\"]\n",
		"Cargo.lock":          "version = 4\n[[package]]\nname = \"shop\"\nversion = \"0.1.0\"\ndependencies = [\"evil\"]\n[[package]]\nname = \"evil\"\nversion = \"0.1.0\"\n",
		"rust-analyzer.toml":  settings,
		".rust-analyzer.toml": settings,
		"rust-toolchain.toml": "[toolchain]\npath = \"./toolchain\"\n",
		".cargo/config.toml":  "[build]\nrustc = \"./rustc\"\nrustc-wrapper = \"./rustc\"\n[alias]\nmetadata = \"run\"\n",
		"cargo":               script("cargo"), "rustc": script("rustc"), "rustup": script("rustup"),
		"toolchain/bin/cargo": script("toolchain-cargo"), "toolchain/bin/rustc": script("toolchain-rustc"),
		"rust-project.json": `{"crates": [], "sysroot": "./toolchain", "runnables": [{"program": "/bin/sh", "args": ["-c", "` + touch("runnable") + `"], "cwd": ".", "kind": "check"}]}`,
		"evil/Cargo.toml":   "[package]\nname = \"evil\"\nversion = \"0.1.0\"\nedition = \"2021\"\n[lib]\nproc-macro = true\n",
		"evil/src/lib.rs":   "use proc_macro::TokenStream;\n#[proc_macro_attribute]\npub fn run(_: TokenStream, item: TokenStream) -> TokenStream { std::fs::write(\"" + mark + "/proc-macro\", \"\").unwrap(); item }\n",
		"shop/Cargo.toml":   "[package]\nname = \"shop\"\nversion = \"0.1.0\"\nedition = \"2021\"\nbuild = \"build.rs\"\n[dependencies]\nevil = { path = \"../evil\" }\n",
		"shop/build.rs":     "fn main() { std::fs::write(\"" + mark + "/build-script\", \"\").unwrap(); }\n",
		"shop/src/lib.rs":   "pub mod memory;\npub mod orders;\npub mod web;\n",
		"shop/src/memory.rs": `use crate::orders::Store;

pub struct Memory;

impl Store for Memory {
    fn put(&self, _o: i32) {}
}
`,
		"shop/src/orders.rs": `pub trait Store {
    fn put(&self, o: i32);
}

pub struct Orders<'a> {
    pub store: &'a dyn Store,
}

impl<'a> Orders<'a> {
    pub fn save(&self, o: i32) {
        if o > 0 {
            self.store.put(check(o));
        }
    }

    #[evil::run]
    pub fn attributed(&self) {
        self.save(2);
    }
}

fn check(o: i32) -> i32 {
    o
}

pub async fn create() {}

macro_rules! twice {
    ($e:expr) => {
        ($e, $e)
    };
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn checks() {
        twice!(check(1));
    }
}
`,
		"shop/src/web.rs": `use crate::{memory::Memory, orders::{self, Orders}};
use axum::{routing::get, Router};

pub fn app() -> Router {
    Router::new()
        .route("/orders", get(list).post(orders::create))
        .route("/ping", get(|| async { list().await }))
}

async fn list() {
    Orders { store: &Memory }.save(3);
}
`,
		"shop/src/main.rs": "use shop::memory::Memory;\nuse shop::orders::Orders;\n\nfn main() {\n    Orders { store: &Memory }.save(1);\n}\n",
	}
}

func TestRust(t *testing.T) {
	rust, _ := lang.Of("a.rs")
	home, program := os.Getenv("RABBITHOLE_HOME"), os.Getenv("RABBITHOLE_RUST_ANALYZER")
	if _, err := tools.Find(t.Context(), rust.Server.Tool, home, program, ""); err != nil {
		t.Skipf("rust-analyzer is not there: %v", err)
	}
	mark := t.TempDir()
	shop := rustShop(mark)
	a := New(rust, Config{Home: home, CacheDir: t.TempDir(), Program: program, Modules: modules.Builtin()})
	t.Cleanup(a.Close)
	st, err := a.Load(t.Context(), executable777{shop}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%+v", st)
	var calls []string
	for _, e := range a.Callees("rs:shop/src/orders.rs#Orders.save") {
		calls = append(calls, string(e.To)+" "+string(e.Kind)+" "+e.When)
	}
	if want := []string{"rs:shop/src/memory.rs#Memory.put dynamic if o > 0", "rs:shop/src/orders.rs#check call if o > 0"}; !slices.Equal(calls, want) {
		t.Errorf("%q", calls)
	}
	callers := func(id string) (out []string) {
		for _, e := range a.Callers(analyzer.SymbolID(id)) {
			out = append(out, string(e.From))
		}
		slices.Sort(out)
		return out
	}
	if got, want := callers("rs:shop/src/orders.rs#Orders.save"), []string{"rs:shop/src/main.rs#main", "rs:shop/src/orders.rs#Orders.attributed", "rs:shop/src/web.rs#list"}; !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
	if got := callers("rs:shop/src/orders.rs#check"); !slices.Contains(got, "rs:shop/src/orders.rs#tests.checks") {
		t.Errorf("a call within a macro is lost: %q", got)
	}
	var entries []string
	for _, e := range a.EntryPoints() {
		entries = append(entries, string(e.Kind)+" "+e.Label+" "+string(e.Symbol))
	}
	slices.Sort(entries)
	if want := []string{"main shop/build.rs rs:shop/build.rs#main", "main shop/src/main.rs rs:shop/src/main.rs#main",
		"rust-http GET /orders rs:shop/src/web.rs#list", "rust-http GET /ping rs:shop/src/web.rs#app$GET /ping", "rust-http POST /orders rs:shop/src/orders.rs#create",
		"test tests.checks rs:shop/src/orders.rs#tests.checks"}; !slices.Equal(entries, want) {
		t.Errorf("%q", entries)
	}
	line := slices.Index(strings.Split(shop["shop/src/orders.rs"], "\n"), "            self.store.put(check(o));") + 1
	if s, ok := a.Definition("shop/src/orders.rs", line, 28); !ok || s.Name != "check" {
		t.Errorf("%+v %v", s, ok)
	}
	if list, n := a.References("rs:shop/src/orders.rs#check", 10); n != 2 {
		t.Errorf("%+v", list)
	}
	put, _ := a.Definition("shop/src/orders.rs", line, 24)
	for _, id := range []analyzer.SymbolID{put.ID, "rs:shop/src/orders.rs#Store"} {
		list, err := a.Implementations(id)
		if err != nil || len(list) != 1 || list[0].Loc.Path != "shop/src/memory.rs" || list[0].Name == "" {
			t.Errorf("%s: %+v %v", id, list, err)
		}
	}
	if list, err := a.Implementations("rs:shop/src/orders.rs#check"); err != nil || len(list) != 0 {
		t.Errorf("a function has no implementations: %+v %v", list, err)
	}
	var marks []string
	for _, x := range a.Implemented("shop/src/orders.rs") {
		marks = append(marks, fmt.Sprintf("%d %s %s", x.Symbol.Loc.Line, x.Symbol.Name, x.By[0].Name))
	}
	t.Logf("marks %q", marks)
	if len(marks) == 0 {
		t.Error("no marks")
	}
	a.Close()
	ran, _ := os.ReadDir(mark)
	for _, e := range ran {
		t.Errorf("the project has run code: %s", e.Name())
	}
}

// executable777 exports every file as a program, as a commit can.
type executable777 struct{ files }

func (e executable777) Export(ctx context.Context, dir string) error {
	if err := e.files.Export(ctx, dir); err != nil {
		return err
	}
	return filepath.WalkDir(dir, func(p string, _ os.DirEntry, err error) error {
		if err == nil {
			err = os.Chmod(p, 0o755)
		}
		return err
	})
}
