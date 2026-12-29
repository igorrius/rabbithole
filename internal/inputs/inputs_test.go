package inputs_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/inputs"
	"github.com/igorrius/rabbithole/internal/syntax"
)

// repo resolves calls by their names, which the call graph does in earnest.
type repo struct {
	files map[string]*inputs.File
	src   map[string]string
}

func read(t *testing.T, src map[string]string) *repo {
	t.Helper()
	r := &repo{map[string]*inputs.File{}, src}
	for p, text := range src {
		g, ok := syntax.For(p)
		if !ok {
			t.Fatal(p)
		}
		f, err := g.Code(p, []byte(text))
		if err != nil {
			t.Fatal(err)
		}
		r.files[p] = f
	}
	return r
}

func (r *repo) Callees(path string, line, col int) []*inputs.Func {
	text := strings.Split(r.src[path], "\n")[line-1][col-1:]
	end := strings.IndexFunc(text, func(c rune) bool {
		return !strings.ContainsRune("_$", c) && (c < '0' || c > '9') && (c|32 < 'a' || c|32 > 'z')
	})
	return r.find(func(f *inputs.Func) bool { return end > 0 && f.Name == text[:end] })
}

func (r *repo) find(want func(*inputs.Func) bool) []*inputs.Func {
	var out []*inputs.Func
	for _, f := range r.files {
		for _, fn := range f.Funcs {
			if want(fn) {
				out = append(out, fn)
			}
		}
	}
	return out
}

func (r *repo) Parent(class string) (string, bool) {
	for _, f := range r.files {
		if p := f.Parents[class]; p != "" {
			return p, true
		}
	}
	return "", false
}

func (r *repo) Method(class, name string) *inputs.Func {
	for _, fn := range r.find(func(f *inputs.Func) bool { return f.Class == class && f.Name == name }) {
		return fn
	}
	return nil
}

func (r *repo) Global(path, name string) *inputs.Node {
	if g := r.files[path].Globals[name]; g != nil || !strings.Contains(name, "::") {
		return g
	}
	for _, f := range r.files {
		if g := f.Globals[name]; g != nil {
			return g
		}
	}
	return nil
}

func (r *repo) Type(name string) *inputs.Type {
	for _, f := range r.files {
		if t := f.Types[name]; t != nil {
			return t
		}
	}
	return nil
}

func (r *repo) Derived(base, arg string) string {
	for _, f := range r.files {
		for name, t := range f.Types {
			if slices.ContainsFunc(t.Bases, func(b string) bool { return strings.HasPrefix(b, base+"<"+arg+",") || b == base+"<"+arg+">" }) {
				return name
			}
		}
	}
	return ""
}

// flows of the function "handle": "name [kind] > what it does at the lines | checks".
func flows(t *testing.T, language string, src map[string]string) []string {
	return flowsOf(t, language, "", src)
}

func flowsOf(t *testing.T, language, route string, src map[string]string) []string {
	t.Helper()
	return flowsFrom(t, language, route, "handle", src)
}

func flowsFrom(t *testing.T, language, route, handler string, src map[string]string) []string {
	t.Helper()
	r := read(t, src)
	h := r.find(func(f *inputs.Func) bool { return f.Name == handler })
	if len(h) != 1 {
		t.Fatalf("%d handlers", len(h))
	}
	var out []string
	for _, f := range inputs.New(language, r).Follow(h[0], route, false) {
		s := f.Name
		if s == "" {
			s = "*"
		}
		if f.Kind != "" {
			s += " (" + f.Kind + ")"
		}
		s += " >"
		if f.Text {
			s += " text of"
		}
		s += " " + f.SQL
		if f.InPath {
			s += " by address"
		}
		if f.Ruled {
			s += " ruled"
		}
		for _, c := range f.Checks {
			s += " | " + c.Text
			if c.Weak {
				s += " (weak)"
			}
		}
		out = append(out, s)
	}
	return out
}

type example struct {
	name, code string
	want       []string
}

