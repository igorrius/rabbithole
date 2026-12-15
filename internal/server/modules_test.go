package server

import (
	"slices"
	"testing"

	"github.com/igorrius/rabbithole/internal/config"
	"github.com/igorrius/rabbithole/internal/modules"
)

func TestModules(t *testing.T) {
	f, _ := analyzing(t, stubAnalyzer{})
	f.waitState(t, "ready")
	dir := t.TempDir()
	f.srv.d.ConfigDir, f.srv.d.Modules = dir, modules.Builtin()
	list := func() map[string]moduleInfo {
		out := map[string]moduleInfo{}
		for _, m := range decode[[]moduleInfo](t, f.do(t, "GET", "/api/modules", nil)) {
			out[m.ID] = m
		}
		return out
	}
	l := list()
	if h := l["http"]; !h.On || !h.Used || h.Total != 1 || len(h.Found) != 1 || !slices.Contains(h.LooksFor, "net/http: Handle, HandleFunc") {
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
