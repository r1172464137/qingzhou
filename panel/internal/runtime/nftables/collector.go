package nftables

import (
	"regexp"
	"strconv"
	"strings"
)

type CounterSample struct {
	Epoch     string
	ForwardID int64
	Direction string
	Protocol  string
	Bytes     uint64
	Packets   uint64
}

func ParseCounterComment(comment string) (CounterSample, bool) {
	parts := strings.Split(comment, " ")
	if (len(parts) < 4 || len(parts) > 5) || parts[0] != "qingzhou" {
		return CounterSample{}, false
	}
	if !strings.HasPrefix(parts[1], "forward:") {
		return CounterSample{}, false
	}
	forwardText := strings.TrimPrefix(parts[1], "forward:")
	forwardID, err := strconv.ParseInt(forwardText, 10, 64)
	if err != nil || forwardID <= 0 {
		return CounterSample{}, false
	}
	direction := parts[2]
	if direction != CounterDirectionToTarget && direction != CounterDirectionFromTarget {
		return CounterSample{}, false
	}
	protocol := parts[3]
	if protocol != "tcp" && protocol != "udp" {
		return CounterSample{}, false
	}
	epoch := ""
	if len(parts) >= 5 {
		epoch = parts[4]
	}
	return CounterSample{
		Epoch:     epoch,
		ForwardID: forwardID,
		Direction: direction,
		Protocol:  protocol,
	}, true
}

// countedRule finds the rules that only count in nft's listing of the table.
var countedRule = regexp.MustCompile(`counter packets (\d+) bytes (\d+) comment "([^"]*)"`)

func ParseCounterSamples(listing []byte) []CounterSample {
	var samples []CounterSample
	for _, match := range countedRule.FindAllSubmatch(listing, -1) {
		sample, ok := ParseCounterComment(string(match[3]))
		if !ok {
			continue
		}
		sample.Packets, _ = strconv.ParseUint(string(match[1]), 10, 64)
		sample.Bytes, _ = strconv.ParseUint(string(match[2]), 10, 64)
		samples = append(samples, sample)
	}
	return samples
}
