package goanalyzer

import (
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/modules"
)

const grpcStubs = `
-- go.mod --
module m

go 1.24

require google.golang.org/grpc v1.0.0

replace google.golang.org/grpc => ./testdata/grpc
-- testdata/grpc/go.mod --
module google.golang.org/grpc
-- testdata/grpc/grpc.go --
package grpc

import "context"

type ServiceDesc struct{}
type ServiceRegistrar interface{ RegisterService(desc *ServiceDesc, impl any) }
type Server struct{}

type Health struct{}

func (Health) Get(context.Context, string) error { return nil }

func NewServer() *Server                                    { return &Server{} }
func (s *Server) RegisterService(desc *ServiceDesc, impl any) {}
-- pb/orders_grpc.pb.go --
package pb

import (
	"context"

	"google.golang.org/grpc"
)

const (
	Orders_Create_FullMethodName = "/shop.v1.Orders/Create"
	Orders_Watch_FullMethodName  = "/shop.v1.Orders/Watch"
)

type OrdersServer interface {
	Create(context.Context, string) (string, error)
	Watch(string) error
	mustEmbedUnimplementedOrdersServer()
}
type UnimplementedOrdersServer struct{}

func (UnimplementedOrdersServer) Create(context.Context, string) (string, error) { return "", nil }
func (UnimplementedOrdersServer) Watch(string) error                             { return nil }
func (UnimplementedOrdersServer) mustEmbedUnimplementedOrdersServer()            {}

func RegisterOrdersServer(s grpc.ServiceRegistrar, srv OrdersServer) { s.RegisterService(nil, srv) }

// As older generators wrote it.
type UsersServer interface{ Get(context.Context, string) error }

func RegisterUsersServer(s *grpc.Server, srv UsersServer) { s.RegisterService(nil, srv) }
-- api/api.go --
package api

import (
	"context"

	"m/pb"
)

type Orders struct{ pb.UnimplementedOrdersServer }

func (o *Orders) Create(ctx context.Context, name string) (string, error) { return save(name) }
func save(string) (string, error)                                         { return "", nil }

type Users struct{}

func (Users) Get(context.Context, string) error { return nil }
`

func TestGRPC(t *testing.T) {
	a, st := load(t, grpcStubs+`
-- cmd/main.go --
package main

import (
	"google.golang.org/grpc"

	"m/api"
	"m/pb"
)

func main() {
	s := grpc.NewServer()
	pb.RegisterOrdersServer(s, &api.Orders{})
	wire(s, api.Users{})
	setup(s)
	pb.RegisterUsersServer(s, grpc.Health{}) // of the library
}

// wire gets the server as an interface, as with dependency injection.
func wire(s *grpc.Server, u pb.UsersServer) { pb.RegisterUsersServer(s, u) }
func setup(s *grpc.Server)                  {}
`)
	want := `main main cmd → cmd.main
grpc /shop.v1.Orders/Create → api.(Orders).Create
grpc /shop.v1.Orders/Watch → pb.(UnimplementedOrdersServer).Watch
grpc Users/Get → api.(Users).Get`
	if got := entryList(a); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if len(st.Unseen) != 0 {
		t.Errorf("unseen: %+v", st.Unseen)
	}
}

const saramaStubs = `
-- go.mod --
module m

go 1.24

require github.com/IBM/sarama v1.0.0

replace github.com/IBM/sarama => ./testdata/sarama
-- testdata/sarama/go.mod --
module github.com/IBM/sarama
-- testdata/sarama/sarama.go --
package sarama

import "context"

type ConsumerGroupSession interface{}
type ConsumerGroupClaim interface{}
type ConsumerGroupHandler interface {
	Setup(ConsumerGroupSession) error
	Cleanup(ConsumerGroupSession) error
	ConsumeClaim(ConsumerGroupSession, ConsumerGroupClaim) error
}
type ConsumerGroup interface {
	Consume(ctx context.Context, topics []string, handler ConsumerGroupHandler) error
}
type PartitionConsumer interface{}
type Consumer interface {
	ConsumePartition(topic string, partition int32, offset int64) (PartitionConsumer, error)
}
`

