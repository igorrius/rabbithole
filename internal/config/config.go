// Package config reads and writes rabbithole's settings: config.json, which is
// safe to show to anyone, and credentials.json, which is not.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/igorrius/rabbithole/internal/looks"
)

const (
	version    = 1
	configFile = "config.json"
)

// ErrInvalid marks settings that cannot be accepted.
var ErrInvalid = errors.New("invalid settings")

// Defaults apply to every review that does not choose for itself.
type Defaults struct {
	Provider        string `json:"provider"`
	Model           string `json:"model"`                  // for the change as a whole; empty: not chosen yet
	FastProvider    string `json:"fastProvider,omitempty"` // of FastModel; empty: Provider
	FastModel       string `json:"fastModel"`              // for questions while reading; empty: the same as Model
	ExplainLanguage string `json:"explainLanguage"`
	ReportLanguage  string `json:"reportLanguage"`
}

// Provider holds what is not secret about the access to a provider.
type Provider struct {
	Auth   string `json:"auth"`             // how to sign in, see guide.AuthMethod
	Binary string `json:"binary,omitempty"` // executable to use instead of the one in PATH
	// Name is what the user calls a connection, see guide.Connections.
	Name string `json:"name,omitempty"`
	// URL is the address of the API. Its key is saved for this address only, see SecretName.
	URL string `json:"url,omitempty"`
	// AllowRetention lets questions go to services that keep data, see guide.RetentionChoice.
	AllowRetention bool `json:"allowRetention,omitempty"`
}

// Model is a model of a provider.
type Model struct {
	Provider string `json:"provider"`
	ID       string `json:"id"`
}

const recentModels = 5

// Remember puts models to the front of those chosen lately.
func (c *Config) Remember(models ...Model) {
	var list []Model
	for _, m := range append(models, c.RecentModels...) {
		if !slices.Contains(list, m) && len(list) < recentModels {
			list = append(list, m)
		}
	}
	c.RecentModels = list
}

// Config is the content of config.json.
type Config struct {
	Version   int                 `json:"version"`
	Defaults  Defaults            `json:"defaults"`
	Providers map[string]Provider `json:"providers"`
	// RecentModels were chosen lately in any review, the latest first.
	RecentModels []Model `json:"recentModels,omitempty"`
	// ModulesOff are the IDs of entry point modules that are turned off; new ones are on.
	ModulesOff []string `json:"modulesOff,omitempty"`
	// MarkersOff are the IDs of the kinds of markers that are not shown; new ones are on.
	MarkersOff []string `json:"markersOff,omitempty"`
	// NoUpdateCheck turns off looking for new releases while a review is open.
	NoUpdateCheck bool `json:"noUpdateCheck,omitempty"`
	// Looks are the subjects the user lets the guide look at, besides the built-in ones.
	Looks []looks.Look `json:"looks,omitempty"`
}

// Load reads config.json from dir; without the file it returns the built-in defaults.
func Load(dir string) (Config, error) {
	lang := localeLanguage()
	c := Config{Version: version, Defaults: Defaults{ExplainLanguage: lang, ReportLanguage: lang}}
	if err := readJSON(filepath.Join(dir, configFile), &c, &c.Version); err != nil {
		return Config{}, err
	}
	if c.Providers == nil {
		c.Providers = map[string]Provider{}
	}
	return c, nil
}

// Update changes config.json; other processes see either the old or the new file.
func Update(dir string, change func(*Config)) error {
	return locked(dir, func() error {
		c, err := Load(dir)
		if err != nil {
			return err
		}
		change(&c)
		return writeJSON(filepath.Join(dir, configFile), c, 0o644)
	})
}

// Validate checks languages; an empty one means "not set".
func (d Defaults) Validate() error {
	for _, tag := range []string{d.ExplainLanguage, d.ReportLanguage} {
		if tag != "" && !ValidLanguage(tag) {
			return fmt.Errorf("%w: %q is not a language tag such as uk or pt-BR", ErrInvalid, tag)
		}
	}
	return nil
}

var languageTag = regexp.MustCompile(`^[a-zA-Z]{2,3}(-[a-zA-Z0-9]{2,8})*$`)

// ValidLanguage reports whether tag looks like a BCP 47 language tag.
func ValidLanguage(tag string) bool { return len(tag) <= 35 && languageTag.MatchString(tag) }

// localeLanguage is the language of the user's locale, or English.
func localeLanguage() string {
	for _, name := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := os.Getenv(name); v != "" {
			lang, _, _ := strings.Cut(strings.FieldsFunc(v+".", func(r rune) bool { return r == '.' || r == '@' })[0], "_")
			if len(lang) == 2 && ValidLanguage(lang) {
				return strings.ToLower(lang)
			}
			return "en"
		}
	}
	return "en"
}

// readJSON fills v from a file if it exists. Errors never quote the content.
func readJSON(path string, v any, fileVersion *int) error {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read settings: %w", err)
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return fmt.Errorf("%s is not valid JSON; fix or delete it", path)
	}
	if *fileVersion > version {
		return fmt.Errorf("%s was written by a newer rabbithole; run `rabbithole update`", path)
	}
	*fileVersion = version
	return nil
}

func writeJSON(path string, v any, mode os.FileMode) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("write settings: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*") // private from the start
	if err != nil {
		return fmt.Errorf("write settings: %w", err)
	}
	defer os.Remove(tmp.Name()) // gone already after a successful rename
	_, err = tmp.Write(append(raw, '\n'))
	if err := errors.Join(err, tmp.Chmod(mode), tmp.Sync(), tmp.Close()); err != nil {
		return fmt.Errorf("write settings: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("write settings: %w", err)
	}
	return nil
}
