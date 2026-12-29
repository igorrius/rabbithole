package linked

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/modules"
)

var classes = files{
	"src/shop/__init__.py":      "",
	"src/shop/ext.py":           "from flask_restful import Api\nfrom flask import Blueprint\n\n\nclass Mine(Api):\n    def add(self, resource, *urls):\n        return self.add_resource(resource, *urls)\n\n\nbp = Blueprint(\"x\", __name__)\napi = Mine(bp)\n",
	"src/shop/base/__init__.py": "from .views import *\n",
	"src/shop/base/views.py":    "class Checks:\n    def dispatch_request(self):\n        return None\n\n\nclass Base(Checks):\n    def delete(self):\n        return None\n",
	"src/shop/orders.py":        "from flask import request\n\nfrom shop import base\nfrom shop.db import cursor\n\n\nclass Orders(base.Base):\n    def get(self, slug):\n        cursor.execute(\"SELECT * FROM orders WHERE slug = %s\", (slug,))\n\n    def post(self):\n        self.save(request.get_json()[\"name\"])\n\n    def save(self, name):\n        cursor.execute(f\"INSERT INTO orders (name) VALUES ('{name}')\")\n",
	"src/shop/db.py":            "cursor = None\n",
	"src/shop/urls.py":          "from .ext import api, bp\nfrom .orders import Orders\n\napi.add(Orders, \"/orders\", \"/orders/<slug>\")\n\n\n@bp.route(\"/health\")\ndef health():\n    return \"\"\n",
	"src/shop/a.py":             "from .b import x\n",
	"src/shop/b.py":             "from .a import x\n",
}

func TestPythonModules(t *testing.T) {
	a := New(withoutProgram("a.py"), Config{Home: t.TempDir(), CacheDir: t.TempDir(), Modules: modules.Builtin()})
	t.Cleanup(a.Close)
	if _, err := a.Load(t.Context(), classes, nil); err != nil {
		t.Fatal(err)
	}
	a.root = t.TempDir()
	for name, text := range classes {
		p := filepath.Join(a.root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	py := newPyModules(a)
	orders := analyzer.SymbolID("py:src/shop/orders.py#Orders")
	for name, want := range map[string]string{
		"get":              "py:src/shop/orders.py#Orders.get",
		"delete":           "py:src/shop/base/views.py#Base.delete",
		"dispatch_request": "py:src/shop/base/views.py#Checks.dispatch_request",
		"put":              "",
	} {
		if got := py.inherited(orders, name, 0); string(got) != want {
			t.Errorf("%s: %q", name, got)
		}
	}
	if _, ok := py.made("src/shop/a.py", ".b", "x", 0); ok {
		t.Error("files that import each other")
	}
	var labels []string
	for _, f := range a.detect() {
		labels = append(labels, f.Label)
	}
	for _, want := range []string{"GET /orders", "POST /orders/<slug>", "GET /health"} {
		if !slices.Contains(labels, want) {
			t.Errorf("no %s in %q", want, labels)
		}
	}
}

func TestInputPythonClasses(t *testing.T) {
	flows, markers := inputsOf(t, "a.py", "", classes)
	compareFlows(t, flows, markers, []string{
		"#Orders.get: slug > reads orders [get:8 get:9]",
		"#Orders.post: name > writes orders [post:12 save:15]",
	}, []string{"orders.py:15 `name` from the request becomes a part of the SQL text"})
}

// A class of a library is named once, not for each method a class may have.
func TestPythonClassOfALibrary(t *testing.T) {
	a := pythonOf(t, files{"shop/urls.py": "from django.urls import path\nfrom django.views.generic import TemplateView\n\nurlpatterns = [path(\"about/\", TemplateView.as_view(template_name=\"a.html\"))]\n"})
	var unseen []string
	for _, e := range a.Status.Unseen {
		unseen = append(unseen, e.Label)
	}
	if got := strings.Join(unseen, "|"); got != "ANY /about/" {
		t.Errorf("%q", got)
	}
}
