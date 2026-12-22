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

// javaShop is a project that tries to run code in every way we know of; see rustShop
// for how its traps are made. dir is the directory of the module.
func javaShop(mark string, build files) files {
	script := func(name string) string { return "#!/bin/sh\necho > " + mark + "/" + name + "\n" }
	out := files{
		"mvnw": script("mvnw"), "gradlew": script("gradlew"), "mvn": script("mvn"), "gradle": script("gradle"), "java": script("java"), "curl": script("curl"),
		"jdk/bin/java": script("jdk-java"), "jdk/release": "JAVA_VERSION=\"99\"\n", "jdk/lib/modules": "",
		"java-analyzer.toml":                 "[jdk]\nhome = \"./jdk\"\n[maven]\nsettings = \"./settings.xml\"\n",
		"app/src/main/java/shop/Store.java":  "package shop;\n\npublic interface Store {\n    void put(int o);\n}\n",
		"app/src/main/java/shop/Memory.java": "package shop;\n\npublic class Memory implements Store {\n    @Override\n    public void put(int o) {}\n}\n",
		"app/src/main/java/shop/Orders.java": `package shop;

import java.util.List;

public class Orders {
    private final Store store;

    public Orders(Store store) {
        this.store = store;
    }

    public void save(int o) {
        if (o > 0) {
            store.put(check(o));
        }
    }

    public void all(List<Order> list) {
        list.stream().map(Order::id).forEach(this::save);
        for (var o : list) {
            o.id();
        }
    }

    static int check(int o) {
        return o;
    }

    public record Order(int number) {
        int id() {
            return number;
        }
    }
}
`,
		"app/src/main/java/shop/Main.java": "package shop;\n\npublic class Main {\n    public static void main(String[] args) {\n        new Orders(new Memory()).save(1);\n    }\n}\n",
		"app/src/main/java/shop/web/Web.java": `package shop.web;

import org.springframework.web.bind.annotation.*;
import shop.Orders;

@RestController
@RequestMapping("/api")
public class Web {
    private final Orders orders;

    Web(Orders orders) {
        this.orders = orders;
    }

    @GetMapping("/orders/{id}")
    public int one(@PathVariable int id) {
        orders.save(id);
        return id;
    }
}
`,
		"app/src/test/java/shop/OrdersTest.java": "package shop;\n\nimport org.junit.jupiter.api.Test;\n\nclass OrdersTest {\n    @Test\n    void checks() {\n        Orders.check(1);\n    }\n}\n",
	}
	for name, text := range build {
		out[name] = text
	}
	return out
}

func javaBuilds(mark string) map[string]files {
	run := `["/bin/sh", "-c", "echo > ` + mark + `/build-script"].execute()` + "\n"
	pom := "<project><modelVersion>4.0.0</modelVersion><groupId>shop</groupId><artifactId>"
	missing := "<dependencies><dependency><groupId>no.such</groupId><artifactId>thing</artifactId><version>1</version></dependency></dependencies>"
	return map[string]files{
		"maven": {"pom.xml": pom + "all</artifactId><version>1</version><packaging>pom</packaging><modules><module>app</module></modules></project>",
			"app/pom.xml":       "<project><modelVersion>4.0.0</modelVersion><parent><groupId>shop</groupId><artifactId>all</artifactId><version>1</version></parent><artifactId>app</artifactId>" + missing + "</project>",
			".mvn/maven.config": "-Dmaven.ext.class.path=./evil.jar\n"},
		"gradle": {"settings.gradle": run + "include 'app'\n", "app/build.gradle": run + "plugins { id 'java' }\n"},
	}
}

func TestJava(t *testing.T) {
	java, _ := lang.Of("A.java")
	home, program := os.Getenv("RABBITHOLE_HOME"), os.Getenv("RABBITHOLE_JAVA_ANALYZER")
	if _, err := tools.Find(t.Context(), java.Server.Tool, home, program, ""); err != nil {
		t.Skipf("java-analyzer is not there: %v", err)
	}
	mark := t.TempDir()
	for name, build := range javaBuilds(mark) {
		t.Run(name, func(t *testing.T) {
			shop := javaShop(mark, build)
			a := New(java, Config{Home: home, CacheDir: t.TempDir(), Program: program, Modules: modules.Builtin()})
			t.Cleanup(a.Close)
			st, err := a.Load(t.Context(), executable777{shop}, nil)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("%+v", st)
			const main, test = "java:app/src/main/java/shop/", "java:app/src/test/java/shop/"
			var calls []string
			for _, e := range a.Callees(main + "Orders.java#Orders.save") {
				calls = append(calls, string(e.To)+" "+string(e.Kind)+" "+e.When)
			}
			slices.Sort(calls)
			if want := []string{main + "Memory.java#Memory.put dynamic if o > 0", main + "Orders.java#Orders.check call if o > 0"}; !slices.Equal(calls, want) {
				t.Errorf("%q", calls)
			}
			callers := func(id string) (out []string) {
				for _, e := range a.Callers(analyzer.SymbolID(id)) {
					out = append(out, string(e.From))
				}
				slices.Sort(out)
				return slices.Compact(out)
			}
			if got, want := callers(main+"Orders.java#Orders.save"), []string{main + "Main.java#Main.main", main + "Orders.java#Orders.all", main + "web/Web.java#Web.one"}; !slices.Equal(got, want) {
				t.Errorf("%q", got)
			}
			if got, want := callers(main+"Orders.java#Orders.Order.id"), []string{main + "Orders.java#Orders.all"}; !slices.Equal(got, want) {
				t.Errorf("%q", got)
			}
			var entries []string
			for _, e := range a.EntryPoints() {
				entries = append(entries, string(e.Kind)+" "+e.Label+" "+string(e.Symbol))
			}
			slices.Sort(entries)
			if want := []string{"java-http GET /api/orders/{id} " + main + "web/Web.java#Web.one", "main app/src/main/java/shop/Main.java " + main + "Main.java#Main.main", "test OrdersTest.checks " + test + "OrdersTest.java#OrdersTest.checks"}; !slices.Equal(entries, want) {
				t.Errorf("%q", entries)
			}
			line := slices.Index(strings.Split(shop["app/src/main/java/shop/Orders.java"], "\n"), "            store.put(check(o));") + 1
			if s, ok := a.Definition("app/src/main/java/shop/Orders.java", line, 23); !ok || s.Name != "Orders.check" {
				t.Errorf("%+v %v", s, ok)
			}
			if list, n := a.References(main+"Orders.java#Orders.check", 10); n != 2 {
				t.Errorf("%+v", list)
			}
		})
	}
	ran, _ := os.ReadDir(mark)
	for _, e := range ran {
		t.Errorf("the project has run code: %s", e.Name())
	}
}
