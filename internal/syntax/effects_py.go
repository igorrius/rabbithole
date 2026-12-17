package syntax

import (
	"strings"

	ts "github.com/odvcencio/gotreesitter"

	"github.com/igorrius/rabbithole/internal/entries"
)

// What code of Python does outside of the program: requests with requests and httpx.

var pyClients = map[string]bool{"requests": true, "httpx": true}

func pyEffect(f *facter, call *ts.Node) (string, bool) {
	fn, ok := f.imported(f.field(call, "function"))
	if !ok || !pyClients[fn.Pkg] {
		return "", false
	}
	c := f.call(fn, call)
	method, args := httpVerbs[fn.Name], c.Args
	if fn.Name == "request" && len(args) > 1 {
		method, args = strings.ToUpper(args[0].String()), args[1:]
	}
	if method == "" || len(args) == 0 {
		return "", false
	}
	return "service " + method + " " + pyURL(args[0]), true
}

// pyURL writes an address as in the code; f"/x/{id}" becomes /x/{id}.
func pyURL(v entries.Value) string {
	if v.Const != nil {
		return *v.Const
	}
	text := strings.TrimLeft(v.Text, "rRbBuUfF")
	return strings.Trim(text, "\"'")
}
