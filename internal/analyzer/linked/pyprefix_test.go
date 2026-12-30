package linked

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/modules"
)

// labelsOf returns the labels of the entry points of files, without a server. The language
// is that of a file such as "a.py".
func labelsOf(t *testing.T, of string, src files) []string {
	t.Helper()
	a := New(withoutProgram(of), Config{Home: t.TempDir(), CacheDir: t.TempDir(), Modules: modules.Builtin()})
	t.Cleanup(a.Close)
	if _, err := a.Load(t.Context(), src, nil); err != nil {
		t.Fatal(err)
	}
	a.root = t.TempDir()
	for name, text := range src {
		p := filepath.Join(a.root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var out []string
	for _, f := range a.detect() {
		// A class has many methods it may have; one is enough here.
		if m := f.Run.Method; m == "" || m == "get" || m == "list" || m == "retrieve" {
			if !slices.Contains(out, f.Label) {
				out = append(out, f.Label)
			}
		}
	}
	slices.Sort(out)
	return out
}

func TestPythonPrefixes(t *testing.T) {
	for _, x := range []struct {
		name string
		src  files
		want string
	}{
		{"django: a module by its name", files{
			"site/urls.py":        "from django.urls import include, path\nurlpatterns = [path('api/', include('shop.urls')), path('v2/', include(('shop.urls', 'shop'), namespace='v2')), path('', home)]\n",
			"shop/__init__.py":    "",
			"shop/urls.py":        "from django.urls import include, path\nurlpatterns = [path('orders/', views.orders), path('admin/', include('shop.admin.urls'))]\n",
			"shop/admin/urls.py":  "from django.urls import path\nurlpatterns = [path('users/', users)]\n",
			"other/lost/urls.py":  "from django.urls import path\nurlpatterns = [path('lost/', lost)]\n",
			"other/lost/views.py": "",
		}, "ANY /|ANY /api/admin/users/|ANY /api/orders/|ANY /lost/|ANY /v2/admin/users/|ANY /v2/orders/"},
		{"django: modules and lists by name", files{
			"site/urls.py": "from django.urls import include, path\nimport shop.urls\nfrom blog import urls as blog_urls\nfrom blog.urls import extra\n" +
				"api = [path('ping/', ping)]\napi += [path('pong/', pong)]\n" +
				"urlpatterns = [path('shop/', include(shop.urls)), path('blog/', include(blog_urls)), path('extra/', include(extra)), path('api/', include(api)), path('in/', include([path('a/', a), path('b/', include([path('c/', c)]))]))]\n",
			"shop/urls.py": "from django.urls import path\nurlpatterns = [path('orders/', orders)]\n",
			"blog/urls.py": "from django.urls import path\nextra = [path('x/', x)]\nurlpatterns = [path('posts/', posts)]\n",
		}, "ANY /api/ping/|ANY /api/pong/|ANY /blog/posts/|ANY /extra/x/|ANY /in/a/|ANY /in/b/c/|ANY /shop/orders/"},
		{"django: expressions and what is not known", files{
			"site/urls.py": "from django.urls import include, path, re_path\nurlpatterns = [re_path(r'^api/', include('shop.urls')), path(settings.ROOT, include('blog.urls'))]\n",
			"shop/urls.py": "from django.urls import re_path\nurlpatterns = [re_path(r'^orders/$', orders)]\n",
			"blog/urls.py": "from django.urls import path\nurlpatterns = [path('posts/', posts)]\n",
		}, "ANY /^api/orders/$|ANY …/posts/"},
		{"django: files that include each other", files{
			"a/urls.py": "from django.urls import include, path\nurlpatterns = [path('a/', a), path('b/', include('b.urls'))]\n",
			"b/urls.py": "from django.urls import include, path\nurlpatterns = [path('x/', x), path('a/', include('a.urls'))]\n",
		}, "ANY …/a/|ANY …/b/x/"},
		{"django: languages", files{
			"site/urls.py": "from django.conf.urls.i18n import i18n_patterns\nfrom django.urls import include, path\nurlpatterns = [path('ping/', ping)]\nurlpatterns += i18n_patterns(path('home/', home), path('shop/', include('shop.urls')))\n",
			"shop/urls.py": "from django.urls import path\nurlpatterns = [path('orders/', orders)]\n",
		}, "ANY /ping/|ANY …/home/|ANY …/shop/orders/"},
		{"django rest framework", files{
			"site/urls.py":  "from django.urls import include, path\nfrom shop.api import router, nested\nurlpatterns = [path('api/', include(router.urls)), path('api/', include((nested.urls, 'n'))), path('here/', include('blog.urls'))]\n",
			"shop/api.py":   "from rest_framework.routers import DefaultRouter\nfrom rest_framework_nested.routers import NestedDefaultRouter\nrouter = DefaultRouter()\nrouter.register('orders', Orders)\nnested = NestedDefaultRouter(router, 'orders', lookup='order')\nnested.register('items', Items)\n",
			"shop/views.py": "from rest_framework.decorators import action\nclass Orders(ModelViewSet):\n    @action(detail=True)\n    def pay(self, request, pk=None):\n        pass\n",
			"blog/urls.py":  "from rest_framework.routers import SimpleRouter\nr = SimpleRouter()\nr.register('posts', Posts)\nurlpatterns = r.urls\n",
		}, "GET /api/orders/|GET /api/orders/{order_pk}/items/|GET /api/orders/{order_pk}/items/{pk}/|GET /api/orders/{pk}/|GET /api/orders/{pk}/pay/|GET /here/posts/|GET /here/posts/{pk}/"},
		{"flask: blueprints", files{
			"app/__init__.py":        "from flask import Flask\n\ndef create_app():\n    app = Flask(__name__)\n    from app.auth import bp as auth_bp\n    app.register_blueprint(auth_bp, url_prefix='/auth')\n    from . import blog, plain\n    app.register_blueprint(blog.bp)\n    app.register_blueprint(plain.bp)\n    from .main import bp\n    app.register_blueprint(bp, url_prefix=app.config['MAIN'])\n    return app\n",
			"app/auth/__init__.py":   "from flask import Blueprint\nbp = Blueprint('auth', __name__, url_prefix='/unused')\nfrom app.auth import routes\n",
			"app/auth/routes.py":     "from app.auth import bp\n@bp.route('/login')\ndef login():\n    pass\n@bp.route('')\ndef index():\n    pass\n",
			"app/blog.py":            "from flask import Blueprint\nbp = Blueprint('blog', __name__, url_prefix='/blog/')\n@bp.route('/')\ndef index():\n    pass\n",
			"app/plain.py":           "from flask import Blueprint\nbp = Blueprint('plain', __name__)\n@bp.get('/plain')\ndef index():\n    pass\n",
			"app/main.py":            "from flask import Blueprint\nbp = Blueprint('main', __name__)\n@bp.get('/main')\ndef index():\n    pass\n",
			"tests/test_register.py": "from app.plain import bp\nfrom flask import Flask\napp = Flask('x')\napp.register_blueprint(bp, url_prefix='/test')\n",
		}, "GET /auth|GET /auth/login|GET /blog/|GET /plain|GET …/main"},
		{"flask: nested, more than once, on what is handed in", files{
			"api.py":   "from flask import Blueprint\nparent = Blueprint('p', __name__, url_prefix='/parent')\nchild = Blueprint('c', __name__, url_prefix='/child')\nparent.register_blueprint(child)\n@child.route('/x')\ndef x():\n    pass\n",
			"twice.py": "from flask import Blueprint\nbp = Blueprint('t', __name__)\n@bp.route('/t')\ndef t():\n    pass\n",
			"setup.py": "import api\nfrom twice import bp\ndef init(app, other):\n    app.register_blueprint(api.parent)\n    app.register_blueprint(bp, url_prefix='/v1')\n    app.register_blueprint(bp, url_prefix='/v2')\n    other.register_blueprint(bp)\n",
		}, "GET /parent/child/x|GET /v1/t|GET /v2/t|GET …/t"},
		{"flask: registered in a loop", files{
			"a.py":   "from flask import Blueprint\nbp = Blueprint('t', __name__)\n@bp.route('/t')\ndef t():\n    pass\n",
			"app.py": "from flask import Flask\napp = Flask('x')\nfor b in find():\n    app.register_blueprint(b, url_prefix='/api')\n@app.route('/own')\ndef own():\n    pass\n",
		}, "GET /own|GET …/t"},
		{"flask-restful and restx", files{
			"rest.py":  "from flask import Blueprint, Flask\nfrom flask_restful import Api\nbp = Blueprint('api', __name__)\napi = Api(bp, prefix='/v1')\napi.add_resource(Orders, '/orders')\nlate = Api()\nlate.add_resource(Late, '/late')\napp = Flask('x')\nlate.init_app(app)\napp.register_blueprint(bp, url_prefix='/api')\n",
			"restx.py": "from flask_restx import Api, Namespace\nfrom ns import users, carts\napi = Api(prefix='/x')\nown = api.namespace('own')\napi.add_namespace(users)\napi.add_namespace(carts, path='/basket')\n@own.route('/a')\nclass A:\n    pass\n@api.route('/root')\nclass R:\n    pass\n",
			"ns.py":    "from flask_restx import Namespace\nusers = Namespace('users')\ncarts = Namespace('carts', path='/carts')\n@users.route('/<id>')\nclass U:\n    pass\n@carts.route('/')\nclass C:\n    pass\n",
		}, "GET /api/v1/orders|GET /late|GET /x/basket/|GET /x/own/a|GET /x/root|GET /x/users/<id>"},
		{"fastapi", files{
			"app/main.py":          "from fastapi import FastAPI\nfrom app.routers import items, users\nfrom app.api import api_router\nfrom app.config import settings\napp = FastAPI()\nsub = FastAPI()\napp.mount('/sub', sub)\napp.include_router(items.router, prefix='/items')\napp.include_router(api_router, prefix=settings.API)\n@app.get('/')\ndef root():\n    pass\n@sub.get('/s')\ndef s():\n    pass\n",
			"app/routers/items.py": "from fastapi import APIRouter\nrouter = APIRouter(prefix='/own')\n@router.get('/{id}')\ndef item(id: int):\n    pass\n@router.get('')\ndef items():\n    pass\n",
			"app/routers/users.py": "from fastapi import APIRouter\nrouter = APIRouter()\n@router.get('/me')\ndef me():\n    pass\n",
			"app/api.py":           "from fastapi import APIRouter\nfrom app.routers import users\napi_router = APIRouter()\napi_router.include_router(users.router, prefix='/users', tags=['users'])\n",
		}, "GET /|GET /items/own|GET /items/own/{id}|GET /sub/s|GET …/users/me"},
		{"constants", files{
			"app/main.py":     "from fastapi import FastAPI\nfrom app import a, b, c, paths\nfrom app.paths import V1\nBASE = '/api'\napp = FastAPI()\napp.include_router(a.router, prefix=BASE)\napp.include_router(b.router, prefix=paths.V2)\napp.include_router(c.router, prefix=V1 + '/c')\n",
			"app/paths.py":    "ROOT: str = '/v'\nV1 = f'{ROOT}1'\nV2 = f\"{ROOT}2\"\n",
			"app/a.py":        "from fastapi import APIRouter\nOWN = '/own'\nrouter = APIRouter(prefix=f'{OWN}/a')\n@router.get('/x')\ndef x():\n    pass\n",
			"app/b.py":        "from fastapi import APIRouter\nPATH = '/y'\nrouter = APIRouter()\n@router.get(PATH)\ndef y():\n    pass\n",
			"app/c.py":        "from fastapi import APIRouter\nrouter = APIRouter()\n@router.get('/z')\ndef z():\n    pass\n",
			"app/__init__.py": "",
		}, "GET /api/own/a/x|GET /v1/c/z|GET /v2/y"},
		{"constants: what is not certain", files{
			"app/main.py": "from fastapi import FastAPI\nfrom app import a, b, c, d, e, paths\napp = FastAPI()\nTWICE = '/one'\nTWICE = '/two'\nLOOP = '/l'\nfor LOOP in names:\n    pass\nPARAM = '/p'\n" +
				"if debug:\n    MAYBE = '/m'\napp.include_router(a.router, prefix=TWICE)\napp.include_router(b.router, prefix=MAYBE)\napp.include_router(c.router, prefix=LOOP)\n" +
				"def setup(PARAM):\n    app.include_router(d.router, prefix=PARAM)\napp.include_router(e.router, prefix=f'{paths.BACK}/{paths.WIDE:>3}')\n",
			"app/paths.py":    "FORTH = BACK\nBACK = FORTH\nWIDE = '/w'\n",
			"app/a.py":        "from fastapi import APIRouter\nrouter = APIRouter()\n@router.get('/a')\ndef a():\n    pass\n",
			"app/b.py":        "from fastapi import APIRouter\nrouter = APIRouter()\n@router.get('/b')\ndef b():\n    pass\n",
			"app/c.py":        "from fastapi import APIRouter\nrouter = APIRouter()\n@router.get('/c')\ndef c():\n    pass\n",
			"app/d.py":        "from fastapi import APIRouter\nrouter = APIRouter()\n@router.get('/d')\ndef d():\n    pass\n",
			"app/e.py":        "from fastapi import APIRouter\nrouter = APIRouter()\n@router.get('/e')\ndef e():\n    pass\n",
			"app/__init__.py": "",
		}, "GET …/a|GET …/b|GET …/c|GET …/d|GET …/e"},
	} {
		t.Run(x.name, func(t *testing.T) {
			if got := strings.Join(labelsOf(t, "a.py", x.src), "|"); got != x.want {
				t.Errorf("got\n  %s\nwant\n  %s", strings.ReplaceAll(got, "|", "\n  "), strings.ReplaceAll(x.want, "|", "\n  "))
			}
		})
	}
}
