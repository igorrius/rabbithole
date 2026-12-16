package goanalyzer

import (
	"strings"
	"testing"
)

const shopHandlers = `
-- go.mod --
module m

go 1.24
-- main.go --
package main

import "net/http"

type api struct{}

func (a *api) allow(r *http.Request) bool { return r.Header.Get("x") != "" }
func (a *api) audit(what string)          { println(what) }
func parseID(r *http.Request) string      { return r.PathValue("id") }

func (a *api) pay(w http.ResponseWriter, r *http.Request)    { a.allow(r); a.audit(parseID(r)) }
func (a *api) cancel(w http.ResponseWriter, r *http.Request) { a.allow(r); a.audit(parseID(r)) }
func (a *api) ship(w http.ResponseWriter, r *http.Request)   { a.checked(r); a.audit(parseID(r)) }
func (a *api) pack(w http.ResponseWriter, r *http.Request)   { a.allow(r); a.audit(parseID(r)) }
func (a *api) split(w http.ResponseWriter, r *http.Request)  { a.allow(r); a.audit(parseID(r)) }
func (a *api) show(w http.ResponseWriter, r *http.Request)   { println(parseID(r)) }
func (a *api) checked(r *http.Request) bool                  { return a.allow(r) }

func main() {
	a := &api{}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/orders/{id}/pay", a.pay)
	mux.HandleFunc("POST /v1/orders/{id}/cancel", a.cancel)
	mux.HandleFunc("POST /v1/orders/{id}/ship", a.ship)
	mux.HandleFunc("POST /v1/orders/{id}/pack", a.pack)
	mux.HandleFunc("POST /v1/orders/{id}/split", a.split)
	mux.HandleFunc("GET /v1/orders/{id}", a.show)
	//routes
	_ = http.ListenAndServe(":0", mux)
}
`

func neighborMarkers(t *testing.T, base, head string) string {
	t.Helper()
	var out []string
	for _, m := range markers(t, base, head) {
		if s, ok := strings.CutPrefix(m, "neighbors "); ok {
			out = append(out, s)
		}
	}
	return strings.Join(out, "\n")
}

func TestHandlerUnlikeItsNeighbors(t *testing.T) {
	const places = " <main.go:11 <main.go:12 <main.go:14 <main.go:15"
	for name, tt := range map[string]struct{ code, route, want string }{
		"without the check": {"a.audit(parseID(r))", "POST /v1/orders/{id}/refund", "main.go:32 4 of 5 other handlers of changes under /v1/orders call api.allow, api.refund does not" + places},
		"takes all steps":   {"a.allow(r); a.audit(\"x\")", "POST /v1/orders/{id}/refund", ""},
		"through a helper":  {"a.checked(r); a.audit(\"x\")", "POST /v1/orders/{id}/refund", ""},
		"only reads":        {"println(1)", "GET /v1/orders/{id}/refund", ""},
		"another part":      {"println(1)", "POST /v1/users/{id}/refund", ""},
	} {
		t.Run(name, func(t *testing.T) {
			head := strings.Replace(shopHandlers, "//routes", `mux.HandleFunc("`+tt.route+`", a.refund)`, 1) + "\nfunc (a *api) refund(w http.ResponseWriter, r *http.Request) { " + tt.code + " }\n"
			if got := neighborMarkers(t, shopHandlers, head); got != tt.want {
				t.Errorf("got  %q\nwant %q", got, tt.want)
			}
		})
	}
	t.Run("code that was there before", func(t *testing.T) {
		old := strings.Replace(shopHandlers, "//routes", `mux.HandleFunc("POST /v1/orders/{id}/refund", a.refund)`, 1) + "\nfunc (a *api) refund(w http.ResponseWriter, r *http.Request) { println(1) }\n"
		if got := neighborMarkers(t, old, strings.Replace(old, "println(1) }\n", "println(2) }\n", 1)); got != "" {
			t.Errorf("got %q", got)
		}
	})
}

