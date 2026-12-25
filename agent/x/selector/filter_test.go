package selector

import (
	"context"
	"testing"
	"time"

	"github.com/go-gost/core/chain"
)

func TestFailFilterKeepsSomebodyToTry(t *testing.T) {
	a, b := chain.NewNode("a", "192.0.2.1:1"), chain.NewNode("b", "192.0.2.2:1")
	filter := FailFilter[*chain.Node](1, time.Minute)
	left := func() string {
		out := ""
		for _, n := range filter.Filter(context.Background(), a, b) {
			out += n.Name
		}
		return out
	}
	if got := left(); got != "ab" {
		t.Fatal(got)
	}
	a.Marker().Mark()
	if got := left(); got != "b" {
		t.Fatal(got)
	}
	b.Marker().Mark()
	if got := left(); got != "ab" {
		t.Fatalf("%q: both have failed, so both are worth a try", got)
	}
	b.Marker().Reset()
	if got := left(); got != "b" {
		t.Fatal(got)
	}
}