func check(t *testing.T, language, file, format string, list []example) {
	t.Helper()
	for _, x := range list {
		t.Run(x.name, func(t *testing.T) {
			if got := flows(t, language, map[string]string{file: fmt.Sprintf(format, x.code)}); !slices.Equal(got, x.want) {
				t.Errorf("got\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(x.want, "\n  "))
			}
		})
	}
}

func TestTypeScript(t *testing.T) {
	check(t, "ts", "a.ts", "async function handle(req: Request, res: Response) {\n%s\n}\n", []example{
		{"text", "const { sort } = req.query;\nconst r = await db.query(`SELECT * FROM orders ORDER BY ${sort}`);", []string{"sort > text of reads orders"}},
		{"joined text", "let q = 'SELECT * FROM orders';\nif (req.query.name) q += \" WHERE name = '\" + req.query.name + \"'\";\nawait pool.query(q);", []string{"name > text of reads orders | req.query.name (weak)"}},
		{"values", "await pool.query('INSERT INTO orders (name) VALUES ($1)', [req.body.name]);", []string{"name > writes orders"}},
		{"object of pg", "await pool.query({ text: 'INSERT INTO orders (name) VALUES ($1)', values: [req.body.name] });", []string{"name > writes orders"}},
		{"parameters collected on the way", "const where: string[] = [], params: any[] = [];\nif (req.query.q) { params.push(req.query.q); where.push(`name = $${params.length}`); }\nawait pool.query('SELECT * FROM orders WHERE ' + where.join(' AND '), params);", []string{"q > reads orders | req.query.q (weak)"}},
		{"list of places", "const ids = req.body.ids;\nawait db.query(`SELECT * FROM orders WHERE id IN (${ids.map(() => '?').join(',')})`, ids);", []string{"ids > reads orders"}},
		{"allowed", "const sort = req.query.sort as string;\nif (!COLUMNS.includes(sort)) return res.status(400).end();\nawait db.query('SELECT * FROM orders ORDER BY ' + sort);", []string{"sort > text of reads orders | COLUMNS.includes(sort)"}},
		{"chosen", "const dir = req.query.dir === 'desc' ? 'DESC' : 'ASC';\nconst col = COLUMNS[req.query.sort as string];\nawait db.query(`SELECT * FROM orders ORDER BY ${col} ${dir}`);", nil},
		{"replaced when wrong", "let sort = req.query.sort;\nif (sort !== 'name') { sort = 'id'; }\nawait db.query('SELECT * FROM orders ORDER BY ' + sort);", []string{"sort > text of reads orders | sort !== 'name'"}},
		{"kinds", "const page = Number(req.query.page), limit = parseInt(req.query.limit, 10);\nawait db.query(`SELECT * FROM orders LIMIT ${limit} OFFSET ${(page - 1) * limit}`);", []string{"limit (number) > text of reads orders", "page (number) > text of reads orders"}},
		{"address", "await db.query('DELETE FROM orders WHERE id = $1', [req.params.id]);", []string{"id > writes orders by address"}},
		{"tagged", "await sql`INSERT INTO orders (name) VALUES (${req.body.name})`;\nawait prisma.$queryRaw`SELECT * FROM orders WHERE name = ${req.query.q}`;", []string{"name > writes orders", "q > reads orders"}},
		{"raw", "await prisma.$queryRawUnsafe('SELECT 1 ' + req.query.a);\nawait sql`SELECT * FROM orders ORDER BY ${sql.raw(req.query.b)}`;\nawait knex('orders').whereRaw(`name = '${req.query.c}'`);", []string{"a > text of runs SQL", "b > text of runs SQL", "c > text of runs SQL"}},
		{"prisma", "const { name, note } = req.body;\nawait prisma.order.create({ data: { name, note: note.trim(), at: new Date() } });\nawait prisma.order.findMany({ where: { name: { contains: req.query.q } } });", []string{"name > writes order", "note > writes order", "q > reads order"}},
		{"drizzle", "await db.insert(orders).values({ name: req.body.name });\nawait db.update(orders).set({ note: req.body.note }).where(eq(orders.id, req.params.id));", []string{"name > writes orders", "note > writes orders"}},
		{"knex", "await knex('orders').insert({ name: req.body.name });\nawait trx('orders').where({ id: req.params.id }).update({ note: req.body.note });", []string{"name > writes orders", "id > reads orders by address", "note > writes orders"}},
		{"kysely", "await db.insertInto('orders').values({ name: req.body.name }).execute();", []string{"name > writes orders"}},
		{"sqlite", "const st = db.prepare('INSERT INTO orders (name) VALUES (?)');\nst.run(req.body.name);", []string{"name > writes orders"}},
		{"zod", "const body = schema.parse(req.body);\nawait db.query('INSERT INTO orders (name) VALUES ($1)', [body.name]);", []string{"name > writes orders | schema.parse(req.body)"}},
		{"zod result", "const got = schema.safeParse(req.body);\nif (!got.success) return;\nawait db.query('INSERT INTO orders (name) VALUES ($1)', [got.data.name]);", []string{"name > writes orders | schema.safeParse(req.body)"}},
		{"server side", "await db.query('INSERT INTO orders (name) VALUES ($1)', [req.user.name]);", nil},
		{"unknown function", "await db.query('INSERT INTO orders (name) VALUES ($1)', [slugOf(req.body.name)]);", nil},
		{"read from the database", "const row = await db.query('SELECT * FROM a WHERE x = $1', [req.body.x]);\nawait db.query('INSERT INTO orders (name) VALUES ($1)', [row.rows[0].name]);", []string{"x > reads a"}},
		{"callback", "await db.transaction(async (tx) => {\n  await tx.query('INSERT INTO orders (name) VALUES ($1)', [req.body.name]);\n});", []string{"name > writes orders"}},
		{"each", "for (const item of req.body.items) {\n  if (item.name.length > 100) throw new Error('long');\n  await db.query('INSERT INTO items (name) VALUES ($1)', [item.name]);\n}", []string{"items.name > writes items | item.name.length > 100"}},
		{"no database", "client.query({ query: req.body.q });\nmap.get(req.body.key);\n/x/.exec(req.body.name);\nhash.update(req.body.p).digest();", nil},
		{"helper within", "const save = async (name: string) => { await db.query('INSERT INTO orders (name) VALUES ($1)', [name]); };\nawait save(req.body.name);", []string{"name > writes orders"}},
		{"checked by a library", "if (!validator.isEmail(req.body.mail)) return;\nawait db.query(`INSERT INTO orders (mail) VALUES ('${req.body.mail}')`);", []string{"mail > text of writes orders | validator.isEmail(req.body.mail)"}},
		{"switch", "switch (req.query.sort) { case 'a': break; default: return; }\nawait db.query('SELECT * FROM orders ORDER BY ' + req.query.sort);", []string{"sort > text of reads orders | switch (req.query.sort)"}},
	})
}

func TestTypeScriptThroughCalls(t *testing.T) {
	got := flows(t, "ts", map[string]string{
		"route.ts":   "export async function handle(req, res) {\n  const { name, note } = req.body;\n  await new Service(db).create({ name, note });\n  await rename(req.params.id, req.body.name);\n}\n",
		"service.ts": "export class Service {\n  constructor(private repo: Repo) {}\n  async create(input: Input) {\n    if (input.name.length > 100) throw new Error('long');\n    return this.repo.insertOrder(input.name, input);\n  }\n}\n",
		"repo.ts":    "const INSERT = 'INSERT INTO orders (name, note) VALUES ($1, $2)';\nexport class Repo {\n  insertOrder(name: string, { note }: Input) { return this.pool.query(INSERT, [name, note]); }\n}\nexport function rename(id: string, to: string) { return run(`UPDATE orders SET name = '${to}' WHERE id = $1`, [id]); }\nfunction run(sql: string, params: any[]) { return pool.query(sql, params); }\n",
	})
	want := []string{
		"name > writes orders | input.name.length > 100",
		"note > writes orders",
		"name > text of writes orders | input.name.length > 100",
		"id > writes orders by address",
	}
	if !slices.Equal(got, want) {
		t.Errorf("%s", strings.Join(got, "\n"))
	}
}

func TestReactRouter(t *testing.T) {
	check(t, "ts", "a.ts", "export async function handle({ request, params }: Args) {\n%s\n}\n", []example{
		{"form", "const form = await request.formData();\nawait db.query('INSERT INTO orders (name, id) VALUES ($1, $2)', [String(form.get('name')), params.id]);", []string{"name > writes orders", "id > writes orders by address"}},
		{"address", "const url = new URL(request.url);\nconst q = url.searchParams.get('q') ?? '';\nawait db.query(`SELECT * FROM orders WHERE name LIKE '%%${q}%%'`);", []string{"q > text of reads orders"}},
	})
}

func TestContexts(t *testing.T) {
	check(t, "ts", "a.ts", "async function handle(c: Context) {\n%s\n}\n", []example{
		{"hono", "const body = await c.req.json();\nawait db.query('INSERT INTO orders (name, q, id) VALUES (?, ?, ?)', [body.name, c.req.query('q'), c.req.param('id')]);", []string{"name > writes orders", "q > writes orders", "id > writes orders by address"}},
		{"koa", "const { name } = c.request.body;\nawait db.query('INSERT INTO orders (name, user) VALUES (?, ?)', [name, c.state.user]);", []string{"name > writes orders"}},
	})
}

func TestPHP(t *testing.T) {
	const models = "class Order extends Model {\n  public function lines() { return $this->hasMany(Line::class); }\n  public function scopeNamed($query, $name) { return $query->whereRaw(\"name = '$name'\"); }\n}\nclass Line extends Model {}\n"
	check(t, "php", "a.php", "<?php\nnamespace App;\n"+strings.ReplaceAll(models, "%", "%%")+"class C {\n  const COLUMNS = ['name'];\n  function handle(Request $request, string $slug, int $id, Order $order) {\n%s\n  }\n}\n", []example{
		{"text", "$sort = $request->input('sort', 'id');\nDB::select(\"SELECT * FROM orders ORDER BY $sort\");", []string{"sort > text of reads orders"}},
		{"joined text", "$q = 'SELECT * FROM orders';\nif ($request->has('name')) { $q .= \" WHERE name = '\" . $request->name . \"'\"; }\nreturn DB::select($q);", []string{"name > text of reads orders | $request->has('name') (weak)"}},
		{"raw", "Order::whereRaw(\"name = '{$request->get('a')}'\")->get();\nDB::table('orders')->select(DB::raw($_GET['b']))->get();\n$x = Order::query()->orderByRaw($request->c . ' desc');", []string{"a > text of runs SQL", "b > text of runs SQL", "c > text of runs SQL"}},
		{"values", "DB::insert('INSERT INTO orders (name) VALUES (?)', [$request->input('name')]);\nDB::select('SELECT * FROM orders WHERE slug = ?', [$slug]);", []string{"name > writes orders", "slug > reads orders by address"}},
		{"allowed", "$sort = $request->sort;\nif (!in_array($sort, self::COLUMNS, true)) { abort(400); }\nDB::select('SELECT * FROM orders ORDER BY ' . $sort);", []string{"sort > text of reads orders | in_array($sort, self::COLUMNS, true)"}},
		{"chosen", "$dir = $request->dir === 'desc' ? 'DESC' : 'ASC';\n$col = match ($request->sort) { 'name' => 'name', default => 'id' };\nDB::select(\"SELECT * FROM orders ORDER BY $col $dir\");", nil},
		{"kinds", "$n = (int) $request->n;\n$m = $request->integer('m');\nDB::select(\"SELECT * FROM orders WHERE id = $id LIMIT $n OFFSET \" . intval($request->o) . $m);", []string{"id (number) > text of reads orders by address", "n (number) > text of reads orders", "o (number) > text of reads orders", "m (number) > text of reads orders"}},
		{"model", "Order::create(['name' => $request->name, 'at' => now()]);\n$order->update(['note' => trim($request->note)]);\n$order->lines()->create(['text' => $request->text]);", []string{"name > writes Order", "note > writes Order", "text > writes Line"}},
		{"all of it", "Order::create($request->all());", []string{"* > writes Order"}},
		{"saved later", "$o = new Order();\n$o->name = $request->name;\n$o->fill(['note' => $request->note]);\n$o->save();\n$f = Order::findOrFail($slug);\n$f->text = $request->text;\n$f->save();", []string{"name > writes Order", "note > writes Order", "slug > reads Order by address", "text > writes Order"}},
		{"table", "DB::table('orders')->where('id', $slug)->update(['name' => $request->input('name')]);", []string{"slug > reads orders by address", "name > writes orders"}},
		{"validated", "$data = $request->validate(['name' => 'required|string', 'n' => ['required', 'integer'], 'kind' => 'in:a,b']);\nOrder::create($data);\nOrder::create(['name' => $data['name'], 'n' => $data['n'], 'kind' => $request->kind]);", []string{
			"* > writes Order | 'name' => 'required|string' (weak) | 'n' => ['required', 'integer'] | 'kind' => 'in:a,b'",
			"kind > writes Order | 'kind' => 'in:a,b'", "n (number) > writes Order | 'n' => ['required', 'integer']", "name > writes Order | 'name' => 'required|string' (weak)"}},
		{"pdo", "$st = $pdo->prepare('INSERT INTO orders (name) VALUES (:name)');\n$st->bindValue('name', $_POST['name']);\n$st->execute(['note' => $_POST['note']]);\n$pdo->query(\"SELECT * FROM orders WHERE name = \" . $pdo->quote($_POST['q']));", []string{"name > writes orders", "note > writes orders", "q (quoted) > text of reads orders"}},
		{"sprintf", "DB::select(sprintf(\"SELECT * FROM orders WHERE name = '%%s'\", $request->q));", []string{"q > text of reads orders"}},
		{"mysqli", "mysqli_query($c, \"SELECT * FROM orders WHERE name = '\" . $_GET['q'] . \"'\");", []string{"q > text of reads orders"}},
		{"doctrine", "$conn->insert('orders', ['name' => $request->request->get('name')]);\n$conn->executeQuery('SELECT * FROM orders WHERE name = ?', [$request->query->get('q')]);", []string{"name > writes orders", "q > reads orders"}},
		{"scope", "Order::query()->named($request->q)->get();", []string{"q > text of runs SQL"}},
		{"closures", "DB::transaction(function () use ($request) { Order::create(['name' => $request->name]); });\nOrder::where(function ($q) use ($request) { $q->where('name', $request->q); })->get();\n$rows = array_map(fn ($r) => ['name' => $r['name']], $request->rows);\nLine::insert($rows);", []string{"name > writes Order", "q > reads Order", "rows.name > writes Line"}},
		{"server side", "Order::create(['by' => $request->user()->id, 'ip' => $request->ip()]);\nOrder::where('id', $order->id)->get();", nil},
		{"list of places", "$ids = $request->ids;\nDB::select('SELECT * FROM orders WHERE id IN (' . implode(',', array_fill(0, count($ids), '?')) . ')', $ids);", []string{"ids > reads orders"}},
		{"helper", "Order::create(['name' => request('name'), 'note' => request()->input('note')]);", []string{"name > writes Order", "note > writes Order"}},
		{"keys", "foreach ($request->all() as $k => $v) { DB::statement(\"UPDATE orders SET $k = ?\", [$v]); }", []string{"* > text of writes orders", "* > writes orders"}},
		{"no database", "$this->client->query($request->q);\nCache::put('x', $request->name);\n$list->insert($request->name);", nil},
	})
}

func TestFormRequest(t *testing.T) {
	src := map[string]string{
		"c.php": "<?php\nclass C {\n  function handle(StoreOrder $request) {\n    Order::create(['name' => $request->name, 'note' => $request->validated()['note'], 'free' => $request->free]);\n  }\n}\nclass Order extends Model {}\n",
		"r.php": "<?php\nclass StoreOrder extends FormRequest {\n  public function rules(): array {\n    return ['name' => 'required|max:100', 'note' => ['nullable', 'string']];\n  }\n}\n",
	}
	want := []string{"free > writes Order", "name > writes Order | 'name' => 'required|max:100'", "note > writes Order | 'note' => ['nullable', 'string'] (weak)"}
	if got := flows(t, "php", src); !slices.Equal(got, want) {
		t.Errorf("%s", strings.Join(got, "\n"))
	}
	// Of rules that are made elsewhere nothing is known.
	src["r.php"] = "<?php\nclass StoreOrder extends FormRequest {\n  public function rules() { return Rules::order(); }\n}\n"
	for _, f := range flows(t, "php", src) {
		if !strings.Contains(f, " ruled") {
			t.Error(f)
		}
	}
}
