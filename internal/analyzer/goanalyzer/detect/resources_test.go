package detect

import "testing"

func TestResources(t *testing.T) {
	const decls = "var client = &http.Client{Timeout: 1}\nfunc keep(x any) {}"
	check(t, "resources", "net/http io os context database/sql encoding/json time bufio", decls, []example{
		{"open body", "func f() error {\nresp, err := client.Get(\"x\")\nif err != nil {\nreturn err\n}\nreturn json.NewDecoder(resp.Body).Decode(new(int))\n}", "resp, err := => resp.Body is never closed"},
		{"closed body", "func f() error {\nresp, err := client.Get(\"x\")\nif err != nil {\nreturn err\n}\ndefer resp.Body.Close()\n_, err = io.ReadAll(resp.Body)\nreturn err\n}", ""},
		{"closed in a literal", "func f() {\nresp, _ := client.Get(\"x\")\ndefer func() { _ = resp.Body.Close() }()\n}", ""},
		{"only the status", "func f() int {\nresp, _ := client.Get(\"x\")\nreturn resp.StatusCode\n}", "resp, _ := => never closed"},
		{"no name", "func f() error {\n_, err := client.Get(\"x\")\nreturn err\n}", "_, err := => never closed"},
		{"returned", "func f() (*http.Response, error) {\nresp, err := client.Get(\"x\")\nreturn resp, err\n}", ""},
		{"body returned", "func f() io.ReadCloser {\nresp, _ := client.Get(\"x\")\nreturn resp.Body\n}", ""},
		{"given away", "func f() {\nresp, _ := client.Get(\"x\")\nkeep(resp.Body)\n}", ""},
		{"file", "func f() {\nx, _ := os.Open(\"x\")\nio.Copy(io.Discard, x)\n}", "x, _ := => x is never closed"},
		{"closed file", "func f() {\nx, _ := os.Open(\"x\")\ndefer x.Close()\nbufio.NewReader(x)\n}", ""},
		{"stored file", "type s struct{ x *os.File }\nfunc f() *s {\nx, _ := os.Open(\"x\")\nreturn &s{x: x}\n}", ""},
		{"rows", "func f(db *sql.DB) {\nrows, _ := db.Query(\"x\")\ndefer rows.Close()\nfor rows.Next() {\n}\n}", "rows, _ := => rows.Err() is never checked"},
		{"open rows", "func f(db *sql.DB) error {\nrows, _ := db.Query(\"x\")\nfor rows.Next() {\n}\nreturn rows.Err()\n}", "rows, _ := => never closed"},
		{"good rows", "func f(db *sql.DB) error {\nrows, _ := db.Query(\"x\")\ndefer rows.Close()\nfor rows.Next() {\n}\nreturn rows.Err()\n}", ""},
		{"lost cancel", "func f(ctx context.Context) {\nctx, _ = context.WithTimeout(ctx, 1)\nkeep(ctx)\n}", "ctx, _ = => cancel function"},
		{"kept cancel", "func f(ctx context.Context) {\nctx, cancel := context.WithTimeout(ctx, 1)\ndefer cancel()\nkeep(ctx)\n}", ""},

		{"client", "var c = &http.Client{}", "var c = => no Timeout"},
		{"client with a timeout", "var c = http.Client{Timeout: time.Second}", ""},
		{"timeout set later", "func f() *http.Client {\nc := &http.Client{}\nc.Timeout = 1\nreturn c\n}", ""},
		{"timeout of the request", "var c = &http.Client{}\nfunc f(ctx context.Context) {\nr, _ := http.NewRequestWithContext(ctx, \"GET\", \"x\", nil)\nkeep(r)\n}", ""},
		{"default client", "func f() {\nr, _ := http.Get(\"x\")\nkeep(r)\n}", "r, _ := http.Get => http.Get has no timeout"},
		{"server", "var s = http.Server{Addr: \":1\"}", "var s = => ReadHeaderTimeout"},
		{"plain serve", "func f() error { return http.ListenAndServe(\":1\", nil) }", "func f() => ListenAndServe has no timeouts"},
	})
}
