package server

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/rules"
	"github.com/igorrius/rabbithole/internal/store"
	"github.com/igorrius/rabbithole/internal/workshop"
)

type mentioningAnalyzer struct{ stubAnalyzer }

func (mentioningAnalyzer) Functions() []analyzer.Symbol { return []analyzer.Symbol{symA} }
func (mentioningAnalyzer) Mentions(path string, from, to int) []analyzer.Use {
	return []analyzer.Use{{Symbol: analyzer.Symbol{ID: "time.(Time).Add", Name: "Add", Pkg: "time", Kind: analyzer.KindMethod}, Line: from}}
}

const ruleCode = `export const info = () => ({name: "No Add", description: "Nothing is added."});
export const check = ({functions}) => functions.flatMap((f) => f.uses.filter((u) => u.recv === "Time" && u.name === "Add" && f.code.startsWith("func A")).map((u) => ({path: f.path, line: u.line, text: f.name + " adds " + f.change})));`

func TestRules(t *testing.T) {
	f, _ := analyzing(t, mentioningAnalyzer{})
	f.srv.d.OwnRules, f.srv.d.ConfigDir = rules.NewStore(t.TempDir()), t.TempDir()
	f.waitState(t, "ready")
	ruled := func() (kinds []markerKind, found []marker) {
		t.Helper()
		var got markersResp
		if code := f.get(t, "/api/markers", &got); code != 200 {
			t.Fatal(code)
		}
		for _, k := range got.Kinds {
			if k.Own {
				kinds = append(kinds, k)
			}
		}
		for _, m := range got.Markers {
			if strings.HasPrefix(m.Kind, ruleKind) {
				found = append(found, m)
			}
		}
		return kinds, found
	}
	if k, m := ruled(); len(k)+len(m) != 0 {
		t.Errorf("%v %v", k, m)
	}

	if rec := f.do(t, "POST", "/api/rules", map[string]string{"code": "nonsense("}); rec.Code != 422 {
		t.Errorf("broken code: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do(t, "POST", "/api/rules", map[string]string{"code": ruleCode}); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"no-add"`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	k, m := ruled()
	if len(k) != 1 || k[0].ID != "rule-no-add" || k[0].Name != "No Add" || !k[0].On || len(m) != 1 || m[0].Text != "A adds modified" || m[0].Line != 3 || m[0].HunkID == "" {
		t.Fatalf("%+v %+v", k, m)
	}
	if rec := f.do(t, "PUT", "/api/markers", map[string]any{"off": []string{"rule-no-add"}}); rec.Code != 204 {
		t.Errorf("off: %d %s", rec.Code, rec.Body)
	}
	if k, _ := ruled(); k[0].On {
		t.Error("still on")
	}

	// One that breaks says so and does not hide the others.
	if rec := f.do(t, "PUT", "/api/rules/no-add", map[string]string{"code": strings.Replace(ruleCode, "=> functions", "=> nothing", 1)}); rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if k, m := ruled(); len(k) != 1 || !strings.Contains(k[0].Failed, "nothing") || len(m) != 0 {
		t.Errorf("%+v %+v", k, m)
	}

	// The guide proposes, a person accepts.
	raw, _ := json.Marshal(workshop.RuleFound{Info: rules.Info{Name: "No Add"}, Places: []rules.Found{}, Examples: []rules.Found{}, All: 4})
	for id, module := range map[string]string{"r_1": workshop.RulePrefix + "no-add", "d_1": ""} {
		if err := f.srv.d.Store.SaveDraft(t.Context(), f.srv.key, store.Draft{ID: id, Module: module, Code: ruleCode, By: "Claude", Found: raw}); err != nil {
			t.Fatal(err)
		}
		if err := f.srv.d.Store.ProposeDraft(t.Context(), f.srv.key, id); err != nil {
			t.Fatal(err)
		}
	}
	var list struct {
		Rules  []ruleInfo
		Drafts []ruleDraft
	}
	if code := f.get(t, "/api/rules", &list); code != 200 || len(list.Rules) != 1 || !list.Rules[0].Previous || len(list.Drafts) != 1 || list.Drafts[0].Rule != "no-add" || list.Drafts[0].Found.All != 4 {
		t.Errorf("%d %+v", code, list)
	}
	if rec := f.do(t, "POST", "/api/rules/drafts/d_1/accept", map[string]string{}); rec.Code != 404 {
		t.Errorf("a module was accepted as a rule: %d", rec.Code)
	}
	if rec := f.do(t, "POST", "/api/rules/drafts/r_1/accept", map[string]string{}); rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if k, m := ruled(); k[0].Failed != "" || len(m) != 1 {
		t.Errorf("%+v %+v", k, m)
	}
	if rec := f.do(t, "DELETE", "/api/rules/no-add", nil); rec.Code != 200 {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
	if k, m := ruled(); len(k)+len(m) != 0 {
		t.Errorf("%v %v", k, m)
	}
	// A new rule is on, also if one of that name was turned off before.
	if rec := f.do(t, "POST", "/api/rules", map[string]string{"code": ruleCode}); rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if k, _ := ruled(); len(k) != 1 || !k[0].On {
		t.Errorf("%+v", k)
	}
}

func TestFactsOfTheWholeCode(t *testing.T) {
	f, _ := analyzing(t, mentioningAnalyzer{})
	f.waitState(t, "ready")
	got, err := f.srv.allFacts(t.Context())
	if err != nil || len(got.Functions) != 1 || got.Functions[0].Change != "added" || len(got.Functions[0].Uses) != 1 {
		t.Errorf("%+v %v", got, err)
	}
}
