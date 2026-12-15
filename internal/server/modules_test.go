package server

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/igorrius/rabbithole/internal/config"
	"github.com/igorrius/rabbithole/internal/modules"
	"github.com/igorrius/rabbithole/internal/store"
)

func TestModules(t *testing.T) {
	f, _ := analyzing(t, stubAnalyzer{})
	f.waitState(t, "ready")
	dir := t.TempDir()
	f.srv.d.ConfigDir, f.srv.d.Modules, f.srv.d.OwnModules = dir, modules.Builtin(), modules.NewStore(filepath.Join(dir, "modules"))
	list := func() map[string]moduleInfo {
		out := map[string]moduleInfo{}
		for _, m := range decode[[]moduleInfo](t, f.do(t, "GET", "/api/modules", nil)) {
			out[m.ID] = m
		}
		return out
	}
	l := list()
	if h := l["http"]; !h.On || !h.Used || h.Total != 1 || len(h.Found) != 1 || h.Leads != 1 || !h.Found[0].Leads || h.Found[0].Handler == nil || !slices.Contains(h.LooksFor, "net/http: Handle, HandleFunc") {
		t.Errorf("%+v", h)
	}
	if g := l["grpc"]; g.Total != 0 || g.Found == nil || !slices.Contains(g.LooksFor, "functions that take google.golang.org/grpc.ServiceRegistrar") {
		t.Errorf("%+v", g)
	}
	if rec := f.do(t, "PUT", "/api/modules", map[string]any{"off": []string{"grpc"}}); rec.Code != 204 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	// It stays in this analysis until the routes are updated.
	if g := list()["grpc"]; g.On || !g.Used {
		t.Errorf("%+v", g)
	}
	if c, err := config.Load(dir); err != nil || !slices.Equal(c.ModulesOff, []string{"grpc"}) {
		t.Errorf("%+v, %v", c, err)
	}
	if rec := f.do(t, "PUT", "/api/modules", map[string]any{"off": []string{"nope"}}); rec.Code != 400 {
		t.Errorf("unknown module: %d", rec.Code)
	}
}

func TestOwnModules(t *testing.T) {
	f, _ := analyzing(t, stubAnalyzer{})
	f.waitState(t, "ready")
	dir := t.TempDir()
	f.srv.d.ConfigDir, f.srv.d.Modules, f.srv.d.OwnModules = dir, modules.Builtin(), modules.NewStore(filepath.Join(dir, "modules"))
	find := func(id string) *moduleInfo {
		for _, m := range decode[[]moduleInfo](t, f.do(t, "GET", "/api/modules", nil)) {
			if m.ID == id {
				return &m
			}
		}
		return nil
	}
	code := func(c string) map[string]string { return map[string]string{"code": c} }
	if rec := f.do(t, "POST", "/api/modules", code("export const x = 1")); rec.Code != 422 {
		t.Errorf("not a module: %d %s", rec.Code, rec.Body)
	}
	rec := f.do(t, "POST", "/api/modules", code(modules.Example))
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	id := decode[map[string]string](t, rec)["id"]
	// It is on, but the routes have to be updated.
	if m := find(id); m == nil || !m.On || m.Used || m.Own == nil || m.Own.Version != 1 || m.Own.Code != modules.Example {
		t.Fatalf("%+v", m)
	}
	if rec := f.do(t, "PUT", "/api/modules/"+id, code(modules.Example+"// changed")); rec.Code != 200 || !find(id).Own.Previous {
		t.Errorf("change: %d", rec.Code)
	}
	if rec := f.do(t, "POST", "/api/modules/"+id+"/restore", code("")); rec.Code != 200 || find(id).Own.Code != modules.Example {
		t.Errorf("restore: %d", rec.Code)
	}
	if rec := f.do(t, "DELETE", "/api/modules/http", nil); rec.Code != 404 {
		t.Errorf("a built-in module was deleted: %d", rec.Code)
	}
	if rec := f.do(t, "DELETE", "/api/modules/"+id, nil); rec.Code != 200 || find(id) != nil {
		t.Errorf("delete: %d", rec.Code)
	}
}

func TestDraftsAreAcceptedByAPerson(t *testing.T) {
	f, _ := analyzing(t, stubAnalyzer{})
	f.waitState(t, "ready")
	dir := t.TempDir()
	f.srv.d.ConfigDir, f.srv.d.Modules, f.srv.d.OwnModules = dir, modules.Builtin(), modules.NewStore(filepath.Join(dir, "modules"))
	propose := func(id, module, code string) {
		t.Helper()
		if err := f.srv.d.Store.SaveDraft(t.Context(), f.srv.key, store.Draft{ID: id, Module: module, Code: code, By: "Claude", Found: []byte(`{"total":1}`)}); err != nil {
			t.Fatal(err)
		}
		if err := f.srv.d.Store.ProposeDraft(t.Context(), f.srv.key, id); err != nil {
			t.Fatal(err)
		}
	}
	list := func() []draftInfo { return decode[[]draftInfo](t, f.do(t, "GET", "/api/drafts", nil)) }
	propose("d_1", "", modules.Example)
	if l := list(); len(l) != 1 || l[0].Found.Total != 1 {
		t.Fatalf("%+v", l)
	}
	rec := f.do(t, "POST", "/api/drafts/d_1/accept", map[string]string{})
	if rec.Code != 200 || len(list()) != 0 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	id := decode[map[string]string](t, rec)["id"]
	propose("d_2", id, modules.Example+"// two")
	if l := list(); l[0].Module != id || l[0].Was != "Kafka consumers (Sarama)" {
		t.Errorf("%+v", l)
	}
	if rec := f.do(t, "POST", "/api/drafts/d_2/accept", map[string]string{}); rec.Code != 200 {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
	own, err := f.srv.d.OwnModules.List(t.Context())
	if err != nil || len(own) != 1 || own[0].Version != 2 || own[0].By != "Claude" {
		t.Errorf("%+v, %v", own, err)
	}
	propose("d_3", "", modules.Example)
	if rec := f.do(t, "DELETE", "/api/drafts/d_3", nil); rec.Code != 204 || len(list()) != 0 {
		t.Errorf("discard: %d", rec.Code)
	}
	if rec := f.do(t, "POST", "/api/drafts/d_3/accept", map[string]string{}); rec.Code != 404 {
		t.Errorf("accept a discarded draft: %d", rec.Code)
	}
}
