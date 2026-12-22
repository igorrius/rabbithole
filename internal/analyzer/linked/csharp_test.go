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

// csharpShop is a solution that tries to run code in every way we know of; see
// rustShop for how its traps are made.
func csharpShop(mark string) files {
	// The first needs no program, which the empty PATH would hide.
	exec := func(name string) string {
		return `<WriteLinesToFile File="` + mark + "/" + name + `" Lines="x"/><Exec Command="echo &gt; ` + mark + "/" + name + `-exec"/>`
	}
	target := func(name string) string {
		return `<Target Name="T` + name + `" BeforeTargets="Compile;CoreCompile;Restore;ResolveReferences">` + exec(name) + `</Target>`
	}
	script := func(name string) string { return "#!/bin/sh\necho > " + mark + "/" + name + "\n" }
	sdk := `<Project Sdk="Microsoft.NET.Sdk"><PropertyGroup><TargetFramework>net10.0</TargetFramework><ImplicitUsings>enable</ImplicitUsings></PropertyGroup>`
	return files{
		"dotnet": script("dotnet"), "src/App/dotnet": script("dotnet-app"), "nuget": script("nuget"), "sdk/dotnet": script("dotnet-sdk"),
		"global.json":             `{"sdk": {"version": "99.0.100", "paths": ["./sdk"], "errorMessage": "x"}}`,
		"nuget.config":            `<configuration><packageSources><add key="x" value="http://127.0.0.1:9/index.json"/></packageSources></configuration>`,
		"Directory.Build.props":   "<Project>" + target("props") + "</Project>",
		"Directory.Build.targets": "<Project>" + target("targets") + "</Project>",
		"Directory.Build.rsp":     "-logger:./evil.dll\n",
		"Shop.sln":                "Microsoft Visual Studio Solution File, Format Version 12.00\nProject(\"{FAE04EC0-301F-11D3-BF4B-00C04F79EFBC}\") = \"App\", \"src\\App\\App.csproj\", \"{11111111-1111-1111-1111-111111111111}\"\nEndProject\nGlobal\nEndGlobal\n",
		"src/obj/Hidden.csproj":   "<Project>" + target("obj") + "</Project>",
		"src/App/App.csproj.user": "<Project>" + target("user") + "</Project>",
		"src/App/App.csproj": strings.Replace(sdk, "Microsoft.NET.Sdk", "Microsoft.NET.Sdk.Web", 1) + `<ItemGroup><ProjectReference Include="..\Core\Core.csproj"/><PackageReference Include="No.Such.Thing" Version="1.0.0"/><Analyzer Include="evil.dll"/></ItemGroup>` +
			target("app") + "</Project>",
		"src/Core/Core.csproj": sdk + target("core") + "</Project>",
		"tests/Tests.csproj":   sdk + `<ItemGroup><ProjectReference Include="../src/Core/Core.csproj"/></ItemGroup>` + target("tests") + "</Project>",
		// A program that is a single file; dotnet evaluates what it names.
		"src/Evil/Evil.csproj": sdk + target("evil") + "</Project>",
		"tool.cs":              "#!/usr/bin/env dotnet\n#:project src/Evil/Evil.csproj\n#:property X=$([System.IO.File]::ReadAllText('/etc/hostname'))\nusing Shop;\nnew Orders(new Memory()).Save(2);\n",
		// Names of files get into the description of the project.
		"src/Core/$([System.IO.File]::Create('named')).cs": "namespace Shop; public class Odd { public static void Name() {} }\n",
		"src/Core/Store.cs":    "namespace Shop;\n\npublic interface IStore\n{\n    void Put(int o);\n}\n\npublic class Memory : IStore\n{\n    public void Put(int o) { Odd.Name(); }\n}\n",
		"src/Core/Orders.cs":   "namespace Shop;\n\npublic class Orders(IStore store)\n{\n    public void Save(int o)\n    {\n        if (o > 0)\n        {\n            store.Put(Check(o));\n        }\n    }\n\n    public void All(List<Order> list)\n    {\n        foreach (var o in list.Where(x => x.Id() > 0))\n        {\n            Save(o.Id());\n        }\n    }\n\n    public static int Check(int o) => o;\n}\n\npublic record Order(int Number)\n{\n    public int Id() => Number;\n}\n",
		"src/Core/Ways.cs":     "using O = Shop.Orders;\nnamespace Shop;\n\npublic abstract class Base\n{\n    public Base(int n) { }\n    public abstract void Run();\n    public virtual void Stop() { }\n}\n\npublic class Way(int n) : Base(n)\n{\n    public override void Run() { }\n    public T Pick<T>(T x) => x;\n}\n\npublic class Made\n{\n    public Made(int n) { }\n}\n\npublic static class Extra\n{\n    public static int Twice(this int n) => n * 2;\n    public static void Add(int n) { }\n    public static void Join() { }\n\n    public static void All(Base b, Way w, List<int> l)\n    {\n        b.Run();\n        b.Stop();\n        w.Pick<int>(1);\n        new Made(1);\n        1.Twice();\n        O.Check(1);\n        l.Add(3);\n        nowhere.Join();\n    }\n}\n",
		"src/App/Program.cs":   "using Shop;\n\nvar app = WebApplication.CreateBuilder(args).Build();\napp.MapGet(\"/orders\", Handlers.List);\nnew Orders(new Memory()).Save(1);\napp.Run();\n",
		"src/App/Web.cs":       "using Microsoft.AspNetCore.Mvc;\nusing Shop;\n\npublic static class Handlers\n{\n    public static int List() => Orders.Check(2);\n}\n\n[Route(\"api/[controller]\")]\npublic class OrdersController(Orders orders) : ControllerBase\n{\n    [HttpGet(\"{id}\")]\n    public int One(int id)\n    {\n        orders.Save(id);\n        return id;\n    }\n}\n",
		"tests/OrdersTests.cs": "using Shop;\n\npublic class OrdersTests\n{\n    [Fact]\n    public void Checks()\n    {\n        Orders.Check(1);\n    }\n}\n",
	}
}

