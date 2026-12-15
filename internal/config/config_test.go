package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func TestDefaultsWithoutFile(t *testing.T) {
	t.Setenv("LC_ALL", "")
	t.Setenv("LC_MESSAGES", "")
	t.Setenv("LANG", "uk_UA.UTF-8")
	dir := t.TempDir()
	c, err := Load(dir)
	if err != nil || c.Defaults.ExplainLanguage != "uk" || c.Defaults.ReportLanguage != "uk" || c.Defaults.Provider != "" || c.Defaults.Model != "" {
		t.Errorf("config = %+v, %v", c, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "config.json")); err == nil {
		t.Error("reading created the file")
	}
	for _, lang := range []string{"C", "C.UTF-8", "POSIX", "", "???"} {
		t.Setenv("LANG", lang)
		if c, _ := Load(dir); c.Defaults.ExplainLanguage != "en" {
			t.Errorf("LANG=%q gives %q", lang, c.Defaults.ExplainLanguage)
		}
	}
}

func TestUpdateRoundTrip(t *testing.T) {
	dir := t.TempDir()
	if err := Update(dir, func(c *Config) {
		c.Defaults = Defaults{Provider: "claude", Model: "opus", ExplainLanguage: "uk", ReportLanguage: "en"}
		c.Providers["claude"] = Provider{Auth: "token"}
	}); err != nil {
		t.Fatal(err)
	}
	if err := Update(dir, func(c *Config) { c.Defaults.Model = "sonnet" }); err != nil {
		t.Fatal(err)
	}
	c, err := Load(dir)
	if err != nil || c.Defaults != (Defaults{Provider: "claude", Model: "sonnet", ExplainLanguage: "uk", ReportLanguage: "en"}) || c.Providers["claude"].Auth != "token" {
		t.Errorf("config = %+v, %v", c, err)
	}
}

func TestConcurrentUpdatesAreKept(t *testing.T) {
	dir := t.TempDir()
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			if err := Update(dir, func(c *Config) { c.Providers[string(rune('a'+i))] = Provider{Auth: "x"} }); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if c, err := Load(dir); err != nil || len(c.Providers) != 20 {
		t.Errorf("%d providers, %v", len(c.Providers), err)
	}
}

func TestNewerAndBrokenFilesAreNotTouched(t *testing.T) {
	for name, content := range map[string]string{"newer": `{"version": 99, "x": "sk-secret"}`, "broken": `{"version": 1, "x": "sk-secret"`} {
		for _, file := range []string{"config.json", "credentials.json"} {
			t.Run(name+" "+file, func(t *testing.T) {
				dir := t.TempDir()
				path := filepath.Join(dir, file)
				if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
				err := Update(dir, func(*Config) {})
				if file == "credentials.json" {
					err = SaveSecret(dir, "claude", "v")
				}
				if err == nil || !strings.Contains(err.Error(), file) || strings.Contains(err.Error(), "sk-secret") {
					t.Errorf("err = %v", err)
				}
				if b, _ := os.ReadFile(path); string(b) != content {
					t.Errorf("file was changed: %s", b)
				}
			})
		}
	}
}

func TestSecrets(t *testing.T) {
	dir := t.TempDir()
	if s, err := LoadSecret(dir, "claude"); s != "" || err != nil {
		t.Errorf("nothing saved yet: %q, %v", s, err)
	}
	path := filepath.Join(dir, "credentials.json")
	if err := os.WriteFile(path, []byte(`{"version":1,"secrets":{"other":"keep"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := SaveSecret(dir, "claude", "sk-token"); err != nil {
		t.Fatal(err)
	}
	if err := Update(dir, func(c *Config) { c.Defaults.Provider = "claude" }); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"claude": "sk-token", "other": "keep"} {
		if s, err := LoadSecret(dir, id); s != want || err != nil {
			t.Errorf("%s = %q, %v", id, s, err)
		}
	}
	fi, err := os.Stat(path)
	if err != nil || (runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600) {
		t.Errorf("credentials.json: %v, %v", fi.Mode(), err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "config.json")); strings.Contains(string(b), "sk-token") || !json.Valid(b) {
		t.Errorf("config.json: %s", b)
	}
	if err := SaveSecret(dir, "claude", ""); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); strings.Contains(string(b), "claude") {
		t.Errorf("an empty secret must be removed: %s", b)
	}
}

func TestLeftoverLockDoesNotBlock(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".lock"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Update(dir, func(*Config) {}); err != nil {
		t.Error(err)
	}
}

func TestValidLanguage(t *testing.T) {
	for tag, want := range map[string]bool{"uk": true, "en": true, "pt-BR": true, "zh-Hant": true, "": false, "ukrainian language": false, "x": false, "uk\nignore": false} {
		if got := ValidLanguage(tag); got != want {
			t.Errorf("%q = %v", tag, got)
		}
	}
	if !errors.Is(Defaults{ExplainLanguage: "?"}.Validate(), ErrInvalid) {
		t.Error("bad language accepted")
	}
}

func TestSecretsBelongToAnAddress(t *testing.T) {
	dir := t.TempDir()
	const a, b = "https://a.example.com/v1", "https://b.example.com/v1"
	if err := SaveSecret(dir, SecretName("api", a), "for a"); err != nil {
		t.Fatal(err)
	}
	for url, want := range map[string]string{a: "for a", b: "", "": ""} {
		if s, err := LoadSecret(dir, SecretName("api", url)); s != want || err != nil {
			t.Errorf("%q: %q, %v", url, s, err)
		}
	}
	if SecretName("claude", "") != "claude" {
		t.Error("tokens saved by earlier versions are lost")
	}
}
