package gitx

import (
	"reflect"
	"testing"
)

func TestGrep(t *testing.T) {
	repo := newTestRepo(t)
	repo.commit(map[string]string{"a.go": "x := Getenv(\"A_B\") + Getenv(\"A_B\")\n", ".env": "A_B=1\nC=2\n"}, "x")
	r, err := Open(t.Context(), repo.dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		expr  string
		paths []string
		want  []string
	}{
		{`Getenv\("[A-Z_]+"`, []string{"*.go"}, []string{`Getenv("A_B"`}},
		{`(A_B|D)=`, []string{".", ":!*.go"}, []string{"A_B="}},
		{`nothing`, nil, nil},
	} {
		if got, err := r.Grep(t.Context(), "HEAD", tt.expr, tt.paths...); err != nil || !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: %q %v", tt.expr, got, err)
		}
	}
	if _, err := r.Grep(t.Context(), "nowhere", "x"); err == nil {
		t.Error("no error for a commit that is not there")
	}
}