const saramaHandler = `
-- orders/orders.go --
package orders

import "github.com/IBM/sarama"

type Handler struct{}

func New() *Handler                                                                            { return &Handler{} }
func (*Handler) Setup(sarama.ConsumerGroupSession) error                                        { return nil }
func (*Handler) Cleanup(sarama.ConsumerGroupSession) error                                      { return nil }
func (*Handler) ConsumeClaim(sarama.ConsumerGroupSession, sarama.ConsumerGroupClaim) error { return nil }
`

func TestSarama(t *testing.T) {
	a, st := load(t, saramaStubs+saramaHandler+`
-- cmd/main.go --
package main

import (
	"context"

	"github.com/IBM/sarama"

	"m/orders"
)

const created = "orders.created"

type config struct{ Topic string }

func main() {
	run(nil, nil, config{})
}

func run(g sarama.ConsumerGroup, c sarama.Consumer, cfg config) {
	for {
		_ = g.Consume(context.Background(), []string{created, "orders.paid"}, orders.New())
	}
}

func again(g sarama.ConsumerGroup, cfg config) {
	h := orders.New()
	_ = g.Consume(context.Background(), []string{cfg.Topic}, h)
}

func read(c sarama.Consumer) {
	_, _ = c.ConsumePartition("audit", 0, 0)
}
`)
	want := `main main cmd → cmd.main
sarama consume orders.created, orders.paid → orders.(Handler).ConsumeClaim
sarama consume cfg.Topic → orders.(Handler).ConsumeClaim
sarama consume audit → cmd.read`
	if got := entryList(a); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if len(st.Unseen) != 0 {
		t.Errorf("unseen: %+v", st.Unseen)
	}
}

// Behind a wrapper the handler is a parameter: the reviewer is told that there
// is something rabbithole cannot see.
func TestUnseenHandler(t *testing.T) {
	a, st := load(t, saramaStubs+`
-- kit/kit.go --
package kit

import (
	"context"

	"github.com/IBM/sarama"
)

func Subscribe(g sarama.ConsumerGroup, topic string, h sarama.ConsumerGroupHandler) {
	_ = g.Consume(context.Background(), []string{topic}, h)
}
`)
	if got := entryList(a); strings.Contains(got, "sarama") {
		t.Errorf("entries: %s", got)
	}
	if len(st.Unseen) != 1 || st.Unseen[0].Tag != "kafka" || st.Unseen[0].Label != "consume topic" || st.Unseen[0].Site.Path != "kit/kit.go" || st.Unseen[0].Site.Line != 10 {
		t.Errorf("unseen: %+v", st.Unseen)
	}
}

// With several candidates rabbithole does not guess.
func TestSeveralImplementations(t *testing.T) {
	a, st := load(t, saramaStubs+saramaHandler+strings.ReplaceAll(saramaHandler, "orders", "billing")+`
-- kit/kit.go --
package kit

import (
	"context"

	"github.com/IBM/sarama"
)

func Run(g sarama.ConsumerGroup, h sarama.ConsumerGroupHandler) { _ = g.Consume(context.Background(), nil, h) }
`)
	if got := entryList(a); strings.Contains(got, "sarama") || len(st.Unseen) != 1 {
		t.Errorf("entries: %s, unseen: %+v", got, st.Unseen)
	}
}

