package server

import (
	"testing"
)

func TestToolsAreListed(t *testing.T) {
	f := newFixture(t, nil)
	var got []languageTool
	if code := f.get(t, "/api/tools", &got); code != 200 {
		t.Fatal(code)
	}
	if len(got) != 6 || got[5].Language != "php" || got[4].Language != "cs" || got[3].Language != "java" || got[2].Language != "rs" || got[1].Language != "py" || got[0].Language != "ts" || got[0].Tool.Name != "TypeScript" || got[0].Package == nil || got[0].Package.Size < 1<<20 {
		t.Errorf("%+v", got)
	}
	if rec := f.do(t, "POST", "/api/tools/nothing/install", nil); rec.Code != 404 {
		t.Errorf("an unknown program: %d", rec.Code)
	}
}
