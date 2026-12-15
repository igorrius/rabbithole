// Package saramamod finds Kafka consumers of sarama.
package saramamod

import (
	"strings"

	"github.com/igorrius/rabbithole/internal/entries"
)

// Module is the module for sarama.
type Module struct{}

// Info describes the module.
func (Module) Info() entries.Info {
	return entries.Info{
		ID: "sarama", Name: "Kafka consumers (Sarama)", Tag: "kafka",
		Description: "What handles messages of a consumer group, and functions that read a partition.",
		Libraries:   []string{"github.com/IBM/sarama", "github.com/Shopify/sarama"},
	}
}

// Interests of the module.
func (m Module) Interests() entries.Interests {
	var in entries.Interests
	for _, pkg := range m.Info().Libraries {
		in.Calls = append(in.Calls, entries.Func{Pkg: pkg, Recv: "ConsumerGroup", Name: "Consume"}, entries.Func{Pkg: pkg, Recv: "Consumer", Name: "ConsumePartition"})
	}
	return in
}

// Detect finds consumers.
func (Module) Detect(facts entries.Facts) ([]entries.Found, error) {
	var out []entries.Found
	for _, f := range facts.Facts {
		args := f.Call.Args
		switch {
		case f.Call.Func.Name == "Consume" && len(args) == 3:
			out = append(out, entries.Found{Fact: f.ID, Label: "consume " + topics(args[1]), Run: entries.Run{Value: args[2].ID, Method: "ConsumeClaim"}})
		case f.Call.Func.Name == "ConsumePartition" && len(args) == 3:
			out = append(out, entries.Found{Fact: f.ID, Label: "consume " + topics(args[0]), Run: entries.Run{Around: true}})
		}
	}
	return out, nil
}

func topics(v entries.Value) string {
	if len(v.Items) == 0 {
		return v.String()
	}
	names := make([]string, len(v.Items))
	for i, t := range v.Items {
		names[i] = t.String()
	}
	return strings.Join(names, ", ")
}
