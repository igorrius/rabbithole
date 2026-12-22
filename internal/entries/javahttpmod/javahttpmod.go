// Package javahttpmod finds HTTP routes of Spring and JAX-RS.
package javahttpmod

import (
	"strings"

	"github.com/igorrius/rabbithole/internal/entries"
)

const spring = "org.springframework.web.bind.annotation"

var (
	mappings = map[string]string{"GetMapping": "GET", "PostMapping": "POST", "PutMapping": "PUT", "PatchMapping": "PATCH", "DeleteMapping": "DELETE", "RequestMapping": ""}
	jaxrs    = []string{"jakarta.ws.rs", "javax.ws.rs"}
	verbs    = []string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"}
)

// Module is the module for HTTP in Java.
type Module struct{}

// Info describes the module.
func (Module) Info() entries.Info {
	return entries.Info{
		ID: "java-http", Name: "HTTP routes of Spring and JAX-RS", Tag: "http",
		Description: "Methods below @GetMapping and the like of Spring, with the path of @RequestMapping above the class, and below @GET with @Path of JAX-RS (Quarkus, Jersey). A path that is not written in place is not known.",
		Libraries:   []string{"org.springframework:spring-web", "jakarta.ws.rs:jakarta.ws.rs-api"}, Languages: []string{"java"},
	}
}

// Interests of the module.
func (Module) Interests() entries.Interests {
	var in entries.Interests
	for name := range mappings {
		in.Calls = append(in.Calls, entries.Func{Pkg: spring, Name: name})
	}
	for _, pkg := range jaxrs {
		for _, v := range append([]string{"Path"}, verbs...) {
			in.Calls = append(in.Calls, entries.Func{Pkg: pkg, Name: v})
		}
	}
	return in
}

// Detect finds routes.
func (Module) Detect(facts entries.Facts) ([]entries.Found, error) {
	// The path of JAX-RS is an annotation of its own above the same method.
	paths := map[string]*entries.Call{}
	for _, f := range facts.Facts {
		if f.Call != nil && f.Decorates != nil && f.Call.Func.Name == "Path" {
			paths[f.Decorates.ID] = f.Call
		}
	}
	var out []entries.Found
	for _, f := range facts.Facts {
		if f.Kind != entries.FactCall || f.Decorates == nil || f.Call.Func.Name == "Path" {
			continue
		}
		var prefix, own []string
		methods := []string{f.Call.Func.Name}
		if f.Call.Func.Pkg == spring {
			prefix, own = around(f.Within, "RequestMapping"), values(f.Call, "value", "path")
			methods = []string{mappings[f.Call.Func.Name]}
			if methods[0] == "" {
				methods = methodsOf(f.Call)
			}
		} else {
			prefix, own = around(f.Within, "Path"), values(paths[f.Decorates.ID], "value")
		}
		for _, m := range methods {
			for _, a := range prefix {
				for _, b := range own {
					out = append(out, entries.Found{Fact: f.ID, Label: m + " " + join(a, b), Run: entries.Run{Value: f.Decorates.ID}})
				}
			}
		}
	}
	return out, nil
}

// around returns the paths of the innermost class that has the annotation.
func around(within []entries.Call, name string) []string {
	for i := len(within) - 1; i >= 0; i-- {
		if within[i].Func.Name == name {
			return values(&within[i], "value", "path")
		}
	}
	return []string{""}
}

// values returns the strings an annotation is given, "" without any; none if they are
// constants from elsewhere.
func values(c *entries.Call, names ...string) []string {
	if c == nil {
		return []string{""}
	}
	list := c.Args
	for _, n := range names {
		if v, ok := c.Named[n]; ok {
			list = append(list[:len(list):len(list)], v)
		}
	}
	if len(list) == 0 {
		return []string{""}
	}
	var out []string
	for _, v := range list {
		items := v.Items
		if items == nil {
			items = []entries.Value{v}
		}
		for _, i := range items {
			if i.Const != nil {
				out = append(out, *i.Const)
			}
		}
	}
	return out
}

func methodsOf(c *entries.Call) []string {
	v, ok := c.Named["method"]
	if !ok {
		return []string{"ANY"}
	}
	items := v.Items
	if items == nil {
		items = []entries.Value{v}
	}
	var out []string
	for _, i := range items {
		out = append(out, i.Text[strings.LastIndexByte(i.Text, '.')+1:])
	}
	return out
}

func join(a, b string) string {
	a, b = strings.Trim(a, "/"), strings.TrimPrefix(b, "/")
	if a != "" && b != "" {
		a += "/"
	}
	return "/" + a + b
}
