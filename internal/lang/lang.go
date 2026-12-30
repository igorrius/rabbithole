// Package lang says what rabbithole knows about programming languages: which files
// are whose, which of them are tests, and how code reads its settings. Nothing
// outside of this package and the analyzers may know a language by its name or by
// the names of its files.
package lang

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	"github.com/igorrius/rabbithole/internal/cargo"
	"github.com/igorrius/rabbithole/internal/composer"
	"github.com/igorrius/rabbithole/internal/dotnet"
	"github.com/igorrius/rabbithole/internal/jvm"
	"github.com/igorrius/rabbithole/internal/tools"
)

// Language is described by data, so that the page can have it, too.
type Language struct {
	ID   string `json:"id"`
	Name string `json:"name"` // for people
	// Extensions and Tests are endings of file names; Tests are those of test code.
	Extensions []string `json:"extensions"`
	Tests      []string `json:"tests"`
	// TestStarts are beginnings of file names, TestDirs directories with nothing but
	// test code.
	TestStarts []string `json:"testStarts"`
	TestDirs   []string `json:"testDirs"`
	// Level tells how much is known of the code, see the levels.
	Level int `json:"level"`
	// Experimental: not yet tried on a real repository.
	Experimental bool `json:"experimental"`
	// Settings matches code that reads an environment variable, with the name in
	// double quotes; "" if that is not known. git grep has to understand it, too.
	Settings string `json:"-"`
	// Async says what goes wrong when code does not wait for a function that needs it.
	Async Async `json:"-"`
	// Strict: the compiler turns no value into one of another type, so it finds every old
	// call that does not fit another type of a parameter or a result.
	Strict bool `json:"-"`
	// Server tells what names stand for; without it only the structure is known.
	Server *Server `json:"-"`
}

// Async are texts of markers, with %s for the name of the function.
type Async struct {
	Dropped string // a call whose result nothing uses
	Now     string // the function was not async before, and its calls are as they were
}

// Server is the language server of a language.
type Server struct {
	Tool tools.Tool
	Args []string
	// Options go into initializationOptions.
	Options any
	// Settings answer the questions of the server for its settings, by their sections.
	Settings map[string]any
	// Libraries are the installed ones of the working copy, if any.
	Libraries *Libraries
	// Home are files written into the private home of the server before it starts,
	// such as settings that keep it from running programs of the project.
	Home map[string]string
	// Remove are names of files and directories deleted from the exported commit before
	// the server starts, because it would obey them.
	Remove []string
	// Renames is set for a server that is slow at calls into libraries. It finds names
	// that a file gives to others, such as "using O = Shop.Orders". Then only calls are
	// followed whose name the repository declares, or a file gives: no others lead there.
	Renames *regexp.Regexp
	// Aliases is set where a call names what it calls: one of a name that the repository
	// does not declare leads out of it, known to the server or not. The groups of the
	// expression are names the code gives besides, such as "as other".
	Aliases *regexp.Regexp
	// Constructor is the method that making an object of a class runs, where the server
	// leads to the class instead; "" if that is not looked at.
	Constructor string
	// Outside: the server starts in its private home, not in the project, because it runs
	// programs from the current directory.
	Outside bool
	// Setup describes the exported project where that has to be made, instead of
	// Options; home is that of the server. Notes tell people what will be missing.
	// SetupKey names what it depends on outside of the commit.
	Setup    func(root, home string) (options any, notes []string, err error)
	SetupKey func() string
	// Capabilities are told to the server. Ready reports whether a notification says
	// that it has read the project; nil if it answers from the start.
	Capabilities any
	Ready        func(method string, params []byte) bool
}

// Libraries tells where a project keeps the libraries it has installed.
type Libraries struct {
	Dir   string   // such as node_modules
	Locks []string // files that pin their versions
	// Check says in what the installed libraries differ from those a lock file asks for,
	// or ""; nil if that cannot be told. Installed is the file it reads for that, from the
	// directory of the lock file.
	Check     func(project string) string
	Installed string
	// Install is what people run to get the libraries, for a language without Check.
	Install string
}

