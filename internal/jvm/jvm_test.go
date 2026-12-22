package jvm

import (
	"os"
	"path/filepath"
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
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDescribeGradle(t *testing.T) {
	root := t.TempDir()
	write(t, root, map[string]string{
		"settings.gradle.kts":                  "",
		"app/src/main/java/shop/web/Web.java":  "/* license */\npackage shop.web;\nclass Web {}",
		"app/src/test/java/shop/web/WebT.java": "package shop.web;",
		"core/src/main/java/shop/Orders.java":  "package shop;",
		"core/src/main/java/module-info.java":  "module shop {}",
		"tool/Main.java":                       "class Main {}",
		"core/node_modules/x/Bad.java":         "package x;",
		"odd/wrong/place/Elsewhere.java":       "package not.here;",
	})
	notes, err := Describe(root, Places{JDK: "/jdk"})
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 1 || !strings.Contains(notes[0], "Gradle is not run") {
		t.Errorf("%q", notes)
	}
	b, _ := os.ReadFile(filepath.Join(root, ConfigFile))
	if want := `sources = ["app/src/main/java", "app/src/test/java", "core/src/main/java", "odd/wrong/place", "tool"]`; !strings.Contains(string(b), want) {
		t.Errorf("%s", b)
	}
}

func TestDescribeMaven(t *testing.T) {
	root := t.TempDir()
	write(t, root, map[string]string{"pom.xml": "<project/>", "src/main/java/A.java": "class A {}"})
	notes, err := Describe(root, Places{})
	if err != nil || len(notes) != 2 {
		t.Errorf("%q %v", notes, err)
	}
	if exists(filepath.Join(root, ConfigFile)) {
		t.Error("the server reads POMs by itself")
	}
}

func TestFind(t *testing.T) {
	home := t.TempDir()
	write(t, home, map[string]string{
		".jdks/a/release": "JAVA_VERSION=\"1.8.0_402\"\n", ".jdks/a/jre/lib/rt.jar": "",
		".jdks/b/release": "IMPLEMENTOR=\"x\"\nJAVA_VERSION=\"21.0.2\"\n", ".jdks/b/lib/modules": "",
		".jdks/c/release":  "JAVA_VERSION=\"25\"\n", // nothing else: no JDK
		".m2/settings.xml": "<settings><localRepository>${user.home}/libs</localRepository><servers><server><password>x</password></server></servers></settings>",
		"libs/a/a.jar":     "",
	})
	list, _ := filepath.Glob(filepath.Join(home, ".jdks", "*"))
	if got := newest(list); got != filepath.Join(home, ".jdks", "b") {
		t.Errorf("%s", got)
	}
	write(t, home, map[string]string{"java-23-openjdk/lib/modules": "x"})
	arch := Places{JDK: newest(append(list, filepath.Join(home, "java-23-openjdk")))}
	if err := arch.Complete(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if n, told := versionOf(arch.JDK); n != 23 || !told || !exists(filepath.Join(arch.JDK, "lib", "modules")) {
		t.Errorf("%d %v %s", n, told, arch.JDK)
	}
	p := Places{Repository: repository(home)}
	if p.Repository != filepath.Join(home, "libs") {
		t.Errorf("%s", p.Repository)
	}
	before := p.Downloaded()
	write(t, home, map[string]string{"libs/b/b.jar": ""})
	if before == "" || p.Downloaded() == before {
		t.Error("another library is not noticed")
	}
}
