package inputs_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func same(t *testing.T, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("got\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

func indent(code string) string { return "    " + strings.ReplaceAll(code, "\n", "\n    ") }

func TestFlask(t *testing.T) {
	const head = "from flask import request\nfrom sqlalchemy import text, select, insert\nCOLUMNS = {'name': 'o.name'}\nLIST = 'SELECT * FROM orders WHERE name = %s'\nclass Order(db.Model):\n    name = db.Column(db.String)\n\ndef handle(slug):\n"
	for _, x := range []example{
		{"text", "sort = request.args.get('sort', 'id')\ncursor.execute(f'SELECT * FROM orders ORDER BY {sort}')", []string{"sort > text of reads orders"}},
		{"percent", "cur.execute(\"SELECT * FROM orders WHERE name = '%s'\" % request.args['q'])\ncur.execute(\"SELECT * FROM orders WHERE a = '%s' AND b = '%s'\" % (request.args['a'], request.form['b']))", []string{"q > text of reads orders", "a > text of reads orders", "b > text of reads orders"}},
		{"format", "cur.execute('SELECT * FROM orders ORDER BY {}'.format(request.args.get('sort')))", []string{"sort > text of reads orders"}},
		{"joined", "q = 'SELECT * FROM orders'\nname = request.args.get('name')\nif name:\n    q += \" WHERE name = '\" + name + \"'\"\ncur.execute(q)", []string{"name > text of reads orders | name (weak)"}},
		{"values", "data = request.get_json()\ncur.execute('INSERT INTO orders (name) VALUES (%s)', (data['name'],))\ncur.execute(LIST, [slug])", []string{"name > writes orders", "slug > reads orders by address"}},
		{"named values", "db.session.execute(text('INSERT INTO orders (name) VALUES (:n)'), {'n': request.json['name']})", []string{"name > writes orders"}},
		{"text of alchemy", "db.session.execute(text('SELECT * FROM orders ORDER BY ' + request.args['sort']))\nselect(Order).order_by(text(request.args['by']))", []string{"sort > text of reads orders", "by > text of runs SQL"}},
		{"allowed", "sort = request.args.get('sort')\nif sort not in COLUMNS:\n    abort(400)\ncur.execute('SELECT * FROM orders ORDER BY ' + sort)", []string{"sort > text of reads orders | sort not in COLUMNS"}},
		{"chosen", "col = COLUMNS[request.args['sort']]\nother = COLUMNS.get(request.args['sort'], 'id')\nway = 'DESC' if request.args.get('desc') == '1' else 'ASC'\ncur.execute(f'SELECT * FROM orders ORDER BY {col} {way} {other}')", nil},
		{"kinds", "n = int(request.args['n'])\nm = request.args.get('m', type=int)\ncur.execute(f'SELECT * FROM orders LIMIT {n} OFFSET {m}')", []string{"n (number) > text of reads orders", "m (number) > text of reads orders"}},
		{"model", "o = Order(name=request.json['name'])\ndb.session.add(o)\ndb.session.commit()", []string{"name > writes Order"}},
		{"changed later", "o = Order.query.filter_by(slug=slug).first()\no.name = request.json['name']\ndb.session.commit()", []string{"slug > reads Order by address", "name > writes Order"}},
		{"changed and not saved", "o = Order.query.get(1)\no.name = request.json['name']", nil},
		{"columns are no checks", "name = request.json['name']\nif db.session.query(Order).filter(Order.name == name).first():\n    abort(409)\ndb.session.add(Order(name=name))", []string{"name > reads Order", "name > writes Order"}},
		{"select", "q = request.args['q']\nrows = db.session.scalars(select(Order).where(Order.name.ilike(f'%{q}%'), Order.name != None)).all()\nfor r in rows:\n    r.name = q\ndb.session.commit()", []string{"q > reads Order", "q > writes Order"}},
		{"insert", "db.session.execute(insert(Order).values(name=request.json['name']))", []string{"name > writes Order"}},
		{"list of places", "ids = request.json['ids']\ncur.execute('SELECT * FROM orders WHERE id IN (%s)' % ','.join(['%s'] * len(ids)), ids)", []string{"ids > reads orders"}},
		{"many", "cur.executemany('INSERT INTO orders (name) VALUES (?)', [(x['name'],) for x in request.json['rows'] if x])", []string{"rows.name > writes orders | x (weak)"}},
		{"quoted", "cur.execute(sql.SQL('SELECT * FROM {}').format(sql.Identifier(request.args['t'])))", []string{"t (quoted) > text of runs SQL"}},
		{"length", "name = request.json['name']\nif len(name) > 100:\n    raise ValueError(name)\ncur.execute('INSERT INTO orders (name) VALUES (?)', (name,))", []string{"name > writes orders | len(name) > 100"}},
		{"pattern", "name = request.args['name']\nif not re.fullmatch(r'\\w+', name):\n    return 400\ncur.execute(f'SELECT * FROM {name}')", []string{"name > text of reads a table chosen at run time | re.fullmatch(r'\\w+', name)"}},
		{"with", "with conn.cursor() as x, open('a'):\n    x.execute(request.args['q'])", []string{"q > text of runs SQL"}},
		{"schema", "data = OrderSchema().load(request.json)\ndb.session.add(Order(**data))", []string{"* > writes Order | OrderSchema().load(request.json)"}},
		{"server side", "cur.execute('INSERT INTO log (who, ip) VALUES (?, ?)', (g.user.name, request.remote_addr))", nil},
		{"no database", "requests.get(request.args['url'])\ncache.set(request.args['k'], 1)\nseen.add(request.args['k'])\nlogger.info('select %s', request.args['q'])\npool.execute(run, request.args['q'])", nil},
		{"unknown", "cur.execute('INSERT INTO orders (name) VALUES (?)', (slug_of(request.json['name']),))", nil},
		{"parsed", "import json\nbody = json.loads(request.data)\ncur.execute('INSERT INTO orders (name) VALUES (?)', (body['name'].strip(),))", []string{"name > writes orders"}},
	} {
		t.Run(x.name, func(t *testing.T) {
			same(t, flowsOf(t, "py", "POST /orders/<slug>", map[string]string{"a.py": head + indent(x.code) + "\n"}), x.want)
		})
	}
}

func TestFastAPI(t *testing.T) {
	const head = `from fastapi import APIRouter, Query, Depends
from sqlalchemy import text
from pydantic import BaseModel, Field, field_validator

class Kind(str, Enum):
    A = 'a'

class Address(BaseModel):
    city: str

class OrderIn(BaseModel):
    name: str = Field(max_length=100)
    note: str | None = None
    count: int = 1
    kind: Kind
    address: Address
    tags: list[str] = []
    code: str

    @field_validator('code')
    def check(cls, v):
        return v

class Order(Base):
    __tablename__ = 'orders'
    name: Mapped[str]

`
	check := func(name, params, code string, want ...string) {
		t.Run(name, func(t *testing.T) {
			same(t, flowsOf(t, "py", "POST /orders/{slug}", map[string]string{"a.py": head + "@router.post('/orders/{slug}')\nasync def handle(" + params + "):\n" + indent(code) + "\n"}), want)
		})
	}
	const db = "db: AsyncSession = Depends(get_db)"
	check("body", "data: OrderIn, "+db, "db.add(Order(**data.model_dump()))\nawait db.commit()",
		"address.city > writes Order", "code > writes Order | @field_validator('code')", "count (number) > writes Order", "kind (one of a list) > writes Order",
		"name > writes Order | name: str = Field(max_length=100)", "note > writes Order", "tags > writes Order")
	check("field", "slug: str, data: OrderIn, "+db, "await db.execute(text('UPDATE orders SET note = :n WHERE slug = :s'), {'n': data.note, 's': slug})", "note > writes orders", "slug > writes orders by address")
	check("query", "sort: str = 'id', limit: int = Query(10, le=100), "+db, "await db.execute(text(f'SELECT * FROM orders ORDER BY {sort} LIMIT {limit}'))", "sort > text of reads orders", "limit (number) > text of reads orders | Query(10, le=100)")
	check("rules of a value", "q: Annotated[str, Query(pattern='^[a-z]+$')], "+db, "await db.execute(text(f'SELECT * FROM orders ORDER BY {q}'))", "q > text of reads orders | Query(pattern='^[a-z]+$')")
	check("all of them set", "slug: str, data: OrderIn, "+db, "o = await db.get(Order, slug)\nfor k, v in data.model_dump(exclude_unset=True).items():\n    setattr(o, k, v)\nawait db.commit()",
		"slug > reads Order by address",
		"code > writes Order | @field_validator('code')", "count (number) > writes Order", "kind (one of a list) > writes Order",
		"name > writes Order | name: str = Field(max_length=100)", "note > writes Order", "tags > writes Order", "address.city > writes Order")
	check("server side", "user: User = Depends(current_user), "+db, "db.add(Order(name=user.name))")
	check("asyncpg", "slug: str, conn = Depends(get)", "await conn.fetchrow('SELECT * FROM orders WHERE slug = $1', slug)", "slug > reads orders by address")
	check("request", "request: Request, "+db, "body = await request.json()\nawait db.execute(text('INSERT INTO orders (name) VALUES (:n)'), {'n': body['name']})", "name > writes orders")
}

func TestDjango(t *testing.T) {
	const head = "from django.shortcuts import get_object_or_404\nfrom django.db.models import Q\nclass Order(Stamped, models.Model):\n    name = models.CharField(max_length=10)\n\n"
	view := head + "def handle(request, pk, slug):\n"
	for _, x := range []example{
		{"create", "Order.objects.create(name=request.POST['name'], n=int(request.POST.get('n')))", []string{"name > writes Order", "n (number) > writes Order"}},
		{"raw", "Order.objects.raw(\"SELECT * FROM orders WHERE name = '%s'\" % request.GET.get('q'))\nwith connection.cursor() as cursor:\n    cursor.execute('SELECT * FROM orders WHERE name = %s', [request.GET['p']])", []string{"q > text of reads orders", "p > reads orders"}},
		{"filter", "Order.objects.filter(Q(name__icontains=request.GET['q']) | Q(a=1)).exclude(slug=slug)", []string{"q > reads Order", "slug > reads Order by address"}},
		{"saved", "o = get_object_or_404(Order, pk=pk)\no.name = request.POST['name']\no.save()\nn = Order(name=request.POST['other'])\nn.save()", []string{"pk (number) > reads Order by address", "name > writes Order", "other > writes Order"}},
		{"form", "form = OrderForm(request.POST)\nif form.is_valid():\n    Order.objects.create(name=form.cleaned_data['name'])", []string{"name > writes Order | OrderForm(request.POST)"}},
		{"extra", "Order.objects.extra(where=[\"name = '%s'\" % request.GET['q']])", []string{"q > text of reads Order"}},
		{"user", "Order.objects.create(by=request.user, name='x')", nil},
	} {
		t.Run(x.name, func(t *testing.T) {
			same(t, flowsOf(t, "py", "ANY /orders/<int:pk>/<slug>/", map[string]string{"a.py": view + indent(x.code) + "\n"}), x.want)
		})
	}
	t.Run("class", func(t *testing.T) {
		same(t, flowsOf(t, "py", "ANY /x", map[string]string{"a.py": head + "class V(View):\n    SQL = 'SELECT * FROM orders WHERE name = '\n    def handle(self, request):\n        self.find(self.request.GET['q'])\n\n    def find(self, q):\n        connection.cursor().execute(self.SQL + q)\n"}), []string{"q > text of reads orders"})
	})
}

func TestPythonThroughCalls(t *testing.T) {
	same(t, flowsOf(t, "py", "POST /orders", map[string]string{
		"api.py":     "from flask import request\n\ndef handle():\n    data = request.get_json()\n    Service(db).create(data['name'], note=data.get('note'), **data['more'])\n",
		"service.py": "class Service:\n    def __init__(self, db):\n        self.db = db\n\n    def create(self, name, note=None, *, sort='id', **rest):\n        if len(name) > 100:\n            raise ValueError\n        return insert_order(self.db, name=name, note=note)\n",
		"repo.py":    "SQL = 'INSERT INTO orders (name, note) VALUES (?, ?)'\n\ndef insert_order(db, name, note):\n    db.execute(SQL, (name, note))\n",
	}), []string{"name > writes orders | len(name) > 100", "note > writes orders"})
}

func TestPythonMethodsOfClasses(t *testing.T) {
	src := map[string]string{"a.py": `from flask import request
class Order(db.Model):
    name = db.Column(db.String)
    @classmethod
    def called(cls, name):
        return cls.query.filter(cls.name == name).one()
    @classmethod
    def make(cls, name):
        order = cls(name=name)
        db.session.add(order)
        return order
class Repos:
    @property
    def orders(self):
        return Orders()
class Orders:
    def rename(self, name):
        Order.query.update({'name': name})
class Base:
    repos = Repos()

def handle():
    Order.called(request.args['a'])
    Order.make(request.args['b'])
    Repos().orders.rename(request.args['c'])
`}
	same(t, flows(t, "py", src), []string{"a > reads Order", "b > writes Order", "c > writes Order"})
}

func TestPythonLinkedRecords(t *testing.T) {
	src := map[string]string{"a.py": `from flask import request
class Query(db.Model):
    text = db.Column(db.String)
class Chart(db.Model):
    title = db.Column(db.String)
    query_rel = db.relationship(Query)

def handle():
    query = Query(text=request.json['text'])
    chart = Chart(title=request.json['title'], query_rel=query)
    query.chart = chart
    db.session.add(chart)
`}
	same(t, flows(t, "py", src), []string{"title > writes Chart", "text > writes Query"})
}

// A method many classes replace is still the one the call names; that of a mixin is of the
// class it is asked of.
func TestPythonReplacedMethods(t *testing.T) {
	code := `from flask import request
class Finds:
    @classmethod
    def named(cls, name):
        return cls.query.filter(cls.name == name).one()
class Order(Finds, db.Model):
    name = db.Column(db.String)
class Repo:
    def pick(self, name):
        return db.session.query(Order).filter_by(name=name).one()
def handle():
    repo().pick(request.args['a'])
    order = models.Order.named(request.args['b'])
    order.name = request.args['c']
    db.session.add(order)
    db.session.commit()
`
	for i := range 6 {
		code += fmt.Sprintf("class Repo%d(Repo):\n    def pick(self, name):\n        return None\n", i)
	}
	same(t, flows(t, "py", map[string]string{"a.py": code}), []string{"a > reads Order", "b > reads Order", "c > writes Order"})
}

func TestPythonColumnsOfRecords(t *testing.T) {
	src := map[string]string{"a.py": `from flask import request
class Order(db.Model):
    options = db.Column(db.JSON)
    lines = db.relationship("Line")

def handle():
    order = Order.query.get(1)
    order.options.update(request.json['options'])
    order.lines.filter_by(name=request.args['name'])
`}
	same(t, flows(t, "py", src), []string{"name > reads lines"})
}

// Handlers of Flask are often methods of a class, and what they are sent is described by a
// parser.
func TestFlaskClasses(t *testing.T) {
	const head = `from flask import request
from flask_restful import Resource, reqparse
class Order(db.Model):
    name = db.Column(db.String)
rules = reqparse.RequestParser()
rules.add_argument('name', required=True)
rules.add_argument('count', type=int)
rules.add_argument('kind', choices=('a', 'b'), location='args')
class V(Resource):
`
	for _, x := range []example{
		{"path", "    def handle(self, slug, id):\n        cur.execute('SELECT * FROM orders WHERE slug = %s AND id = %s', (slug, id))", []string{"slug > reads orders by address", "id (number) > reads orders by address"}},
		{"json", "    def handle(self):\n        req = request.get_json(True)\n        db.session.add(Order(name=req['name']))", []string{"name > writes Order"}},
		{"parser", "    def handle(self):\n        args = rules.parse_args()\n        db.session.add(Order(name=args['name'], count=args.count, kind=args.get('kind')))",
			[]string{"count (number) > writes Order", "kind (one of a list) > writes Order | rules.add_argument('kind', choices=('a', 'b'), location='args')", "name > writes Order"}},
		{"parser with a function", "    def handle(self):\n        p = reqparse.RequestParser()\n        p.add_argument('name', type=short)\n        db.session.add(Order(**p.parse_args(strict=True)))", []string{"name > writes Order | p.add_argument('name', type=short)"}},
		{"parser of the object", "    def __init__(self):\n        self.rules = reqparse.RequestParser()\n        self.rules.add_argument('name', type=str, dest='title')\n        super().__init__()\n    def handle(self):\n        args = self.rules.parse_args()\n        db.session.add(Order(name=args['title']))", []string{"name > writes Order"}},
		{"parser made elsewhere", "    def handle(self):\n        args = order_rules.parse_args()\n        db.session.add(Order(name=args['name']))", []string{"name > writes Order | order_rules.parse_args()"}},
		{"arguments", "    @blp.arguments(OrderSchema)\n    @blp.arguments(Paging, location='query')\n    def handle(self, data, page, slug):\n        db.session.add(Order(name=data['name'], page=page['n'], by=slug))",
			[]string{"slug > writes Order by address", "name > writes Order | @blp.arguments(OrderSchema)", "n > writes Order | @blp.arguments(Paging, location='query')"}},
		{"named arguments", "    @use_kwargs({'name': fields.Str()})\n    def handle(self, slug, name=None):\n        db.session.add(Order(name=name))", []string{"name > writes Order | @use_kwargs({'name': fields.Str()})"}},
	} {
		t.Run(x.name, func(t *testing.T) {
			same(t, flowsOf(t, "py", "POST /orders POST /orders/<slug>/<int:id>", map[string]string{"a.py": head + x.code + "\n"}), x.want)
		})
	}
}

// Class-based views of Django and its REST framework say with attributes what they work on.
func TestDjangoClasses(t *testing.T) {
	const head = `from django.db import models
class Order(models.Model):
    name = models.CharField(max_length=10)
class OrderSerializer(serializers.ModelSerializer):
    class Meta:
        model = Order
        fields = ['name']
class OtherForm(forms.ModelForm):
    class Meta:
        model = Other
class V(Base):
`
	for _, x := range []example{
		{"list", "    def handle(self):\n        qs = super().get_queryset()\n        return self.queryset.filter(name=self.request.query_params.get('q')).exclude(by=self.kwargs['by'])\n    queryset = Order.objects.all()", []string{"q > reads Order", "by > reads Order by address"}},
		{"queryset of the library", "    model = Order\n    def handle(self):\n        return super().get_queryset().filter(name=self.request.GET['q'])", []string{"q > reads Order"}},
		{"raw", "    def handle(self, request, pk):\n        return Order.objects.raw('SELECT * FROM orders ORDER BY ' + request.GET['sort'])", []string{"sort > text of reads orders"}},
		{"changed", "    queryset = Order.objects.all()\n    def handle(self, request, pk=None):\n        order = self.get_object()\n        order.name = request.data['name']\n        order.save()", []string{"name > writes Order"}},
		{"serializer of the view", "    serializer_class = OrderSerializer\n    def handle(self, request):\n        s = self.get_serializer(data=request.data)\n        s.is_valid(raise_exception=True)\n        s.save(note=request.GET['note'])", []string{"* > writes Order | self.get_serializer(data=request.data)", "note > writes Order"}},
		{"serializer", "    def handle(self, request):\n        s = OrderSerializer(data=request.data)\n        s.is_valid()\n        s.save()", []string{"* > writes Order | OrderSerializer(data=request.data)"}},
	} {
		t.Run(x.name, func(t *testing.T) {
			same(t, flowsOf(t, "py", "POST /orders/<int:pk>/", map[string]string{"a.py": head + x.code + "\n"}), x.want)
		})
	}
}

// Methods that the library calls get what it has checked.
func TestDjangoHooks(t *testing.T) {
	const head = `class OrderForm(forms.ModelForm):
    class Meta:
        model = Order
class OrderSerializer(ModelSerializer):
    class Meta:
        model = Order
class V(Base):
`
	for _, x := range []struct {
		name, handler, code string
		want                []string
	}{
		{"form", "form_valid", "    form_class = OrderForm\n    def form_valid(self, form):\n        Log.objects.create(text=form.cleaned_data['text'])\n        form.save()", []string{"text > writes Log | form_valid(form)", "* > writes Order | form_valid(form)"}},
		{"model of the view", "form_valid", "    model = Order\n    def form_valid(self, form):\n        self.object = form.save()", []string{"* > writes Order | form_valid(form)"}},
		{"form with a save of its own", "form_valid", "    form_class = NoteForm\n    def form_valid(self, form):\n        form.save()\nclass NoteForm(forms.Form):\n    text = forms.CharField()\n    def save(self):\n        Note.objects.create(text=self.cleaned_data['text'])", []string{"text > writes Note | form_valid(form)"}},
		{"serializer", "perform_create", "    serializer_class = OrderSerializer\n    def perform_create(self, serializer):\n        serializer.save(owner=self.request.user, note=self.request.query_params['note'])", []string{"* > writes Order | perform_create(serializer)", "note > writes Order"}},
		{"unknown model", "perform_update", "    def perform_update(self, serializer):\n        serializer.save()", []string{"* > writes a table | perform_update(serializer)"}},
	} {
		t.Run(x.name, func(t *testing.T) {
			same(t, flowsFrom(t, "py", "POST /orders/", x.handler, map[string]string{"a.py": head + x.code + "\n"}), x.want)
		})
	}
}