// Levels of support; each includes those before it.
const (
	LevelStructure = 1 // what a file declares
	LevelLinks     = 2 // what names stand for, calls
	LevelHole      = 3 // entry points, effects, markers of the language
)

// Go is the language of goanalyzer.
var Go = Language{
	ID: "go", Name: "Go", Extensions: []string{".go"}, Tests: []string{"_test.go"}, Level: LevelHole,
	// os.Getenv, a function with a similar name, or a struct tag.
	Settings: `([Gg]et[Ee]nv|[Ll]ookup[Ee]nv)\("[A-Z][A-Z0-9_]+"|env:"[A-Z][A-Z0-9_]+`,
}

// structure describes a language of which only the syntax is known so far.
func structure(id, name string, extensions ...string) Language {
	return Language{ID: id, Name: name, Extensions: extensions, Level: LevelStructure, Experimental: true}
}

var all = []Language{Go, typeScript(), python(), rust(), java(), cSharp(), php()}

func typeScript() Language {
	l := structure("ts", "TypeScript/JavaScript", ".ts", ".tsx", ".mts", ".cts", ".js", ".jsx", ".mjs", ".cjs")
	l.Level = LevelLinks
	l.Async = Async{"%s returns a promise that nothing waits for: what it throws is lost, and what follows may run before it ends", "%s returns a promise now, and old calls do not wait for it"}
	l.Server = &Server{Tool: tsc, Args: []string{"--lsp", "--stdio"},
		// Otherwise it runs npm to fetch types of libraries from the network.
		Options:   map[string]any{"userPreferences": map[string]any{"disableAutomaticTypeAcquisition": true}},
		Libraries: &Libraries{Dir: "node_modules", Locks: []string{"package-lock.json", "npm-shrinkwrap.json", "yarn.lock", "pnpm-lock.yaml", "bun.lock", "bun.lockb"}, Install: "npm ci, or what the project uses instead,"}}
	for _, kind := range []string{".test", ".spec", ".e2e", ".stories"} {
		for _, e := range l.Extensions {
			l.Tests = append(l.Tests, kind+e)
		}
	}
	l.TestDirs = []string{"__tests__", "__mocks__"}
	return l
}

func python() Language {
	l := structure("py", "Python", ".py", ".pyi")
	l.Level = LevelLinks
	l.Async = Async{"%s is async and nothing awaits it, so it never runs", "%s is async now, and old calls do not await it"}
	l.Server = &Server{Tool: ty, Args: []string{"server"}, Constructor: "__init__",
		Libraries: &Libraries{Dir: ".venv", Locks: []string{"uv.lock", "poetry.lock", "pdm.lock", "Pipfile.lock", "requirements.txt"}, Install: "uv sync, or what the project uses instead to fill .venv,"}}
	l.Tests, l.TestStarts, l.TestDirs = []string{"_test.py", "conftest.py"}, []string{"test_"}, []string{"tests"}
	return l
}

func rust() Language {
	l := structure("rs", "Rust", ".rs")
	l.TestDirs = []string{"tests"}
	l.Level, l.Strict = LevelLinks, true
	l.Async = Async{"%s is async and nothing awaits it, so it never runs", "%s is async now, and old calls do not await it"}
	l.Server = &Server{Tool: rustAnalyzer,
		// It would take settings from the project, among them commands to run.
		Remove: []string{"rust-analyzer.toml", ".rust-analyzer.toml", "rust-toolchain", "rust-toolchain.toml", ".cargo"},
		Setup:  rustProject,
		SetupKey: func() string {
			p := cargo.Find()
			return p.Sysroot + " " + p.Registry + " " + p.Downloaded()
		},
		Capabilities: map[string]any{"experimental": map[string]any{"serverStatusNotification": true}},
		Ready: func(method string, params []byte) bool {
			var st struct{ Quiescent bool }
			return method == "experimental/serverStatus" && json.Unmarshal(params, &st) == nil && st.Quiescent
		}}
	return l
}

