package goanalyzer

import (
	"strings"
	"testing"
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
