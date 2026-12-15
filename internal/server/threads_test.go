package server

import (
	"encoding/json"
	"testing"
)

func TestThreads(t *testing.T) {
	f := newFixture(t, nil)
	list := func() []json.RawMessage { return decode[[]json.RawMessage](t, f.do(t, "GET", "/api/threads", nil)) }
	if l := list(); l == nil || len(l) != 0 {
		t.Errorf("at first: %v", l)
	}
	if rec := f.do(t, "PUT", "/api/threads/one", map[string]int{"n": 1}); rec.Code != 204 {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	if l := list(); len(l) != 1 || string(l[0]) != `{"n":1}` {
		t.Errorf("saved: %s", l)
	}
	if rec := f.do(t, "DELETE", "/api/threads/one", nil); rec.Code != 204 || len(list()) != 0 {
		t.Errorf("delete: %d, left %s", rec.Code, list())
	}
}
