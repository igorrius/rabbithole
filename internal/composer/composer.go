// Package composer compares the libraries a PHP project asks for with those Composer
// has installed. Composer itself never runs: its scripts can run anything.
package composer

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Lock pins the libraries of a project; Installed is what Composer writes about those
// it has installed, next to them.
const (
	Lock      = "composer.lock"
	Installed = "vendor/composer/installed.json"
)

type library struct{ Name, Version string }

// Check compares the lock file of a project with what is installed in it and returns
// what people should know, or "".
func Check(project string) string {
	var lock struct {
		Packages []library
		Dev      []library `json:"packages-dev"`
	}
	b, err := os.ReadFile(filepath.Join(project, Lock))
	if err != nil || json.Unmarshal(b, &lock) != nil {
		return ""
	}
	wanted := lock.Packages
	b, err = os.ReadFile(filepath.Join(project, filepath.FromSlash(Installed)))
	if err != nil {
		if len(wanted) == 0 {
			return ""
		}
		return "the libraries of composer.lock are not installed, so calls through their types are not followed. composer install brings them"
	}
	have := struct {
		Packages []library
		Dev      *bool
	}{}
	if json.Unmarshal(b, &have) != nil && json.Unmarshal(b, &have.Packages) != nil { // a list alone is of Composer 1
		return ""
	}
	if have.Dev == nil || *have.Dev { // else installed with --no-dev
		wanted = append(wanted, lock.Dev...)
	}
	versions := map[string]string{}
	for _, l := range have.Packages {
		versions[strings.ToLower(l.Name)] = l.Version
	}
	missing, other := 0, 0
	for _, l := range wanted {
		switch v, ok := versions[strings.ToLower(l.Name)]; {
		case !ok:
			missing++
		case v != l.Version:
			other++
		}
	}
	var what []string
	if missing > 0 {
		what = append(what, fmt.Sprintf("%d missing", missing))
	}
	if other > 0 {
		what = append(what, fmt.Sprintf("%d of another version", other))
	}
	if len(what) == 0 {
		return ""
	}
	return fmt.Sprintf("the libraries in vendor are not those of composer.lock: of %d, %s. Calls through their types may not be followed; composer install brings them up to date", len(wanted), strings.Join(what, " and "))
}
