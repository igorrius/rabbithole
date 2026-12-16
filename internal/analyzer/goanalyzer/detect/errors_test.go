package detect

import "testing"

func TestErrors(t *testing.T) {
	check(t, "errors", "strconv errors os fmt strings net/http encoding/json crypto/sha256 log", "func work() error { return nil }\nfunc load() (int, error) { return 0, nil }", []example{
		{"blank result", "func f() int { n, _ := strconv.Atoi(\"1\"); return n }", "func f() => strconv.Atoi is ignored"},
		{"blank call", "func f() {\n_ = work()\n}", "_ = work() => work is ignored"},
		{"blank error", "func f() {\nerr := work()\n_ = err\n}", "_ = err => thrown away"},
		{"dropped", "func f() {\nwork()\n}", "work() => work is ignored"},
		{"explained", "func f() {\n_ = work() // the next run repairs it\n}", ""},
		{"explained above", "func f() {\n// the next run repairs it\n_ = work()\n}", ""},
		{"returned", "func f() error { return work() }", ""},
		{"other blank", "func f() error { _, err := load(); return err }", ""},
		{"type assertion", "func f(x any) int { n, _ := x.(int); return n }", ""},
		{"cleanup", "func f(x *os.File) { _ = x.Close(); defer x.Close() }", ""},
		{"printing", "func f() { fmt.Println(1); var b strings.Builder; b.WriteString(\"x\"); fmt.Fprintf(&b, \"x\") }", ""},
		{"hash", "func f() { h := sha256.New(); h.Write(nil) }", ""},
		{"answer", "func f(w http.ResponseWriter) { _ = json.NewEncoder(w).Encode(1); w.Write(nil) }", ""},

		{"nil instead", "func f() error {\nif err := work(); err != nil {\nreturn nil\n}\nreturn nil\n}", "return nil => caller gets nil"},
		{"nil with value", "func f() (int, error) {\nn, err := load()\nif err != nil {\nreturn 0, nil\n}\nreturn n, nil\n}", "return 0, nil => caller gets nil"},
		{"another answer", "func f() (string, error) {\nif err := work(); err != nil {\nreturn \"not found\", nil\n}\nreturn \"\", nil\n}", ""},
		{"logged", "func f() error {\nif err := work(); err != nil {\nlog.Print(err)\nreturn nil\n}\nreturn nil\n}", ""},
		{"known error", "func f() error {\nif err := work(); errors.Is(err, os.ErrNotExist) {\nreturn nil\n}\nreturn nil\n}", ""},
		{"nil explained", "func f() error {\nif err := work(); err != nil {\n// it is optional\nreturn nil\n}\nreturn nil\n}", ""},
		{"no error result", "func f() bool {\nif err := work(); err != nil {\nreturn false\n}\nreturn true\n}", ""},
		{"nil in a literal", "func f() error {\ng := func() *int {\nif err := work(); err != nil {\nreturn nil\n}\nreturn nil\n}\ng()\nreturn nil\n}", ""},
		{"empty block", "func f() {\nif err := work(); err != nil {\n}\n}", "if err := work() => then ignored"},
		{"continue", "func f() {\nfor range 3 {\nif err := work(); err != nil {\ncontinue\n}\n}\n}", "if err := work() => skipped"},

		{"recover", "func f() {\ndefer func() {\nrecover()\n}()\n}", "recover() => panic is swallowed"},
		{"blank recover", "func f() {\ndefer func() {\n_ = recover()\n}()\n}", "_ = recover() => panic is swallowed"},
		{"recover without a look", "func f() {\ndefer func() {\nif r := recover(); r != nil {\nprintln(1)\n}\n}()\n}", "if r := recover() => panic is swallowed"},
		{"recover logged", "func f() {\ndefer func() {\nif r := recover(); r != nil {\nlog.Print(r)\n}\n}()\n}", ""},
	})
	if got := find(t, "p_test.go", "package p\n\nfunc work() error { return nil }\nfunc f() { _ = work() }\n"); len(got) > 0 {
		t.Errorf("in a test: %q", got)
	}
}