// rustProject gives rust-analyzer the project as data, so that it needs no Cargo, and
// turns off everything that runs code of the project besides.
func rustProject(root, _ string) (any, []string, error) {
	p, notes, err := cargo.Read(root, cargo.Find())
	if err != nil {
		return nil, nil, err
	}
	off := map[string]any{"enable": false}
	return map[string]any{
		"linkedProjects": []any{p}, "checkOnSave": false, "procMacro": off, "diagnostics": off, "cachePriming": off,
		"cargo": map[string]any{"buildScripts": off, "noDeps": true},
	}, notes, nil
}

func java() Language {
	l := structure("java", "Java", ".java")
	l.Tests, l.TestDirs = []string{"Test.java", "Tests.java", "IT.java"}, []string{"test"}
	l.Level, l.Experimental = LevelLinks, false
	l.Async = Async{"%s returns a Mono or Flux that nothing subscribes to, so it never runs", "%s returns a Mono or Flux now, and old calls do not subscribe to it, so it does not run there"}
	l.Server = &Server{Tool: javaAnalyzer,
		// Settings of the project, and what would run if it were asked to build.
		Remove: []string{jvm.ConfigFile, "mvnw", "mvnw.cmd", "gradlew", "gradlew.bat"},
		Setup:  javaProject,
		SetupKey: func() string {
			p := jvm.Find()
			return p.JDK + " " + p.Repository + " " + p.Downloaded()
		},
		Capabilities: map[string]any{"window": map[string]any{"workDoneProgress": true}},
		Ready: func(method string, params []byte) bool {
			var p struct {
				Token any
				Value struct{ Kind string }
			}
			return method == "$/progress" && json.Unmarshal(params, &p) == nil && p.Token == "java-analyzer/index" && p.Value.Kind == "end"
		}}
	return l
}

// javaProject turns off everything that runs a build tool or downloads something, and
// tells the server where Java and its libraries are: its own home is empty.
func javaProject(root, home string) (any, []string, error) {
	p := jvm.Find()
	if err := p.Complete(home); err != nil {
		return nil, nil, err
	}
	notes, err := jvm.Describe(root, p)
	if err != nil {
		return nil, nil, err
	}
	maven := map[string]any{"useCli": false}
	if p.Repository != "" {
		maven["localRepository"] = p.Repository
	}
	options := map[string]any{
		"maven": maven, "gradle": map[string]any{"enabled": false}, "downloadSources": false, "decompiler": false,
		"diagnostics": map[string]any{"semantic": false, "workspace": false, "inspections": false, "unusedImports": false, "unusedSymbols": false},
	}
	if p.JDK != "" {
		options["jdkHome"] = p.JDK
	}
	return options, notes, nil
}

func cSharp() Language {
	l := structure("cs", "C#", ".cs")
	l.Tests, l.TestDirs = []string{"Test.cs", "Tests.cs"}, []string{"test", "tests"}
	l.Level = LevelLinks
	l.Async = Async{"%s returns a task that nothing waits for: what it throws is lost, and what follows may run before it ends", "%s returns a task now, and old calls do not wait for it"}
	l.Server = &Server{Tool: roslyn, Args: []string{"--stdio", "--autoLoadProjects", "10000", "--telemetryLevel", "off", "--logLevel", "Warning"},
		// It would restore packages from the network, and run programs that are a single file
		// to learn what they need. dotnet.Describe leaves nothing it could do that with.
		Settings: map[string]any{
			"projects.dotnet_enable_automatic_restore": "false", "projects.dotnet_enable_file_based_programs": "false",
			"projects.dotnet_load_on_demand": "false", "file_based_apps.dotnet_enable_automatic_discovery": "false",
		},
		// It writes the code of a library anew for each call into it.
		Renames: regexp.MustCompile(`(?m)^\s*(?:global\s+)?using\s+(?:unsafe\s+)?@?(\w+)\s*=`),
		Outside: true,
		Setup: func(root, home string) (any, []string, error) {
			notes, err := dotnet.Describe(root, home, dotnet.Find())
			return nil, notes, err
		},
		SetupKey: func() string {
			p := dotnet.Find()
			return p.Root + " " + p.SDK + " " + p.Packages + " " + p.Downloaded()
		},
		Capabilities: map[string]any{"workspace": map[string]any{"configuration": true}},
		Ready:        func(method string, _ []byte) bool { return method == "workspace/projectInitializationComplete" }}
	return l
}

