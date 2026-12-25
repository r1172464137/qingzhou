package registry

import (
	"context"
	"errors"
	"net"
	"testing"

	"github.com/go-gost/core/chain"
	xchain "github.com/go-gost/x/chain"
)

type testChainer struct {
	route chain.Route
}

func (c testChainer) Route(context.Context, string, string, ...chain.RouteOption) chain.Route {
	return c.route
}

type retiringTestChainer struct {
	testChainer
	retired bool
}

func (c *retiringTestChainer) Retire() {
	c.retired = true
}

type testRoute struct {
	nodes []*chain.Node
}

func (r testRoute) Dial(context.Context, string, string, ...chain.DialOption) (net.Conn, error) {
	return nil, nil
}

func (r testRoute) Bind(context.Context, string, string, ...chain.BindOption) (net.Listener, error) {
	return nil, nil
}

func (r testRoute) Nodes() []*chain.Node {
	return r.nodes
}

func TestReplaceChainOverwritesExistingRegistration(t *testing.T) {
	name := "replace_chain_tdd"
	ChainRegistry().Unregister(name)
	defer ChainRegistry().Unregister(name)

	if err := ChainRegistry().Register(name, testChainer{route: testRoute{nodes: []*chain.Node{{Name: "old"}}}}); err != nil {
		t.Fatalf("register old chain: %v", err)
	}
	if err := ReplaceChain(name, testChainer{route: testRoute{nodes: []*chain.Node{{Name: "new"}}}}); err != nil {
		t.Fatalf("replace chain: %v", err)
	}

	route := ChainRegistry().Get(name).Route(context.Background(), "tcp", "example.com:443")
	if route == nil || len(route.Nodes()) != 1 || route.Nodes()[0].Name != "new" {
		t.Fatalf("expected replacement chain route, got %#v", route)
	}
}

func TestReplaceChainRetiresPreviousRegistration(t *testing.T) {
	name := "replace_chain_retire_tdd"
	ChainRegistry().Unregister(name)
	defer ChainRegistry().Unregister(name)

	old := &retiringTestChainer{}
	if err := ChainRegistry().Register(name, old); err != nil {
		t.Fatalf("register old chain: %v", err)
	}
	if err := ReplaceChain(name, testChainer{}); err != nil {
		t.Fatalf("replace chain: %v", err)
	}
	if !old.retired {
		t.Fatal("previous chain was not retired")
	}
}

// A tunnel that is being set up again, or was deleted, is not a reason to go
// out directly.
func TestMissingChainLeadsNowhere(t *testing.T) {
	route := ChainRegistry().Get("chains_that_do_not_exist").Route(context.Background(), "tcp", "127.0.0.1:1")
	if route == nil {
		t.Fatal("no route means a direct connection")
	}
	if conn, err := route.Dial(context.Background(), "tcp", "127.0.0.1:1"); !errors.Is(err, xchain.ErrEmptyRoute) {
		t.Fatal(conn, err)
	}
}