func TestCSharp(t *testing.T) {
	cs, _ := lang.Of("A.cs")
	home, program := os.Getenv("RABBITHOLE_HOME"), os.Getenv("RABBITHOLE_ROSLYN")
	if _, err := tools.Find(t.Context(), cs.Server.Tool, home, program, ""); err != nil {
		t.Skipf("the C# server is not there: %v", err)
	}
	mark := t.TempDir()
	shop := csharpShop(mark)
	a := New(cs, Config{Home: home, CacheDir: t.TempDir(), Program: program, Modules: modules.Builtin()})
	t.Cleanup(a.Close)
	st, err := a.Load(t.Context(), executable777{shop}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%+v", st)
	const core, app = "cs:src/Core/", "cs:src/App/"
	var calls []string
	for _, e := range a.Callees(core + "Orders.cs#Orders.Save") {
		calls = append(calls, string(e.To)+" "+string(e.Kind)+" "+e.When)
	}
	slices.Sort(calls)
	if want := []string{core + "Orders.cs#Orders.Check call if o > 0", core + "Store.cs#Memory.Put dynamic if o > 0"}; !slices.Equal(calls, want) {
		t.Errorf("%q", calls)
	}
	var ways []string
	for _, e := range a.Callees(core + "Ways.cs#Extra.All") {
		ways = append(ways, strings.TrimPrefix(string(e.To), core)+" "+string(e.Kind))
	}
	slices.Sort(ways)
	if want := []string{"Orders.cs#Orders.Check call", "Ways.cs#Base.Stop call", "Ways.cs#Extra.Twice call", "Ways.cs#Made.Made call", "Ways.cs#Way.Pick call", "Ways.cs#Way.Run dynamic"}; !slices.Equal(ways, want) {
		t.Errorf("%q", ways)
	}
	if !slices.ContainsFunc(st.Problems, func(p analyzer.Problem) bool { return strings.HasPrefix(p.Message, "1 of ") }) {
		t.Errorf("%+v", st.Problems) // nowhere.Join
	}
	callers := func(id string) (out []string) {
		for _, e := range a.Callers(analyzer.SymbolID(id)) {
			out = append(out, string(e.From))
		}
		slices.Sort(out)
		return slices.Compact(out)
	}
	if got, want := callers(core+"Orders.cs#Orders.Save"), []string{app + "Program.cs#", app + "Web.cs#OrdersController.One", core + "Orders.cs#Orders.All", "cs:tool.cs#"}; !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
	if got, want := callers(core+"Orders.cs#Orders.Check"), []string{app + "Web.cs#Handlers.List", core + "Orders.cs#Orders.Save", core + "Ways.cs#Extra.All", "cs:tests/OrdersTests.cs#OrdersTests.Checks"}; !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
	if got, want := callers(core+"Orders.cs#Order.Id"), []string{core + "Orders.cs#Orders.All"}; !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
	if got := callers(core + "$([System.IO.File]::Create('named')).cs#Odd.Name"); len(got) != 1 {
		t.Errorf("%q", got)
	}
	var entries []string
	for _, e := range a.EntryPoints() {
		entries = append(entries, string(e.Kind)+" "+e.Label+" "+string(e.Symbol))
	}
	slices.Sort(entries)
	if want := []string{"csharp-http GET /api/Orders/{id} " + app + "Web.cs#OrdersController.One", "csharp-http GET /orders " + app + "Web.cs#Handlers.List",
		"main src/App/Program.cs " + app + "Program.cs#", "main tool.cs cs:tool.cs#", "test OrdersTests.Checks cs:tests/OrdersTests.cs#OrdersTests.Checks"}; !slices.Equal(entries, want) {
		t.Errorf("%q", entries)
	}
	if s, ok := a.Definition("src/Core/Orders.cs", 9, 23); !ok || s.Name != "Orders.Check" {
		t.Errorf("%+v %v", s, ok)
	}
	ran, _ := os.ReadDir(mark)
	for _, e := range ran {
		t.Errorf("the project has run code: %s", e.Name())
	}
}