func php() Language {
	l := structure("php", "PHP", ".php")
	l.Level = LevelLinks
	l.Server = &Server{Tool: phpantom, Args: []string{"--stdio"},
		Libraries:   &Libraries{Dir: "vendor", Locks: []string{composer.Lock}, Check: composer.Check, Installed: composer.Installed},
		Constructor: "__construct",
		// Imports and methods of traits, scopes of Eloquent, macros of Laravel.
		Aliases: regexp.MustCompile(`(?i)\bas\s+(?:(?:public|protected|private)\s+)?(\w+)|\bfunction\s+scope(\w+)|\bmacro\(\s*['"](\w+)`),
		// PHPStan and the other tools of a project run only in trusted workspaces, and only
		// this file can trust one; it says nothing of that, and turns them off besides.
		Home: map[string]string{"phpantom_lsp/.phpantom.toml": "[diagnostics]\nenabled = false\n\n[formatting]\nenabled = false\n"}}
	l.Tests, l.TestDirs = []string{"Test.php"}, []string{"tests"}
	return l
}

// All lists the languages with an analyzer.
func All() []Language { return all }

// Of returns the language of a file, if it is a known one.
func Of(path string) (Language, bool) {
	for _, l := range all {
		if l.Has(path) {
			return l, true
		}
	}
	return Language{}, false
}

// OfSymbol returns the language of a symbol by its ID; see analyzer.SymbolID.
func OfSymbol(id string) Language {
	for _, l := range all {
		if l.ID != Go.ID && strings.HasPrefix(id, l.ID+":") {
			return l
		}
	}
	return Go
}

// Known reports whether the language of a file is known.
func Known(path string) bool {
	_, ok := Of(path)
	return ok
}

// Has reports whether a file is written in the language.
func (l Language) Has(path string) bool { return ends(path, l.Extensions) }

// IsTest reports whether a file of the language is test code.
func (l Language) IsTest(p string) bool {
	if !l.Has(p) {
		return false
	}
	name := p[strings.LastIndexByte(p, '/')+1:]
	if ends(p, l.Tests) || slices.ContainsFunc(l.TestStarts, func(s string) bool { return strings.HasPrefix(name, s) }) {
		return true
	}
	return slices.ContainsFunc(l.TestDirs, func(d string) bool { return strings.Contains("/"+p, "/"+d+"/") })
}

// IsTest reports whether a file is test code of any language.
func IsTest(path string) bool {
	l, ok := Of(path)
	return ok && l.IsTest(path)
}

func ends(path string, with []string) bool {
	for _, e := range with {
		if strings.HasSuffix(path, e) {
			return true
		}
	}
	return false
}

