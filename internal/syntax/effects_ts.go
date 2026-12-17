package syntax

import (
	"regexp"
	"strings"

	ts "github.com/odvcencio/gotreesitter"
)

// What code of TypeScript and JavaScript does outside of the program: requests with
// fetch and axios, and the storage of the browser.

var (
	httpVerbs    = map[string]string{"get": "GET", "post": "POST", "put": "PUT", "patch": "PATCH", "delete": "DELETE", "head": "HEAD", "options": "OPTIONS"}
	placeholders = regexp.MustCompile(`\$\{\s*([^}]*?)\s*\}`)
	storages     = map[string]bool{"localStorage": true, "sessionStorage": true}
)

func tsEffect(f *facter, call *ts.Node) (string, bool) {
	if f.kind(call) != "call_expression" {
		return "", false
	}
	callee := f.field(call, "function")
	args := named(f.field(call, "arguments"))
	if callee == nil {
		return "", false
	}
	switch f.kind(callee) {
	case "identifier":
		name := f.text(callee)
		if _, mine := f.imports[name]; name == "fetch" && !mine && len(args) > 0 {
			method := "GET"
			if len(args) > 1 {
				if m := f.value(args[1]).Fields["method"]; m.Const != nil {
					method = strings.ToUpper(*m.Const)
				}
			}
			return "service " + method + " " + url(f, args[0]), true
		}
		if imp, ok := f.imports[name]; ok && imp.Pkg == "axios" && imp.Name == "default" && len(args) > 0 {
			o := f.value(args[0])
			method := "GET"
			if m := o.Fields["method"]; m.Const != nil {
				method = strings.ToUpper(*m.Const)
			}
			if u, ok := o.Fields["url"]; ok {
				return "service " + method + " " + strings.Trim(u.String(), "\"'`"), true
			}
		}
	case "member_expression":
		object, property := f.field(callee, "object"), f.field(callee, "property")
		if object == nil || property == nil {
			return "", false
		}
		obj, prop := f.text(object), f.text(property)
		if imp, ok := f.imports[obj]; ok && imp.Pkg == "axios" && imp.Name == "default" && httpVerbs[prop] != "" && len(args) > 0 {
			return "service " + httpVerbs[prop] + " " + url(f, args[0]), true
		}
		if storages[strings.TrimPrefix(obj, "window.")] {
			key := "?"
			if len(args) > 0 {
				key = url(f, args[0])
			}
			switch prop {
			case "setItem", "removeItem":
				return "cache writes " + obj + " " + key, true
			case "getItem":
				return "cache reads " + obj + " " + key, true
			}
		}
	}
	return "", false
}

// url writes an address as it is in the code; parts of templates become {name}.
func url(f *facter, n *ts.Node) string {
	v := f.value(n)
	if v.Const != nil {
		return *v.Const
	}
	text := v.Text
	if strings.HasPrefix(text, "`") {
		return placeholders.ReplaceAllString(strings.Trim(text, "`"), "{$1}")
	}
	return text
}
