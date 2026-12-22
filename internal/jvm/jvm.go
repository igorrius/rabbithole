// Package jvm describes a Java project to java-analyzer without Maven and Gradle,
// which run what a project tells them to. The server reads POMs by itself; for all
// other projects the directories with sources are found here, by the packages the
// files declare. Nothing is run: the JDK and the libraries Maven has downloaded are
// only read.
package jvm

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

// ConfigFile is the project file of java-analyzer. One of the project itself has to be
// deleted before Describe writes another.
const ConfigFile = "java-analyzer.toml"

// Places are where Java keeps things on this computer; "" for what is not there.
type Places struct {
	JDK        string
	Repository string // of Maven, with downloaded libraries
}

// Find looks for them without running anything.
func Find() Places {
	home, _ := os.UserHomeDir()
	return Places{JDK: newest(jdks(home)), Repository: repository(home)}
}

// jdks lists where a JDK may be.
func jdks(home string) []string {
	var out []string
	if d := os.Getenv("JAVA_HOME"); filepath.IsAbs(d) {
		out = append(out, d)
	}
	if p, err := exec.LookPath("java"); err == nil && filepath.IsAbs(p) {
		if real, err := filepath.EvalSymlinks(p); err == nil {
			out = append(out, filepath.Dir(filepath.Dir(real)))
		}
	}
	patterns := []string{"/usr/lib/jvm/*", "/Library/Java/JavaVirtualMachines/*/Contents/Home"}
	if home != "" {
		for _, p := range []string{".sdkman/candidates/java/*", ".jdks/*", ".gradle/jdks/*", ".gradle/jdks/*/*", ".local/share/mise/installs/java/*", ".asdf/installs/java/*", "Library/Java/JavaVirtualMachines/*/Contents/Home"} {
			patterns = append(patterns, filepath.Join(home, filepath.FromSlash(p)))
		}
	}
	if runtime.GOOS == "windows" {
		for _, vendor := range []string{"Java", "Eclipse Adoptium", "Microsoft", "Zulu", "Amazon Corretto", "BellSoft"} {
			patterns = append(patterns, filepath.Join(os.Getenv("ProgramFiles"), vendor, "*"))
		}
	}
	for _, p := range patterns {
		list, _ := filepath.Glob(p)
		out = append(out, list...)
	}
	return out
}

var (
	version = regexp.MustCompile(`(?m)^JAVA_VERSION="(?:1\.)?(\d+)`)
	// named finds the version in names such as java-11-openjdk and jdk-21.0.2.
	named = regexp.MustCompile(`^(?:java|jdk|jre|openjdk|temurin|zulu|corretto)-?(?:1\.)?(\d+)`)
)

// versionOf returns the version of a JDK, 0 if it is not known. Packages of Arch Linux
// have no file that tells it; told is false for them.
func versionOf(dir string) (n int, told bool) {
	b, _ := os.ReadFile(filepath.Join(dir, "release"))
	if m := version.FindSubmatch(b); m != nil {
		n, _ = strconv.Atoi(string(m[1]))
		return n, true
	}
	if m := named.FindStringSubmatch(filepath.Base(dir)); m != nil {
		n, _ = strconv.Atoi(m[1])
	}
	return n, false
}

// Complete makes a stand-in in home for a JDK that does not tell its version, as the
// server takes none without it: links to the real one, and the missing file.
func (p *Places) Complete(home string) error {
	if p.JDK == "" {
		return nil
	}
	n, told := versionOf(p.JDK)
	if told {
		return nil
	}
	dir := filepath.Join(home, "jdk")
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("prepare the JDK: %w", err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("prepare the JDK: %w", err)
	}
	for _, name := range []string{"lib", "jre"} {
		if exists(filepath.Join(p.JDK, name)) {
			if err := os.Symlink(filepath.Join(p.JDK, name), filepath.Join(dir, name)); err != nil {
				return fmt.Errorf("prepare the JDK: %w", err)
			}
		}
	}
	text := fmt.Sprintf("JAVA_VERSION=\"%d\"\n", n)
	if n < 9 {
		text = fmt.Sprintf("JAVA_VERSION=\"1.%d.0\"\n", n)
	}
	if err := os.WriteFile(filepath.Join(dir, "release"), []byte(text), 0o600); err != nil {
		return fmt.Errorf("prepare the JDK: %w", err)
	}
	p.JDK = dir
	return nil
}