// tsc is TypeScript 7, a program of its own with a language server.
var tsc = tools.Tool{
	ID: "tsc", Name: "TypeScript", Command: "tsc", Version: "7.0.2", Major: 7, VersionArgs: []string{"--version"},
	Packages: map[string]tools.Package{
		"linux/amd64":   npm("linux-x64", "EYdf2cNg7rgCWJnxCdJ+F3V39O8ihb37eHAu1LK8oAFizgTQbPOK7zHHXbPt8rX24COqODXeI3sIf0fCXG7H/A==", 27945990),
		"linux/arm64":   npm("linux-arm64", "Qh4eU4/y3yDjnfjjyPYihMj5/ODIlmt+Bzu17OI+fiSRDW57QmU5SiN63exPRNJPKUzcc1INa1NXdrJ+MqHjUQ==", 26717198),
		"darwin/amd64":  npm("darwin-x64", "SZ9xZInqApNlNGc9s0W1VSsktYSOe9cFqNOIqmN1Gs8SmkjKZYFt017G4VwPxASInODuAdbTW7sXiFUf893RgA==", 28815671),
		"darwin/arm64":  npm("darwin-arm64", "gowzar9MwS/aRWp6f3a4KUqzRjAZjOsmGNCM6LcTgXum+dBfgsBVMN+AgvOCCbguXyick6LJhpBszxMebJ8syA==", 27498111),
		"windows/amd64": npm("win32-x64", "0BQ3HkAHHlKLSp1qRvf3SUhGpGsDuhB/jgFw75guyqbxJqEaS0Cw/VFO8i2nHglJUzQCRtMMR/IBAKE3ETMC4g==", 28365027),
		"windows/arm64": npm("win32-arm64", "Gyl1Vy6OsWesLzmq+EP0Fb7b4Nid5232AvcA2SFcdYreldpNtYFFofPjnt62y9hQy7VTaZp65ICJjuAQRaVcIQ==", 26801387),
	},
}

// ty is the type checker of Astral, with a language server.
var ty = tools.Tool{
	ID: "ty", Name: "ty", Command: "ty", Version: "1.5.0", Major: 1, VersionArgs: []string{"--version"},
	Packages: map[string]tools.Package{
		"linux/amd64":  astral("x86_64-unknown-linux-gnu", "de0fbbcdecc1de7c6afc6f27719e342786113836ee1dc493c998b5a311e95e2e", 17659351),
		"linux/arm64":  astral("aarch64-unknown-linux-gnu", "c36bc9968dcc9dd8788bd220eef0b3d988e9e160cb4326ef43fb2796466eddd2", 15333801),
		"darwin/amd64": astral("x86_64-apple-darwin", "64919a4531c11e0af258d966fd0f87cb8e9db60d708885be50be695f2dce80ca", 15171226),
		"darwin/arm64": astral("aarch64-apple-darwin", "96d7d389ffea673a1e5e2c4123a47eb59ea5726af0ffa120f9f7e3925afc2d0b", 14851018),
	},
}

// phpantom is a language server for PHP that needs no PHP.
var phpantom = tools.Tool{
	ID: "phpantom", Name: "PHPantom", Command: "phpantom_lsp", Version: "1.1.0", Major: 1, VersionArgs: []string{"--version"},
	Packages: map[string]tools.Package{
		"linux/amd64":  phpantomPackage("x86_64-unknown-linux-gnu", "f374e72ebd51d5e991bb0e7e395ec3a49b3dc75f101e69e4743f908515e9d7e7", 22091197),
		"linux/arm64":  phpantomPackage("aarch64-unknown-linux-gnu", "888633fd40b9af4709338af7cc76a34e9096f4259812cd24911109af1d068c5f", 21044635),
		"darwin/amd64": phpantomPackage("x86_64-apple-darwin", "6f66e490f41b2d013b3aba0abe60d5909af1a83f10417dc253a0dfbaebab7866", 20748452),
		"darwin/arm64": phpantomPackage("aarch64-apple-darwin", "7ce64bbb0aea4e421cbc055f1b5b0cde36eaeb0ccb14da235f136447d29c6b70", 18864016),
	},
}

func phpantomPackage(platform, sha256 string, size int64) tools.Package {
	return tools.Package{URL: "https://github.com/PHPantom-dev/phpantom_lsp/releases/download/1.1.0/phpantom_lsp-" + platform + ".tar.gz",
		SHA256: sha256, Program: "phpantom_lsp", Size: size}
}

