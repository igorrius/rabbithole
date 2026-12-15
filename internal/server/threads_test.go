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

func TestTaskIsKeptAndGivenToTheGuide(t *testing.T) {
	f, ts, _ := guideFixture(t, answering{}, "opus")
	if _, ev := ask(t, f, ts, `{"kind":"task"}`); ev[len(ev)-1].Kind != "error" {
		t.Errorf("without a task: %+v", ev)
	}
	if rec := f.do(t, "PUT", "/api/task", taskBody{"Sort orders"}); rec.Code != 204 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if got := decode[taskBody](t, f.do(t, "GET", "/api/task", nil)); got.Text != "Sort orders" {
		t.Errorf("%+v", got)
	}
	if _, ev := ask(t, f, ts, `{"kind":"task"}`); ev[len(ev)-1].Kind != "done" {
		t.Errorf("%+v", ev)
	}
}
