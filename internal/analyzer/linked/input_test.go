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
	ts := withoutProgram("a.ts")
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

func compareFlows(t *testing.T, flows, markers, want, marks []string) {
	t.Helper()
	slices.Sort(flows)
	if !slices.Equal(flows, want) {
		t.Errorf("%s", strings.Join(flows, "\n"))
	}
	if len(markers) != len(marks) {
		t.Fatalf("%s", strings.Join(markers, "\n"))
	}
	for i, m := range marks {
		if !strings.Contains(markers[i], m) {
			t.Errorf("%s", markers[i])
		}
	}
}

func TestInputPython(t *testing.T) {
	flows, markers := inputsOf(t, "a.py", "", files{
		"shop/__init__.py": "",
		"shop/web.py": `from fastapi import APIRouter
from shop.models import NewOrder
from shop.orders import Orders

router = APIRouter()
orders = Orders()


@router.post("/orders")
def store(order: NewOrder):
    return orders.create(order.name, order.note)


@router.get("/orders")
def index(sort: str = "id"):
    return orders.sorted(sort)
`,
		"shop/models.py": "from pydantic import BaseModel, Field\n\n\nclass NewOrder(BaseModel):\n    name: str = Field(max_length=100)\n    note: str\n",
		"shop/orders.py": `from shop.db import cursor


class Orders:
    def create(self, name: str, note: str) -> None:
        cursor.execute("INSERT INTO orders (name, note) VALUES (%s, %s)", (name, note))

    def sorted(self, by: str) -> None:
        cursor.execute(f"SELECT * FROM orders ORDER BY {by}")
`,
		"shop/db.py": "cursor = None\n",
	})
	compareFlows(t, flows, markers, []string{
		"#index: sort > reads orders [index:15 index:16 sorted:9]",
		"#store: name > writes orders [store:10 store:11 create:6] | name: str = Field(max_length=100)",
		"#store: note > writes orders [store:10 store:11 create:6]",
	}, []string{"orders.py:9 `sort` from the request becomes a part of the SQL text", "web.py:10 `note` from the request: the code writes orders"})
}

func TestInputJava(t *testing.T) {
	const at = "src/main/java/shop/"
	flows, markers := inputsOf(t, "A.java", "", files{
		"pom.xml": "<project><modelVersion>4.0.0</modelVersion><groupId>shop</groupId><artifactId>shop</artifactId><version>1</version></project>",
		at + "OrderController.java": `package shop;

import org.springframework.web.bind.annotation.*;
import jakarta.validation.Valid;

@RestController
@RequestMapping("/orders")
public class OrderController {
    private final Orders orders;

    OrderController(Orders orders) { this.orders = orders; }

    @PostMapping
    public void store(@Valid @RequestBody NewOrder order) {
        orders.create(order.name(), order.getNote());
    }

    @GetMapping
    public Object index(@RequestParam String sort) {
        return orders.sorted(sort);
    }
}
`,
		at + "NewOrder.java": "package shop;\n\nimport jakarta.validation.constraints.Size;\n\npublic class NewOrder {\n    @Size(max = 100) private String name;\n    private String note;\n    public String name() { return name; }\n    public String getNote() { return note; }\n}\n",
		at + "Orders.java":   "package shop;\n\npublic interface Orders {\n    void create(String name, String note);\n    Object sorted(String by);\n}\n",
		at + "JdbcOrders.java": `package shop;

import org.springframework.jdbc.core.JdbcTemplate;

public class JdbcOrders implements Orders {
    private final JdbcTemplate jdbc;

    JdbcOrders(JdbcTemplate jdbc) { this.jdbc = jdbc; }

    @Override
    public void create(String name, String note) {
        jdbc.update("INSERT INTO orders (name, note) VALUES (?, ?)", name, note);
    }

    @Override
    public Object sorted(String by) {
        return jdbc.queryForList("SELECT * FROM orders ORDER BY " + by);
    }
}
`,
	})
	compareFlows(t, flows, markers, []string{
		"#OrderController.index: sort > reads orders [index:19 index:20 sorted:17]",
		"#OrderController.store: name > writes orders [store:14 store:15 create:12] | @Size(max = 100)",
		"#OrderController.store: note > writes orders [store:14 store:15 create:12]",
	}, []string{"JdbcOrders.java:17 `sort` from the request becomes a part of the SQL text", "OrderController.java:14 `note` from the request: the code writes orders"})
}

func TestInputCSharp(t *testing.T) {
	flows, markers := inputsOf(t, "A.cs", os.Getenv("RABBITHOLE_ROSLYN"), files{
		"Shop.csproj": `<Project Sdk="Microsoft.NET.Sdk.Web"><PropertyGroup><TargetFramework>net10.0</TargetFramework><ImplicitUsings>enable</ImplicitUsings></PropertyGroup></Project>`,
		"OrdersController.cs": `using Microsoft.AspNetCore.Mvc;

namespace Shop;

[Route("orders")]
public class OrdersController(IOrders orders) : ControllerBase
{
    [HttpPost("")]
    public void Store([FromBody] NewOrder order)
    {
        orders.Create(order);
    }

    [HttpGet("")]
    public void Index(string sort) => orders.Sorted(sort);
}
`,
		"Program.cs":  "using Shop;\n\nvar app = WebApplication.CreateBuilder(args).Build();\napp.MapDelete(\"/orders\", (string name, IOrders orders) => orders.Forget(name));\napp.Run();\n",
		"NewOrder.cs": "using System.ComponentModel.DataAnnotations;\n\nnamespace Shop;\n\npublic class NewOrder\n{\n    [StringLength(100)] public string Name { get; set; } = \"\";\n    public string Note { get; set; } = \"\";\n}\n",
		"Orders.cs": `using System.Data.Common;

namespace Shop;

public interface IOrders
{
    void Create(NewOrder order);
    void Sorted(string by);
    void Forget(string name);
}

public class Orders(DbConnection db) : IOrders
{
    public void Create(NewOrder order) => db.Execute("INSERT INTO orders (name, note) VALUES (@Name, @Note)", order);

    public void Sorted(string by)
    {
        using var cmd = db.CreateCommand();
        cmd.CommandText = $"SELECT * FROM orders ORDER BY {by}";
        cmd.ExecuteReader();
    }

    public void Forget(string name) => db.Execute($"DELETE FROM orders WHERE name = '{name}'");
}
`,
	})
	compareFlows(t, flows, markers, []string{
		"#$DELETE /orders: name > writes orders [$DELETE /orders:4 Forget:23]",
		"#OrdersController.Index: sort > reads orders [Index:15 Sorted:19]",
		"#OrdersController.Store: Name > writes orders [Store:9 Store:11 Create:14] | StringLength(100)",
		"#OrdersController.Store: Note > writes orders [Store:9 Store:11 Create:14]",
	}, []string{"Orders.cs:19 `sort` from the request becomes a part of the SQL text", "Orders.cs:23 `name` from the request becomes a part of the SQL text", "OrdersController.cs:9 `Note` from the request: the code writes orders"})
}