// astral is a release of ty on GitHub; size is that of the download.
func astral(platform, sha256 string, size int64) tools.Package {
	return tools.Package{URL: "https://github.com/astral-sh/ty/releases/download/1.5.0/ty-" + platform + ".tar.gz",
		SHA256: sha256, Program: "ty-" + platform + "/ty", Size: size}
}

// rustAnalyzer is the language server of Rust. The one of rustup asks the project which
// toolchain to use, so only a program of its own is taken.
var rustAnalyzer = tools.Tool{
	ID: "rust-analyzer", Name: "rust-analyzer", Command: "rust-analyzer", Version: "2026-12-21", VersionArgs: []string{"--version"}, Proxy: "rustup",
	Packages: map[string]tools.Package{
		"linux/amd64":   rustPackage("x86_64-unknown-linux-gnu.gz", "bd94a6cf8f3487179a19b5d3f398670ea21054b0e27c75ca69fae6f2dbd6c84c", 15782390),
		"linux/arm64":   rustPackage("aarch64-unknown-linux-gnu.gz", "4f541d0f7a0d2960bceb84429d4bf572ae50bc5aca9dc05034cb5529e3ab257d", 15277638),
		"darwin/amd64":  rustPackage("x86_64-apple-darwin.gz", "fab6a5fbfcfd6acfd5367de920f25b2cc48a2be6fb20eb3e6a15afdd1db04bd1", 15263093),
		"darwin/arm64":  rustPackage("aarch64-apple-darwin.gz", "eb71f5344cb3ab3c91ebd392390388d829c82fe2629a421871cc7247534aad7d", 14555362),
		"windows/amd64": rustPackage("x86_64-pc-windows-msvc.zip", "7017954a289487bf62a7d72a95f122ad70278a24bbbb8914b30492bb73ab7138", 18325094),
		"windows/arm64": rustPackage("aarch64-pc-windows-msvc.zip", "2ef63798abd7aa687d9db8a049c98f586855e393780ae67117e26878d2eedbac", 16423287),
	},
}

// rustPackage is a release on GitHub: the program alone, compressed; size is that of
// the download.
func rustPackage(file, sha256 string, size int64) tools.Package {
	program := "rust-analyzer"
	if strings.HasSuffix(file, ".zip") {
		program += ".exe"
	}
	return tools.Package{URL: "https://github.com/rust-lang/rust-analyzer/releases/download/2026-12-21/rust-analyzer-" + file, SHA256: sha256, Program: program, Size: size}
}

// javaAnalyzer is a language server for Java that needs no JVM.
var javaAnalyzer = tools.Tool{
	ID: "java-analyzer", Name: "java-analyzer", Command: "java-analyzer", Version: "0.3.32", VersionArgs: []string{"--version"},
	Packages: map[string]tools.Package{
		"linux/amd64":   javaPackage("linux-x86_64.gz", "ac45cd7afa843999243eb260f3cff0fd83cdbe94a911b4e6f603cf1a3634ab40", 10038332),
		"linux/arm64":   javaPackage("linux-aarch64.gz", "00af98556ee9459a2eab4dd3fde52aad4fd466bfd51bf5a27e651a351c927f8f", 9287578),
		"darwin/amd64":  javaPackage("macos-x86_64.gz", "43b8d957ecac8f37d30464524aae75c63c0a96667eb0bf3263e1413a78ea85cc", 9617150),
		"darwin/arm64":  javaPackage("macos-aarch64.gz", "64f4052f03ff76d4c9847b94bbe7c0394bba9cf3131345e5994158ff6909fd60", 8930768),
		"windows/amd64": javaPackage("windows-x86_64.zip", "cec707bf24add4a49215fdf1ebf252810681acad5650f5b4d1ec5d5593538ba2", 10304310),
		"windows/arm64": javaPackage("windows-aarch64.zip", "6b2b83537601895758da19a4473cc1cb447e4a365868b77bc751c9e121fb3d6e", 9570134),
	},
}