// A wrapper hides the handlers; a module for the wrapper finds them.
func TestScriptForAWrapper(t *testing.T) {
	const wrapped = saramaStubs + `
-- kit/kit.go --
package kit

import (
	"context"

	"github.com/IBM/sarama"
)

type Handler func(ctx context.Context, body []byte) error

type claims struct {
	sarama.ConsumerGroupHandler
	h map[string]Handler
}

func Subscribe(g sarama.ConsumerGroup, topic string, h Handler) {
	_ = g.Consume(context.Background(), []string{topic}, wrap(h))
}

func wrap(h Handler) sarama.ConsumerGroupHandler { return nil }
-- orders/orders.go --
package orders

import (
	"context"

	"m/kit"
)

type Service struct{}

func (s *Service) OnCreated(ctx context.Context, body []byte) error { return nil }

func Wire(s *Service) { kit.Subscribe(nil, "orders.created", s.OnCreated) }
`
	js, err := modules.NewScript(t.Context(), "kafkakit", `export const info = () => ({name: "kit", tag: "kafka", description: "Handlers of kit."});
export const interests = () => ({calls: [{pkg: "m/kit", name: "Subscribe"}]});
export const detect = ({facts}) => facts.map((f) => ({fact: f.id, label: "consume " + (f.call.args[1].const ?? f.call.args[1].text), run: {value: f.call.args[2].id}}));`)
	if err != nil {
		t.Fatal(err)
	}
	broken, err := modules.NewScript(t.Context(), "broken", strings.ReplaceAll(modules.Example, "const found = [];", `throw new Error("boom");`))
	if err != nil {
		t.Fatal(err)
	}
	a := New(t.TempDir())
	a.Modules = append(modules.Builtin(), js, broken)
	st, err := a.Load(t.Context(), fakeSource{head: files(wrapped), base: files(wrapped)}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := entryList(a); !strings.Contains(got, "kafkakit consume orders.created → orders.(Service).OnCreated") {
		t.Errorf("entries:\n%s", got)
	}
	if len(st.Unseen) != 0 { // the module knows the wrapper
		t.Errorf("unseen: %+v", st.Unseen)
	}
	if !strings.Contains(st.Failed["broken"], "boom") || len(st.Failed) != 1 {
		t.Errorf("failed: %+v", st.Failed)
	}
}

func TestProbe(t *testing.T) {
	a, _ := load(t, saramaStubs+saramaHandler+`
-- app/app.go --
package app

import (
	"context"

	"github.com/IBM/sarama"

	"m/orders"
)

func Run(g sarama.ConsumerGroup) { _ = g.Consume(context.Background(), []string{"orders.created"}, orders.New()) }
`)
	before := len(a.EntryPoints())
	p, err := a.Probe(t.Context(), a.src)
	if err != nil {
		t.Fatal(err)
	}
	js, err := modules.NewScript(t.Context(), "mine", modules.Example)
	if err != nil {
		t.Fatal(err)
	}
	if f := p.Facts(js.Interests()); len(f.Facts) != 1 || f.Facts[0].Call.Args[1].Items[0].String() != "orders.created" || f.Facts[0].Call.Args[2].Methods[0] != "Cleanup" {
		t.Errorf("%+v", f)
	}
	for range 2 {
		found, unseen, err := p.Try(js)
		if err != nil || len(found) != 1 || found[0].Symbol != "m/orders.(Handler).ConsumeClaim" || len(unseen) != 0 {
			t.Errorf("%+v, %+v, %v", found, unseen, err)
		}
	}
	if len(a.EntryPoints()) != before {
		t.Error("the analysis has changed")
	}
}

// With a single implementation the built-in module sees through the wrapper too.
func TestHandlerFoundTwiceIsThereOnce(t *testing.T) {
	const src = saramaStubs + saramaHandler + `
-- kit/kit.go --
package kit

import (
	"context"

	"github.com/IBM/sarama"
)

type Runner struct {
	topics  []string
	handler sarama.ConsumerGroupHandler
}

func NewRunner(topics []string, h sarama.ConsumerGroupHandler) *Runner { return &Runner{topics, h} }
func (r *Runner) Run(g sarama.ConsumerGroup)                         { _ = g.Consume(context.Background(), r.topics, r.handler) }
-- app/app.go --
package app

import (
	"m/kit"
	"m/orders"
)

func Wire(topics []string) *kit.Runner { return kit.NewRunner(topics, orders.New()) }
`
	js, err := modules.NewScript(t.Context(), "runner", `export const info = () => ({name: "kit", tag: "kafka", description: "Runners."});
export const interests = () => ({calls: [{pkg: "m/kit", name: "NewRunner"}]});
export const detect = ({facts}) => facts.map((f) => ({fact: f.id, label: "consume " + f.call.args[0].text, run: {value: f.call.args[1].id, method: "ConsumeClaim"}}));`)
	if err != nil {
		t.Fatal(err)
	}
	for _, own := range []bool{false, true} {
		a := New(t.TempDir())
		want := "sarama consume r.topics → orders.(Handler).ConsumeClaim"
		if own {
			a.Modules = append(a.Modules, js)
			want = "runner consume topics → orders.(Handler).ConsumeClaim"
		}
		if _, err := a.Load(t.Context(), fakeSource{head: files(src), base: files(src)}, nil); err != nil {
			t.Fatal(err)
		}
		if got := entryList(a); got != want {
			t.Errorf("own module %v: %s", own, got)
		}
	}
}
