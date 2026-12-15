// Package grpcmod finds methods of gRPC services.
package grpcmod

import (
	"strings"

	"github.com/igorrius/rabbithole/internal/entries"
)

// Module is the module for gRPC.
type Module struct{}

// Info describes the module.
func (Module) Info() entries.Info {
	return entries.Info{
		ID: "grpc", Name: "gRPC methods", Tag: "grpc",
		Description: "Every method of a service that is registered with a generated Register…Server function.",
		Libraries:   []string{"google.golang.org/grpc"},
	}
}

// Interests of the module. The functions are generated, so they are known only
// by what they take: the interface, or the server itself in older code.
func (Module) Interests() entries.Interests {
	return entries.Interests{
		CallsWith: []string{"google.golang.org/grpc.ServiceRegistrar", "*google.golang.org/grpc.Server"},
		Constants: fullName,
	}
}

const fullName = "_FullMethodName"

// Detect finds methods.
func (Module) Detect(facts entries.Facts) ([]entries.Found, error) {
	var out []entries.Found
	for _, f := range facts.Facts {
		service, ok := strings.CutPrefix(f.Call.Func.Name, "Register")
		if ok {
			service, ok = strings.CutSuffix(service, "Server")
		}
		if !ok || service == "" || len(f.Call.Args) != 2 {
			continue
		}
		server := f.Call.Args[1]
		for _, m := range server.Methods {
			if m[0] < 'A' || m[0] > 'Z' {
				continue // mustEmbedUnimplemented…, testEmbeddedByValue
			}
			label := service + "/" + m // older generators have no constants
			if full := f.Constants[service+"_"+m+fullName]; full != "" {
				label = full
			}
			out = append(out, entries.Found{Fact: f.ID, Label: label, Run: entries.Run{Value: server.ID, Method: m}})
		}
	}
	return out, nil
}