// javaPackage is a release on GitHub: the program alone, compressed; size is that of
// the download.
func javaPackage(file, sha256 string, size int64) tools.Package {
	program := "java-analyzer"
	if strings.HasSuffix(file, ".zip") {
		program += ".exe"
	}
	return tools.Package{URL: "https://github.com/l0ng-ai/java-analyzer/releases/download/v0.3.32/java-analyzer-" + file, SHA256: sha256, Program: program, Size: size}
}

// roslyn is the language server of Microsoft, as published on NuGet. It is itself a
// program of .NET, and reads projects with the SDK.
var roslyn = tools.Tool{
	ID: "roslyn", Name: "Roslyn", Command: "Microsoft.CodeAnalysis.LanguageServer", Version: roslynVersion, Major: 5, VersionArgs: []string{"--version"},
	Env: func() ([]string, error) { return dotnet.Find().Env() },
	Packages: map[string]tools.Package{
		"linux/amd64":   roslynPackage("linux-x64", "hiECk5jwtKqn8RvClv355qJL/wCiT5z1CjWza/99wgKJj0oZ/drlKD8LVYQ7zKM3gPVC4tFXbA+SfQ7PzQlzPw==", 66639284),
		"linux/arm64":   roslynPackage("linux-arm64", "kj87Xl6/ctaL70mM+q7X3FHuJ4fjrK0lr1H9usa2EAxF/asM8Sya3GmXiIcExCE/iqhNkcOvYKJhXc6ghdvtNw==", 63250046),
		"darwin/amd64":  roslynPackage("osx-x64", "KtsZpvvq7t8KU0l+yFZaDhXx3MEnACjTan7I4e/QxC4HI165spiAVP3TO1dB/Eb7rfYTPQ89rbDnOiO08TAyyA==", 66880259),
		"darwin/arm64":  roslynPackage("osx-arm64", "2Jb1K/zED//VPVrZQMk9TdYxKAPVpYFdQWyR5quBkwlDfOTfmmvOJUpvyknSn5gEvOhDxUaC8Jvw2mBhl2SOsw==", 63391176),
		"windows/amd64": roslynPackage("win-x64", "+bE9gCtusnlR0SVlFdfc0remupBvkNf8y2NKNp7CrCDEfbZMgCfucEMyQ/c56BxxmVy8nKDxnYpL5KnziLWo1Q==", 66766070),
		"windows/arm64": roslynPackage("win-arm64", "zZd+KlY+3TS8xXd9VNWZ0DRmutD/LaFyEODgHriBo7zLWEniyQVCUqFqCmJPoADzKkgLDxE3rLyWRaG60Mqqnw==", 64246274),
	},
}

const roslynVersion = "5.13.0-1.26514.10"

// roslynPackage is a package on NuGet; size is that of the download.
func roslynPackage(platform, sha512 string, size int64) tools.Package {
	id := "roslyn-language-server." + platform
	program := "tools/net10.0/" + platform + "/Microsoft.CodeAnalysis.LanguageServer"
	if strings.HasPrefix(platform, "win") {
		program += ".exe"
	}
	return tools.Package{URL: "https://api.nuget.org/v3-flatcontainer/" + id + "/" + roslynVersion + "/" + id + "." + roslynVersion + ".nupkg", SHA512: sha512, Program: program, Size: size}
}

func npm(platform, sha512 string, size int64) tools.Package {
	program := "package/lib/tsc"
	if platform[:5] == "win32" {
		program += ".exe"
	}
	return tools.Package{URL: "https://registry.npmjs.org/@typescript/typescript-" + platform + "/-/typescript-" + platform + "-7.0.2.tgz",
		SHA512: "sha512-" + sha512, Program: program, Size: size}
}