func TestMethodUnlikeItsNeighbors(t *testing.T) {
	const service = `
-- go.mod --
module m

go 1.24
-- main.go --
package main

type Orders struct{}

func (o *Orders) authorize() { o.getOrder(); o.require() }
func (o *Orders) require()   {}
func (o *Orders) getOrder()  {}

func (o *Orders) Create()      { o.authorize(); o.getOrder() }
func (o *Orders) UpdateNote()  { o.authorize(); o.getOrder() }
func (o *Orders) Cancel()      { o.authorize(); o.getOrder() }
func (o *Orders) DeleteNote()  { o.authorize(); o.getOrder() }
func (o *Orders) Total() int   { return 1 }

func main() {
	o := &Orders{}
	o.Create()
	o.UpdateNote()
	o.Cancel()
	o.DeleteNote()
	println(o.Total())
	//more
}
`
	for method, want := range map[string]string{
		"Refund": "main.go:25 4 of 4 other methods of Orders that change something call Orders.authorize, Orders.Refund does not <main.go:9 <main.go:10 <main.go:11 <main.go:12",
		"GetAll": "",
		"Label":  "", // nobody knows what it does
	} {
		head := strings.Replace(service, "//more", "o."+method+"()", 1) + "\nfunc (o *Orders) " + method + "() { println(2) }\n"
		if got := neighborMarkers(t, service, head); got != want {
			t.Errorf("%s: got  %q\nwant %q", method, got, want)
		}
	}
	// What the step consists of can be done without it; reading the order alone is not a check.
	for code, quiet := range map[string]bool{"o.require()": true, "o.getOrder()": false} {
		head := strings.Replace(service, "//more", "o.Refund()", 1) + "\nfunc (o *Orders) Refund() { " + code + " }\n"
		if got := neighborMarkers(t, service, head); (got == "") != quiet {
			t.Errorf("%s: got %q", code, got)
		}
	}
}

// Handlers of one part of the API are often methods of one type as well: a step that
// both groups take is told once, and does not push out another one.
func TestNeighborsInTwoGroups(t *testing.T) {
	code := `
-- go.mod --
module m

go 1.24
-- main.go --
package main

import "net/http"

type Handler struct{}

func (h *Handler) allow() { println(1) }
func (h *Handler) audit() { println(2) }

func (h *Handler) ListRules(w http.ResponseWriter, r *http.Request)  { h.allow(); h.audit() }
func (h *Handler) GetLimits(w http.ResponseWriter, r *http.Request)  { h.allow(); h.audit() }
func (h *Handler) GetOwners(w http.ResponseWriter, r *http.Request)  { h.allow(); h.audit() }
func (h *Handler) GetHistory(w http.ResponseWriter, r *http.Request) { h.allow(); h.audit() }

func main() {
	h := &Handler{}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /guardrails/rules", h.ListRules)
	mux.HandleFunc("GET /guardrails/limits", h.GetLimits)
	mux.HandleFunc("GET /guardrails/owners", h.GetOwners)
	mux.HandleFunc("GET /guardrails/history", h.GetHistory)
	//routes
	_ = http.ListenAndServe(":0", mux)
}
`
	head := strings.Replace(code, "//routes", `mux.HandleFunc("GET /guardrails/rule", h.GetRule)`, 1) + "\nfunc (h *Handler) GetRule(w http.ResponseWriter, r *http.Request) { println(3) }\n"
	const places = " <main.go:10 <main.go:11 <main.go:12 <main.go:13"
	want := "main.go:26 4 of 4 other handlers of reads under /guardrails call Handler.allow, Handler.GetRule does not" + places +
		"\nmain.go:26 4 of 4 other handlers of reads under /guardrails call Handler.audit, Handler.GetRule does not" + places
	if got := neighborMarkers(t, code, head); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
