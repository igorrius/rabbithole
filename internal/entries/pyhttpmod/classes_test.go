package pyhttpmod

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/entries"
	"github.com/igorrius/rabbithole/internal/syntax"
)

// found returns what is found in a file: "label > what runs".
func found(t *testing.T, src string, from syntax.Elsewhere) []string {
	t.Helper()
	g, _ := syntax.For("a.py")
	facts, err := g.FactsFrom("a.py", []byte(src), Module{}.Interests(), from)
	if err != nil {
		t.Fatal(err)
	}
	list, err := Module{}.Detect(entries.Facts{Version: entries.Version, Facts: facts})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, f := range list {
		off, err := strconv.Atoi(strings.TrimPrefix(f.Run.Value, "a.py:"))
		if err != nil {
			t.Fatal(err)
		}
		what := src[off:]
		what = what[:strings.IndexFunc(what+" ", func(r rune) bool { return !strings.ContainsRune("_", r) && (r|32 < 'a' || r|32 > 'z') })]
		if f.Run.Method != "" {
			what += "." + f.Run.Method
		}
		if f.Run.Unless != "" {
			what += " unless " + f.Run.Unless
		}
		out = append(out, f.Label+" > "+what)
	}
	return out
}

func TestClasses(t *testing.T) {
	verbs := func(path, class string) []string {
		var out []string
		for _, v := range []string{"get", "post", "put", "patch", "delete"} {
			out = append(out, strings.ToUpper(v)+" "+path+" > "+class+"."+v)
		}
		return out
	}
	flask := func(path, class string) []string {
		return append([]string{"ANY " + path + " > " + class + ".dispatch_request"}, verbs(path, class)...)
	}
	for _, x := range []struct {
		name, src string
		want      []string
	}{
		{"flask-restful", "from flask_restful import Api\nfrom views import Orders\napi = Api(app)\napi.add_resource(Orders, '/orders', '/orders/<int:id>', endpoint='o')\n",
			append(flask("/orders", "Orders"), flask("/orders/<int:id>", "Orders")...)},
		{"a wrapper of its own", "from flask_restful import Api\nclass ApiExt(Api):\n    def add_org_resource(self, resource, *urls, **kwargs):\n        urls = [scoped(u) for u in urls]\n        return self.add_resource(resource, *urls, **kwargs)\n    def other(self, a, b):\n        return self.add_resource(b, a)\napi = ApiExt()\napi.add_org_resource(Orders, '/orders')\napi.other('/no', Orders)\n",
			flask("/orders", "Orders")},
		{"flask-restx", "from flask_restx import Namespace, Resource, Api\napi = Api()\nns = api.namespace('orders')\nother = Namespace('x')\n@ns.route('/a')\nclass A(Resource):\n    pass\n@other.route('/b')\nclass B(Resource):\n    pass\n",
			append(flask("/orders/a", "A"), flask("/x/b", "B")...)},
		{"smorest", "from flask_smorest import Blueprint\nblp = Blueprint('o', __name__)\n@blp.route('/a')\nclass A(MethodView):\n    pass\n@blp.route('/b', methods=['POST'])\ndef b():\n    pass\n",
			append(flask("/a", "A"), "POST /b > b")},
		{"method view", "from flask import Flask\napp = Flask(__name__)\nview = Orders.as_view('orders')\napp.add_url_rule('/orders', view_func=view, methods=['GET', 'POST'])\napp.add_url_rule('/a', 'a', login_required(A.as_view('a')), methods=['GET'])\napp.add_url_rule('/f', view_func=f)\n",
			[]string{"ANY /orders > Orders.dispatch_request", "GET /orders > Orders.get", "POST /orders > Orders.post", "ANY /a > A.dispatch_request", "GET /a > A.get", "GET /f > f"}},
		{"path of a function", "from flask import Blueprint\nbp = Blueprint('a', __name__)\n@bp.route(scoped('/x'), methods=['GET'])\ndef x():\n    pass\n@bp.route(PATH)\ndef y():\n    pass\n",
			[]string{"GET …/x > x"}},
		{"django functions", "from django.urls import path, include\nurlpatterns = [path('a/', csrf_exempt(views.a)), path('b/', cache_page(60)(b)), path('c/', include('c.urls')), path('d/', include(d))]\n",
			[]string{"ANY /a/ > a", "ANY /b/ > b"}},
		{"viewset by hand", "from django.urls import path\nurlpatterns = [path('o/', views.Orders.as_view({'get': 'list', 'post': 'create'}))]\n",
			[]string{"GET /o/ > Orders.list", "POST /o/ > Orders.create", "ANY /o/ > Orders.dispatch", "POST /o/ > Orders.perform_create", "GET /o/ > Orders.get_queryset"}},
	} {
		t.Run(x.name, func(t *testing.T) {
			if got := found(t, x.src, nil); !slices.Equal(got, x.want) {
				t.Errorf("got\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(x.want, "\n  "))
			}
		})
	}
}

func TestDjangoClass(t *testing.T) {
	got := found(t, "from django.urls import path\nurlpatterns = [path('orders/<int:pk>/', login_required(views.Orders.as_view(template_name='x')))]\n", nil)
	for _, w := range []string{"GET /orders/<int:pk>/ > Orders.get", "POST /orders/<int:pk>/ > Orders.post", "POST /orders/<int:pk>/ > Orders.form_valid",
		"GET /orders/<int:pk>/ > Orders.get_queryset", "POST /orders/<int:pk>/ > Orders.create unless post", "POST /orders/<int:pk>/ > Orders.perform_create"} {
		if !slices.Contains(got, w) {
			t.Errorf("no %s in\n%s", w, strings.Join(got, "\n"))
		}
	}
}

func TestRouters(t *testing.T) {
	got := found(t, `from rest_framework import routers
from rest_framework.decorators import action
router = routers.DefaultRouter()
router.register(r'orders', Orders, basename='o')

class Orders(ModelViewSet):
    @action(detail=True, methods=['post', 'put'], url_path='pay-now')
    def pay(self, request, pk=None):
        pass
    @action(detail=False)
    def recent(self, request):
        pass

class Others(ModelViewSet):
    @action(detail=False)
    def far(self, request):
        pass
`, nil)
	want := []string{"GET /orders/ > Orders.list", "POST /orders/ > Orders.create", "GET /orders/{pk}/ > Orders.retrieve", "PUT /orders/{pk}/ > Orders.update",
		"PATCH /orders/{pk}/ > Orders.partial_update", "DELETE /orders/{pk}/ > Orders.destroy", "ANY /orders/ > Orders.dispatch",
		"POST /orders/ > Orders.perform_create", "PUT /orders/{pk}/ > Orders.perform_update", "DELETE /orders/{pk}/ > Orders.perform_destroy",
		"GET /orders/ > Orders.get_queryset", "GET /orders/{pk}/ > Orders.get_object",
		"POST /orders/{pk}/pay-now/ > pay", "PUT /orders/{pk}/pay-now/ > pay", "GET /orders/recent/ > recent", "GET …/far/ > far"}
	if !slices.Equal(got, want) {
		t.Errorf("got\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

// The object routes are registered on is often made in another file.
func TestMadeElsewhere(t *testing.T) {
	g, _ := syntax.For("a.py")
	ext, err := g.Made("ext.py", []byte("from flask import Blueprint\nfrom flask_restful import Api\nbp = Blueprint('x', __name__)\nclass Mine(Api):\n    def add(self, r, *urls):\n        self.add_resource(r, *urls)\napi = Mine(bp)\n"), nil)
	if err != nil {
		t.Fatal(err)
	}
	from := func(module, name string) (syntax.Made, bool) {
		m, ok := ext.Names[name]
		return m, ok && module == ".ext"
	}
	got := found(t, "from .ext import api, bp as blue, Mine\nfrom .other import no\nown = Mine()\napi.add(A, '/a')\nown.add_resource(B, '/b')\nno.route('/c')\n@blue.route('/d')\ndef d():\n    pass\n", from)
	for _, w := range []string{"GET /a > A.get", "GET /b > B.get", "GET /d > d"} {
		if !slices.Contains(got, w) {
			t.Errorf("no %s in\n%s", w, strings.Join(got, "\n"))
		}
	}
}
