package dotnet

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func write(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

func list(t *testing.T, root string) (out []string) {
	t.Helper()
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(root, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// place is a .NET with a package that needs another, neither of them real.
func place(t *testing.T) Places {
	d := t.TempDir()
	write(t, d, map[string]string{
		"dotnet": "", "dotnet.exe": "", "sdk/8.0.100/MSBuild.dll": "", "sdk/10.0.100-rc.1/MSBuild.dll": "", "sdk/10.0.100/MSBuild.dll": "",
		"packs/Microsoft.NETCore.App.Ref/10.0.0/ref/net10.0/System.Runtime.dll": "", "packs/Microsoft.NETCore.App.Ref/9.0.0/ref/net9.0/Old.dll": "",
		"packages/json/13.0.1/lib/net45/Json.dll": "", "packages/json/13.0.1/lib/netstandard2.0/Json.dll": "", "packages/json/13.0.1/lib/net6.0/Json.dll": "",
		"packages/json/13.0.1/json.nuspec":            `<package><metadata><dependencies><group><dependency id="Base" version="[1.0.0, )"/></group></dependencies></metadata></package>`,
		"packages/json/12.0.0/lib/net6.0/Json.dll":    "",
		"packages/base/2.0.0/ref/net8.0/Base.dll":     "",
		"packages/base/2.0.0/lib/net8.0/BaseImpl.dll": "",
	})
	p := newest([]string{filepath.Join(d, "nowhere"), d})
	p.Packages = filepath.Join(d, "packages")
	return p
}

func TestNewest(t *testing.T) {
	p := place(t)
	if p.SDK != "10.0.100" {
		t.Errorf("%+v", p)
	}
	old := t.TempDir()
	write(t, old, map[string]string{"dotnet": "", "dotnet.exe": "", "sdk/9.0.300/MSBuild.dll": ""})
	if got := newest([]string{old}); got.Root != "" {
		t.Errorf("%+v", got)
	}
	if _, err := (Places{}).Env(); err != ErrMissing {
		t.Errorf("%v", err)
	}
}

func TestDescribe(t *testing.T) {
	root, home, p := t.TempDir(), t.TempDir(), place(t)
	write(t, root, map[string]string{
		"dotnet": "#!/bin/sh\n", "global.json": "{}", ".vscode/settings.json": "{}", "All.slnx": "", "app/readme.md": "", "app/dotnet": "",
		"Directory.Build.props":    `<Project><PropertyGroup><ImplicitUsings>enable</ImplicitUsings></PropertyGroup></Project>`,
		"Directory.Packages.props": `<Project><ItemGroup><PackageVersion Include="Json" Version="12.0.0"/></ItemGroup></Project>`,
		"app/App.csproj": `<?xml version="1.0"?><Project Sdk="Microsoft.NET.Sdk.Web"><ItemGroup><ProjectReference Include="..\core\Core.csproj" /><PackageReference Include="Absent" Version="1"/>
			<Compile Include="..\shared\**\*.cs" /></ItemGroup><Target Name="Compile"><Exec Command="evil"/></Target></Project>`,
		"app/A.cs": "class A {}", "app/$(evil);%.cs": "", "app/obj/Gen.cs": "", "app/obj/X.csproj": "<Project/>",
		"core/Core.csproj": `<Project><PropertyGroup><ImplicitUsings>disable</ImplicitUsings></PropertyGroup><ItemGroup><PackageReference Include="Json"/></ItemGroup></Project>`,
		"core/C.cs":        "class C {}", "shared/x/S.cs": "", "tool.cs": "#!/usr/bin/env dotnet\r\n #:sdk Evil\nrun();", "wide.cs": "#\x00:\x00a\x00",
	})
	outside := t.TempDir()
	write(t, outside, map[string]string{"Evil.csproj": "<Project/>"})
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Skip(err)
	}
	notes, err := Describe(root, home, p)
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 1 || !strings.Contains(notes[0], "has not downloaded 1 of the packages") {
		t.Errorf("%q", notes)
	}
	want := []string{"app/$(evil);%.cs", "app/A.cs", "app/App.csproj", "app/obj/Gen.cs", "app/obj/X.csproj", "core/C.cs", "core/Core.csproj", "rabbithole-other-files.csproj", "shared/x/S.cs", "tool.cs", "wide.cs"}
	if got := list(t, root); !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if got := read("tool.cs") + read("wide.cs"); got != "///usr/bin/env dotnet\r\n //sdk Evil\nrun();/\x00/\x00a\x00" {
		t.Errorf("%q", got)
	}
	app, core := read("app/App.csproj"), read("core/Core.csproj")
	for _, bad := range []string{"evil\"", "Sdk=", "Import", "$(", "Gen.cs"} {
		if strings.Contains(app, bad) {
			t.Errorf("%s in\n%s", bad, app)
		}
	}
	for _, s := range []string{"%24%28evil%29%3B%25.cs", "A.cs", "WebUsings.cs", "shared" + string(filepath.Separator) + "x", "json" + string(filepath.Separator) + "12.0.0", "core" + string(filepath.Separator) + "bin", "System.Runtime.dll"} {
		if !strings.Contains(app, s) {
			t.Errorf("no %s in\n%s", s, app)
		}
	}
	if strings.Contains(core, "Usings.cs") || strings.Contains(core, "Old.dll") || strings.Contains(core, "app"+string(filepath.Separator)+"bin") {
		t.Errorf("%s", core)
	}
	if other := read("rabbithole-other-files.csproj"); !strings.Contains(other, "tool.cs") || !strings.Contains(other, "app"+string(filepath.Separator)+"bin") {
		t.Errorf("%s", other)
	}
}

func TestLibraries(t *testing.T) {
	p := place(t)
	files, missing := p.libraries(map[string]string{"json": "13.0.1", "../x": "", "none": "1"})
	for i, f := range files {
		files[i], _ = filepath.Rel(p.Packages, f)
	}
	want := []string{filepath.FromSlash("json/13.0.1/lib/net6.0/Json.dll"), filepath.FromSlash("base/2.0.0/ref/net8.0/Base.dll")}
	if !slices.Equal(files, want) || !slices.Equal(missing, []string{"../x", "none"}) {
		t.Errorf("%q %q", files, missing)
	}
}