// newest returns the JDK with the highest version: it knows what older ones do.
func newest(dirs []string) string {
	best, found := 0, ""
	for _, d := range dirs {
		if !exists(filepath.Join(d, "lib", "modules")) && !exists(filepath.Join(d, "jre", "lib", "rt.jar")) && !exists(filepath.Join(d, "lib", "rt.jar")) {
			continue
		}
		if n, _ := versionOf(d); n > best {
			best, found = n, d
		}
	}
	return found
}

// repository is the local one of Maven. Of its settings only the place is read; they
// may hold passwords.
func repository(home string) string {
	if home == "" {
		return ""
	}
	dir := filepath.Join(home, ".m2", "repository")
	if b, err := os.ReadFile(filepath.Join(home, ".m2", "settings.xml")); err == nil {
		var s struct {
			Local string `xml:"localRepository"`
		}
		if xml.Unmarshal(b, &s) == nil {
			if d := strings.ReplaceAll(strings.TrimSpace(s.Local), "${user.home}", home); filepath.IsAbs(d) {
				dir = d
			}
		}
	}
	if !exists(dir) {
		return ""
	}
	return dir
}

// Downloaded changes when Maven downloads another library.
func (p Places) Downloaded() string {
	if p.Repository == "" {
		return ""
	}
	h := sha256.New()
	_ = filepath.WalkDir(p.Repository, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(path, ".jar") {
			fmt.Fprintln(h, path)
		}
		return nil
	})
	return hex.EncodeToString(h.Sum(nil)[:8])
}

// Describe prepares an exported project. Notes say what will be missing.
func Describe(root string, p Places) (notes []string, err error) {
	if p.JDK == "" {
		notes = append(notes, "no JDK was found, so calls through types of Java itself, such as List, are not followed")
	}
	var files []string
	maven, gradle := false, false
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		switch name := d.Name(); {
		case err != nil:
			return err
		case d.IsDir() && path != root && (name == "node_modules" || strings.HasPrefix(name, ".")):
			return filepath.SkipDir
		case !d.Type().IsRegular():
		case name == "pom.xml":
			maven = true
		case strings.HasPrefix(name, "build.gradle"), strings.HasPrefix(name, "settings.gradle"):
			gradle = true
		case strings.HasSuffix(name, ".java"):
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read the Java project: %w", err)
	}
	if maven {
		if p.Repository == "" {
			notes = append(notes, "Maven has not downloaded any libraries, so calls through their types are not followed")
		}
		return notes, nil
	}
	if gradle {
		notes = append(notes, "Gradle is not run, so calls through types of libraries are not followed")
	}
	roots := sources(root, files)
	if len(roots) == 0 {
		return notes, nil
	}
	quoted := make([]string, len(roots))
	for i, r := range roots {
		quoted[i] = strconv.Quote(r)
	}
	text := "[[module]]\nname = \"project\"\nroot = \".\"\nsources = [" + strings.Join(quoted, ", ") + "]\n"
	if err := os.WriteFile(filepath.Join(root, ConfigFile), []byte(text), 0o600); err != nil {
		return nil, fmt.Errorf("describe the Java project: %w", err)
	}
	return notes, nil
}

var pkg = regexp.MustCompile(`(?m)^\s*package\s+([\w.]+)\s*;`)

// sources returns the directories packages start in, relative to root: of
// app/src/main/java/shop/Orders.java with "package shop;" it is app/src/main/java.
func sources(root string, files []string) []string {
	seen := map[string]bool{}
	for _, f := range files {
		rel, err := filepath.Rel(root, filepath.Dir(f))
		if err != nil {
			continue
		}
		dir := filepath.ToSlash(rel)
		if name := declared(f); name != "" {
			path := strings.ReplaceAll(name, ".", "/")
			if dir == path {
				dir = "."
			} else if short, ok := strings.CutSuffix(dir, "/"+path); ok {
				dir = short
			}
		}
		seen[dir] = true
	}
	var out []string
	for d := range seen {
		// A directory within another one would be read twice.
		inner := false
		for p := d; p != "." && !inner; {
			i := strings.LastIndexByte(p, '/')
			if i < 0 {
				p = "."
			} else {
				p = p[:i]
			}
			inner = seen[p]
		}
		if !inner {
			out = append(out, d)
		}
	}
	slices.Sort(out)
	return out
}

// declared returns the package of a file; it stands near the start, after a license.
func declared(file string) string {
	f, err := os.Open(file)
	if err != nil {
		return ""
	}
	defer func() { _ = f.Close() }()
	b, _ := io.ReadAll(io.LimitReader(f, 16<<10))
	if m := pkg.FindSubmatch(b); m != nil {
		return string(m[1])
	}
	return ""
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
