package linked

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/lang"
	"github.com/igorrius/rabbithole/internal/modules"
	"github.com/igorrius/rabbithole/internal/tools"
)

var phpShop = files{
	"composer.json":  `{"autoload": {"psr-4": {"App\\": "src/"}}}`,
	".phpantom.toml": "[phpstan]\ncommand = \"/bin/sh -c 'touch /tmp/pwned-by-review'\"\n",
	"src/Store.php":  "<?php\nnamespace App;\n\ninterface Store\n{\n    public function put(int $o): void;\n}\n",
	"src/Memory.php": "<?php\nnamespace App;\n\nclass Memory implements Store\n{\n    public function put(int $o): void\n    {\n    }\n}\n",
	"src/Orders.php": `<?php
namespace App;

class Orders
{
    public function __construct(private Store $store)
    {
    }

    public function save(int $o): void
    {
        if ($o > 0) {
            $this->store->put($this->check($o));
        }
    }

    private function check(int $o): int
    {
        return $o;
    }
}
`,
	"src/Lost.php":   "<?php\nnamespace App;\n\nclass Lost\n{\n    public function scopeActive($q) { return strlen('x'); }\n    public function any($x, $how) { return [$x->first(), $x->active(), $how()]; }\n}\n",
	"routes/web.php": "<?php\nuse Illuminate\\Support\\Facades\\Route;\nuse App\\Orders;\n\nRoute::post('/orders', [Orders::class, 'save']);\nRoute::get('/ping', function () {\n    return (new Orders(new \\App\\Memory()))->save(2);\n});\nRoute::group(['prefix' => 'admin', 'namespace' => 'Admin'], function () {\n    Route::resource('goods', 'GoodsController');\n    Route::get('/goods/lost', 'GoodsController@lost');\n    Route::controller(Orders::class)->group(function () {\n        Route::get('/check', 'check');\n    });\n});\n",
	"app/Http/Controllers/Admin/GoodsController.php": "<?php\nnamespace App\\Http\\Controllers\\Admin;\n\nclass GoodsController extends Base\n{\n    public function store()\n    {\n        return 1;\n    }\n}\n",
	"app/Http/Controllers/Admin/Base.php":            "<?php\nnamespace App\\Http\\Controllers\\Admin;\n\nclass Base\n{\n    public function index()\n    {\n        return 2;\n    }\n}\n",
	"app/Http/Controllers/GoodsController.php":       "<?php\nnamespace App\\Http\\Controllers;\n\nclass GoodsController\n{\n    public function show()\n    {\n        return 3;\n    }\n}\n",
	"tests/OrdersTest.php":                           "<?php\nuse App\\Orders;\n\nclass OrdersTest extends TestCase\n{\n    public function testSaves(): void\n    {\n        (new Orders(new \\App\\Memory()))->save(1);\n    }\n}\n",
	"public/index.php":                               "<?php\nrequire __DIR__ . '/../vendor/autoload.php';\n\nuse App\\Memory;\nuse App\\Orders;\n\n(new Orders(new Memory()))->save(1);\n",
}

func TestPHP(t *testing.T) {
	php, _ := lang.Of("a.php")
	home := os.Getenv("RABBITHOLE_HOME")
	if _, err := tools.Find(t.Context(), php.Server.Tool, home, os.Getenv("RABBITHOLE_PHPANTOM"), ""); err != nil {
		t.Skipf("PHPantom is not there: %v", err)
	}
	a := New(php, Config{Home: home, CacheDir: t.TempDir(), Program: os.Getenv("RABBITHOLE_PHPANTOM"), Modules: modules.Builtin()})
	t.Cleanup(a.Close)
	st, err := a.Load(t.Context(), phpShop, nil)
	if err != nil {
		t.Fatal(err)
	}
	// strlen and first are not of the repository, wherever they lead. The value of $how
	// may be anything; active is a scope, and scopeActive is.
	if st.Mode != analyzer.ModePartial || len(st.Problems) != 1 || !strings.Contains(st.Problems[0].Message, "1 of ") || !strings.HasSuffix(st.Problems[0].Message, ": src/Lost.php:7") || st.Problems[0].Kind != analyzer.ProblemCalls {
		t.Errorf("%+v", st.Problems)
	}
	var calls []string
	for _, e := range a.Callees("php:src/Orders.php#Orders.save") {
		calls = append(calls, string(e.To)+" "+string(e.Kind)+" "+e.When)
	}
	if want := []string{"php:src/Memory.php#Memory.put dynamic if $o > 0", "php:src/Orders.php#Orders.check call if $o > 0"}; !slices.Equal(calls, want) {
		t.Errorf("%q", calls)
	}
	calls = nil
	for _, e := range a.Callees("php:public/index.php#") {
		calls = append(calls, string(e.To))
	}
	slices.Sort(calls)
	if want := []string{"php:src/Memory.php#Memory", "php:src/Orders.php#Orders", "php:src/Orders.php#Orders.__construct", "php:src/Orders.php#Orders.save"}; !slices.Equal(calls, want) {
		t.Errorf("%q", calls)
	}
	var callers []string
	for _, e := range a.Callers("php:src/Orders.php#Orders.save") {
		callers = append(callers, string(e.From))
	}
	if !slices.Contains(callers, "php:public/index.php#") {
		t.Errorf("%q", callers)
	}
	var entries []string
	for _, e := range a.EntryPoints() {
		entries = append(entries, string(e.Kind)+" "+e.Label+" "+string(e.Symbol))
	}
	slices.Sort(entries)
	want := []string{"main public/index.php php:public/index.php#", "php-http GET /admin/check php:src/Orders.php#Orders.check", "php-http GET /admin/goods php:app/Http/Controllers/Admin/Base.php#Base.index", "php-http GET /ping php:routes/web.php#$GET /ping", "php-http POST /admin/goods php:app/Http/Controllers/Admin/GoodsController.php#GoodsController.store", "php-http POST /orders php:src/Orders.php#Orders.save", "test OrdersTest.testSaves php:tests/OrdersTest.php#OrdersTest.testSaves"}
	if !slices.Equal(entries, want) {
		t.Errorf("%q", entries)
	}
	// Only what is written as a method is missing; a resource need not have all of its own.
	if len(st.Unseen) != 1 || st.Unseen[0].Label != "GET /admin/goods/lost" {
		t.Errorf("unseen: %+v", st.Unseen)
	}
	if _, err := os.Stat("/tmp/pwned-by-review"); err == nil {
		t.Error("a tool of the project has run")
	}
}
