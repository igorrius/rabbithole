package linked

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/lang"
	"github.com/igorrius/rabbithole/internal/modules"
	"github.com/igorrius/rabbithole/internal/tools"
)

// inputsOf returns the flows and the markers of a change of all lines.
func inputsOf(t *testing.T, name, program string, src files) (flows, markers []string) {
	t.Helper()
	l, _ := lang.Of(name)
	home := os.Getenv("RABBITHOLE_HOME")
	if _, err := tools.Find(t.Context(), l.Server.Tool, home, program, ""); err != nil {
		t.Skipf("the server is not there: %v", err)
	}
	a := New(l, Config{Home: home, CacheDir: t.TempDir(), Program: program, Modules: modules.Builtin(), Warn: func(err error) { t.Error(err) }})
	for _, m := range marked(t, a, versions{files: src, old: files{}}) {
		if strings.HasPrefix(m, "input ") {
			markers = append(markers, m)
		}
	}
	if !a.Traces() {
		t.Error("nothing is followed")
	}
	for _, f := range a.Flows() {
		var steps []string
		for _, s := range f.Steps {
			steps = append(steps, fmt.Sprintf("%s:%d", lastName(string(s.Symbol)[strings.IndexByte(string(s.Symbol), '#')+1:]), s.Line))
		}
		text := fmt.Sprintf("%s: %s > %s [%s]", f.Entry[strings.IndexByte(string(f.Entry), '#'):], f.Value, f.SQL, strings.Join(steps, " "))
		for _, c := range f.Checks {
			text += " | " + c.Text
		}
		flows = append(flows, text)
	}
	return flows, markers
}

// Without its server nothing is known of calls, so no flows mean nothing.
func TestTracesOnlyWithCalls(t *testing.T) {
	ts, _ := lang.Of("a.ts")
	ts.Server.Tool.Command = "no-such-program"
	ts.Server.Tool.ID = "none"
	a := New(ts, Config{Home: t.TempDir(), CacheDir: t.TempDir()})
	t.Cleanup(a.Close)
	if _, err := a.Load(t.Context(), files{"a.ts": "export const a = 1;\n"}, nil); err != nil {
		t.Fatal(err)
	}
	if a.Traces() {
		t.Error("it cannot tell")
	}
}

func TestInputTypeScript(t *testing.T) {
	flows, markers := inputsOf(t, "a.ts", os.Getenv("RABBITHOLE_TSC"), files{
		"tsconfig.json": `{"compilerOptions": {"strict": false}}`,
		"src/server.ts": `import express from "express";
import { Orders } from "./orders";
import { list } from "./list";

const app = express();
const orders = new Orders(null);
app.post("/orders", wrap(async (req: any, res: any) => {
  await orders.create(req.body.name, req.body.note);
}));
app.get("/orders", list);
app.put("/orders/:id", validate(order), async (req: any, res: any) => {
  await orders.create(req.body.name, "");
});
`,
		"src/list.ts": "import { db } from \"./db\";\n\nexport async function list(req: any, res: any) {\n  res.json(await db.query(`SELECT * FROM orders ORDER BY ${req.query.sort}`));\n}\n",
		"src/db.ts":   "export const db: any = null;\n",
		"src/orders.ts": `export class Orders {
  constructor(private db: any) {}

  async create(name: string, note: string) {
    if (name.length > 100) throw new Error("too long");
    await this.db.query("INSERT INTO orders (name, note) VALUES ($1, $2)", [name, note]);
  }
}
`,
	})
	want := []string{
		"#$POST /orders: name > writes orders [$POST /orders:8 create:6] | name.length > 100",
		"#$POST /orders: note > writes orders [$POST /orders:8 create:6]",
		"#$PUT /orders/:id: name > writes orders [$PUT /orders/:id:12 create:6] | name.length > 100",
		"#list: sort > reads orders [list:4]",
	}
	slices.Sort(flows)
	if !slices.Equal(flows, want) {
		t.Errorf("%s", strings.Join(flows, "\n"))
	}
	if len(markers) != 2 || !strings.Contains(markers[0], "list.ts:4 `sort` from the request becomes a part of the SQL text") || !strings.Contains(markers[1], "server.ts:8 `note` from the request: the code writes orders") {
		t.Errorf("%s", strings.Join(markers, "\n"))
	}
}

func TestInputPHP(t *testing.T) {
	flows, markers := inputsOf(t, "a.php", os.Getenv("RABBITHOLE_PHPANTOM"), files{
		"composer.json":  `{"autoload": {"psr-4": {"App\\": "app/"}}}`,
		"routes/web.php": "<?php\nuse App\\OrderController;\nuse Illuminate\\Support\\Facades\\Route;\n\nRoute::post('/orders', [OrderController::class, 'store']);\nRoute::get('/orders', [OrderController::class, 'index']);\n",
		"app/OrderController.php": `<?php
namespace App;

use Illuminate\Http\Request;

class OrderController
{
    public function __construct(private Orders $orders) {}

    public function store(StoreOrder $request)
    {
        $this->orders->create($request->name, $request->note);
    }

    public function index(Request $request)
    {
        return $this->orders->sorted($request->query('sort', 'id'));
    }
}
`,
		"app/StoreOrder.php": "<?php\nnamespace App;\n\nuse Illuminate\\Foundation\\Http\\FormRequest;\n\nclass StoreOrder extends FormRequest\n{\n    public function rules()\n    {\n        return ['name' => 'required|max:100'];\n    }\n}\n",
		"app/Order.php":      "<?php\nnamespace App;\n\nuse Illuminate\\Database\\Eloquent\\Model;\n\nclass Order extends Model\n{\n}\n",
		"app/Orders.php": `<?php
namespace App;

use Illuminate\Support\Facades\DB;

class Orders
{
    public function create(string $name, string $note): Order
    {
        return Order::create(['name' => $name, 'note' => $note]);
    }

    public function sorted(string $by): array
    {
        return DB::select("SELECT * FROM orders ORDER BY $by");
    }
}
`,
	})
	want := []string{
		"#OrderController.index: sort > reads orders [index:17 sorted:15]",
		"#OrderController.store: name > writes Order [store:12 create:10] | 'name' => 'required|max:100'",
		"#OrderController.store: note > writes Order [store:12 create:10]",
	}
	slices.Sort(flows)
	if !slices.Equal(flows, want) {
		t.Errorf("%s", strings.Join(flows, "\n"))
	}
	if len(markers) != 2 || !strings.Contains(markers[0], "OrderController.php:12 `note` from the request: the code writes Order") || !strings.Contains(markers[1], "Orders.php:15 `sort` from the request becomes a part of the SQL text") {
		t.Errorf("%s", strings.Join(markers, "\n"))
	}
}
