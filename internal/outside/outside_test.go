package outside

import (
	"fmt"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/diffparse"
)

// added is the diff of a new file.
func added(path, src string) diffparse.FileDiff {
	f := diffparse.FileDiff{NewPath: path, Status: diffparse.StatusAdded}
	h := diffparse.Hunk{NewStart: 1}
	for i, l := range strings.Split(strings.TrimSuffix(src, "\n"), "\n") {
		h.Lines = append(h.Lines, diffparse.Line{Kind: diffparse.KindAdd, NewNo: i + 1, Text: l})
		h.NewLines++
	}
	f.Hunks = []diffparse.Hunk{h}
	return f
}

func said(c Change) string {
	var out []string
	for _, m := range Find(c) {
		out = append(out, fmt.Sprintf("%s:%d %s", m.Kind, m.Line, m.Text))
	}
	return strings.Join(out, "\n")
}

func locks(tables string) string {
	return "Locks " + tables + " while all rows are read: if there are many, build indexes CONCURRENTLY and add constraints as NOT VALID first"
}

func TestMigrations(t *testing.T) {
	for name, tt := range map[string]struct{ sql, want string }{
		"drops":           {"DROP TABLE orders;\nALTER TABLE users DROP COLUMN phone;", "migrations:1 Drops the table orders: its data is gone, and code that still uses it fails\nmigrations:2 Drops users.phone: its data is gone, and code that still uses it fails"},
		"renames":         {"ALTER TABLE users RENAME COLUMN phone TO tel;", "migrations:1 Renames users.phone: the version that runs until the deployment ends still uses the old name"},
		"not null":        {"ALTER TABLE users ADD COLUMN IF NOT EXISTS tel text NOT NULL;", "migrations:1 Adds users.tel as NOT NULL without a default: it fails if the table has rows"},
		"with a default":  {"ALTER TABLE users ADD COLUMN tel text NOT NULL DEFAULT '';", ""},
		"nullable":        {"ALTER TABLE users ADD COLUMN tel text;", ""},
		"set not null":    {"ALTER TABLE users\n  ALTER COLUMN tel SET NOT NULL;", "migrations:1 Makes users.tel NOT NULL: it fails if a row has none\nmigrations:1 " + locks("users")},
		"type":            {"ALTER TABLE users ALTER tel TYPE bigint USING tel::bigint;", "migrations:1 Changes the type of users.tel: the table may be rewritten, and is locked meanwhile"},
		"index":           {"CREATE INDEX users_tel ON users (tel);", "migrations:1 " + locks("users")},
		"several locks":   {"CREATE INDEX a ON public.users (tel);\nCREATE INDEX b ON orders USING btree (lower(x));", "migrations:1 " + locks("users, orders")},
		"index aside":     {"CREATE INDEX CONCURRENTLY users_tel ON users (tel);", ""},
		"unique":          {"CREATE UNIQUE INDEX CONCURRENTLY users_tel ON users (lower(tel)) WHERE tel IN ('a');", "migrations:1 Makes users unique by lower(tel): it fails if there are duplicates already"},
		"foreign key":     {"ALTER TABLE users ADD CONSTRAINT x FOREIGN KEY (a) REFERENCES b (id);", "migrations:1 " + locks("users")},
		"key not valid":   {"ALTER TABLE users ADD CONSTRAINT x FOREIGN KEY (a) REFERENCES b (id) NOT VALID;", ""},
		"every row":       {"UPDATE users SET tel = '';\nDELETE FROM users;\nUPDATE users SET tel = '' WHERE id = 1;", "migrations:1 Changes every row of users\nmigrations:2 Deletes every row of users"},
		"new table":       {"CREATE TABLE a (id int);\nCREATE INDEX a_id ON a (id);\nALTER TABLE a ADD COLUMN b int NOT NULL;\nUPDATE a SET b = 1;", ""},
		"rebuilt table":   {"CREATE TABLE users_new (id int);\nINSERT INTO users_new SELECT id FROM users;\nDROP TABLE users;\nALTER TABLE users_new RENAME TO users;", ""},
		"the way back":    {"-- +goose Up\nCREATE TABLE a (id int);\n-- +goose Down\nDROP TABLE b;", ""},
		"comments":        {"-- DROP TABLE orders;\n/* DROP TABLE users; */ SELECT 1;", ""},
		"text and bodies": {"INSERT INTO a VALUES ('x; DROP TABLE orders;');\nCREATE FUNCTION f() RETURNS void AS $$ BEGIN DELETE FROM users; END $$ LANGUAGE plpgsql;", ""},
	} {
		t.Run(name, func(t *testing.T) {
			const path = "db/migrations/0002_x.sql"
			c := Change{Files: []diffparse.FileDiff{added(path, tt.sql)}, New: map[string][]byte{path: []byte(tt.sql)}, Postgres: true}
			if got := said(c); got != tt.want {
				t.Errorf("got\n%s\nwant\n%s", got, tt.want)
			}
		})
	}
	t.Run("another database", func(t *testing.T) {
		const path, sql = "migrations/2.sql", "CREATE INDEX users_tel ON users (tel);"
		if got := said(Change{Files: []diffparse.FileDiff{added(path, sql)}, New: map[string][]byte{path: []byte(sql)}}); got != "" {
			t.Errorf("got %q", got)
		}
	})
	t.Run("not a migration", func(t *testing.T) {
		for _, path := range []string{"queries/orders.sql", "migrations/2.down.sql", "testdata/migrations/1.sql"} {
			if got := said(Change{Files: []diffparse.FileDiff{added(path, "DROP TABLE a;")}, New: map[string][]byte{path: []byte("DROP TABLE a;")}}); got != "" {
				t.Errorf("%s: got %q", path, got)
			}
		}
	})
	t.Run("an old one", func(t *testing.T) {
		const path = "migrations/0001_x.sql"
		f := diffparse.FileDiff{OldPath: path, NewPath: path, Status: diffparse.StatusModified, Hunks: []diffparse.Hunk{{NewStart: 3, NewLines: 1, Lines: []diffparse.Line{{Kind: diffparse.KindCtx, NewNo: 3}, {Kind: diffparse.KindAdd, NewNo: 4, Text: "x"}}}}}
		if got, want := said(Change{Files: []diffparse.FileDiff{f}, New: map[string][]byte{path: []byte("a\nb\nc\nx int\n")}}), "migrations:4 Changes a migration that exists already: where it has run, it will not run again"; got != want {
			t.Errorf("got %q", got)
		}
	})
}

