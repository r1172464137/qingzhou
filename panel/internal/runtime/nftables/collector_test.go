package nftables

import (
	"slices"
	"testing"
)

func TestParseCounterCommentAcceptsValidToTargetTCP(t *testing.T) {
	sample, ok := ParseCounterComment("qingzhou forward:42 to-target tcp")
	if !ok {
		t.Fatal("expected comment to parse")
	}
	if sample.ForwardID != 42 ||
		sample.Direction != CounterDirectionToTarget ||
		sample.Protocol != "tcp" {
		t.Fatalf("unexpected sample: %+v", sample)
	}
}

func TestParseCounterCommentRejectsDNAT(t *testing.T) {
	if sample, ok := ParseCounterComment("qingzhou forward:42 dnat tcp"); ok {
		t.Fatalf("expected dnat comment to be rejected, got %+v", sample)
	}
}

// The listing is nft 1.0.9's of a rendered table.
func TestParseCounterSamplesReadsTheListedTable(t *testing.T) {
	samples := ParseCounterSamples([]byte(`table inet qingzhou {
	chain prerouting {
		type nat hook prerouting priority dstnat; policy accept;
		tcp dport 30080 counter packets 100 bytes 65536 dnat ip to 198.51.100.20:443 comment "qingzhou forward:42 dnat tcp 4eb56674-a962-4be3-a49d-2c2cbe97b958"
	}

	chain postrouting {
		type nat hook postrouting priority srcnat; policy accept;
		masquerade comment "qingzhou masquerade"
	}

	chain forward {
		type filter hook forward priority filter; policy accept;
		meta l4proto tcp ct original proto-dst 30080 ip daddr 198.51.100.20 tcp dport 443 counter packets 7 bytes 4096 comment "qingzhou forward:42 to-target tcp 4eb56674-a962-4be3-a49d-2c2cbe97b958"
		meta l4proto udp ct original proto-dst 30080 ip saddr 198.51.100.20 udp sport 443 counter packets 9 bytes 8192 comment "qingzhou forward:42 from-target udp 4eb56674-a962-4be3-a49d-2c2cbe97b958"
		tcp dport 22 counter packets 1 bytes 60 comment "somebody else's"
	}
}
`))
	want := []CounterSample{
		{Epoch: "4eb56674-a962-4be3-a49d-2c2cbe97b958", ForwardID: 42, Direction: CounterDirectionToTarget, Protocol: "tcp", Bytes: 4096, Packets: 7},
		{Epoch: "4eb56674-a962-4be3-a49d-2c2cbe97b958", ForwardID: 42, Direction: CounterDirectionFromTarget, Protocol: "udp", Bytes: 8192, Packets: 9},
	}
	if !slices.Equal(samples, want) {
		t.Fatalf("samples = %+v", samples)
	}
	if samples := ParseCounterSamples(nil); len(samples) != 0 {
		t.Fatalf("a server without the table has samples: %+v", samples)
	}
}

func TestCounterCommentCarriesSnapshotGeneration(t *testing.T) {
	generation := "4eb56674-a962-4be3-a49d-2c2cbe97b958"
	comment := counterComment(9223372036854775807, CounterDirectionFromTarget, "tcp") + " " + generation
	if len(comment) > 128 {
		t.Fatal("nftables comment exceeds kernel limit")
	}
	sample, ok := ParseCounterComment(comment)
	if !ok || sample.Epoch != generation || sample.ForwardID != 9223372036854775807 {
		t.Fatalf("sample=%+v", sample)
	}
}
