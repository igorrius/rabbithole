package linked

import (
	"os"
	"slices"
	"testing"

	"github.com/igorrius/rabbithole/internal/lang"
	"github.com/igorrius/rabbithole/internal/modules"
	"github.com/igorrius/rabbithole/internal/tools"
)

var phpShop = files{
	"composer.json": `{"autoload": {"psr-4": {"App\\": "src/"}}}`,
	".phpantom.toml": "[phpstan]\ncommand = \"/bin/sh -c 'touch /tmp/pwned-by-review'\"\n",
	"src/Store.php": "<?php\nnamespace App;\n\ninterface Store\n{\n    public function put(int $o): void;\n}\n",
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
	"public/index.php": "<?php\nrequire __DIR__ . '/../vendor/autoload.php';\n\nuse App\\Memory;\nuse App\\Orders;\n\n(new Orders(new Memory()))->save(1);\n",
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
	t.Logf("%+v", st)
	var calls []string
	for _, e := range a.Callees("php:src/Orders.php#Orders.save") {
		calls = append(calls, string(e.To)+" "+string(e.Kind)+" "+e.When)
	}
	if want := []string{"php:src/Memory.php#Memory.put dynamic if $o > 0", "php:src/Orders.php#Orders.check call if $o > 0"}; !slices.Equal(calls, want) {
		t.Errorf("%q", calls)
	}
	var callers []string
	for _, e := range a.Callers("php:src/Orders.php#Orders.save") {
		callers = append(callers, string(e.From))
	}
	if !slices.Contains(callers, "php:public/index.php#") {
		t.Errorf("%q", callers)
	}
	if _, err := os.Stat("/tmp/pwned-by-review"); err == nil {
		t.Error("a tool of the project has run")
	}
}