func TestDependencies(t *testing.T) {
	const old = `module m

go 1.24

require (
	example.com/a v1.2.0
	example.com/b v1.5.0
	example.com/c v1.0.0
	example.com/d v1.0.0 // indirect
)
`
	const now = `module m

go 1.25

require (
	example.com/a v1.3.0
	example.com/b v1.4.0
	example.com/c/v2 v2.1.0
	example.com/e v0.1.0
	example.com/f v1.0.0 // indirect
)

replace example.com/a => ../a
`
	f := diffparse.FileDiff{OldPath: "go.mod", NewPath: "go.mod", Status: diffparse.StatusModified, Hunks: []diffparse.Hunk{{}}}
	got := said(Change{Files: []diffparse.FileDiff{f}, Old: map[string][]byte{"go.mod": []byte(old)}, New: map[string][]byte{"go.mod": []byte(now)}})
	want := `dependencies:3 Needs Go 1.25 now, it was 1.24
dependencies:7 example.com/b goes back from v1.5.0 to v1.4.0
dependencies:8 example.com/c goes from v1 to v2: a major version may break what uses it
dependencies:9 New dependency example.com/e v0.1.0
dependencies:13 example.com/a is replaced by ../a`
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}

	old2, now2 := `{"dependencies": {"react": "^18.2.0"}}`, "{\n  \"dependencies\": {\n    \"react\": \"^19.0.0\",\n    \"left-pad\": \"1.0.0\"\n  }\n}\n"
	f.OldPath, f.NewPath = "web/package.json", "web/package.json"
	got = said(Change{Files: []diffparse.FileDiff{f}, Old: map[string][]byte{f.OldPath: []byte(old2)}, New: map[string][]byte{f.NewPath: []byte(now2)}})
	want = "dependencies:3 react goes from 18 to 19: a major version may break what uses it\ndependencies:4 New dependency left-pad 1.0.0"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestSettings(t *testing.T) {
	f := added("a.go", "package a\n\nvar x = os.Getenv(\"SHOP_URL\")\nvar y = os.Getenv(\"SHOP_KEY\") + getenv(\"SHOP_KEY\")\ntype c struct { N int `env:\"SHOP_LIMIT,required\"` }\n")
	tests := added("a_test.go", "package a\nvar z = os.Getenv(\"SHOP_TEST\")\n")
	files := []diffparse.FileDiff{f, tests}
	if got := strings.Join(SettingNames(files), " "); got != "SHOP_KEY SHOP_LIMIT SHOP_URL" {
		t.Errorf("names %q", got)
	}
	got := said(Change{Files: files, Unknown: map[string]bool{"SHOP_KEY": true, "SHOP_LIMIT": true}})
	want := "settings:4 Reads SHOP_KEY, which no other file of the repository mentions: is it set where this will run?\nsettings:5 Reads SHOP_LIMIT, which no other file of the repository mentions: is it set where this will run?"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestSettingReadInTwoFiles(t *testing.T) {
	a := added("a.go", "package a\n\nvar x = os.Getenv(\"SHOP_KEY\")\n")
	b := added("b.go", "package a\n\nvar y = os.Getenv(\"SHOP_KEY\")\n")
	got := said(Change{Files: []diffparse.FileDiff{a, b}, Unknown: map[string]bool{"SHOP_KEY": true}})
	if want := "settings:3 Reads SHOP_KEY, which no other file of the repository mentions: is it set where this will run?"; got != want {
		t.Errorf("got\n%s", got)
	}
}
