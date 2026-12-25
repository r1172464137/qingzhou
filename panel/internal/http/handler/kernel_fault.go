package handler

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go-backend/internal/kernel"
	"go-backend/internal/store/model"
)

// kernelStatusFailed is shown for a node, never stored: it cannot start, and
// keeps its kernel from starting or from taking a new configuration.
const kernelStatusFailed = "failed"

// nodeState is how a node stands on its kernel, and what is wrong with that.
type nodeState struct{ status, problem string }

var (
	complaintPort = regexp.MustCompile(`(?:端口 |listen (?:tcp|udp)\d? \S*:)(\d+)`)
	complaintTag  = regexp.MustCompile(`\b(?:in|snell|stls)-(\d+)\b`)
)

// faultyNode finds the node a complaint is about. The server names a port, the
// kernel a port or the tag the panel gave the node. The last one counts: an
// older attempt may stand before it.
func faultyNode(complaint string, rows []model.NodeInbound) *model.NodeInbound {
	find := func(re *regexp.Regexp, key func(model.NodeInbound) int64) *model.NodeInbound {
		for _, m := range slices.Backward(re.FindAllStringSubmatch(complaint, -1)) {
			n, _ := strconv.ParseInt(m[1], 10, 64)
			if i := slices.IndexFunc(rows, func(r model.NodeInbound) bool { return r.Enabled == 1 && key(r) == n }); i >= 0 {
				return &rows[i]
			}
		}
		return nil
	}
	if row := find(complaintPort, func(r model.NodeInbound) int64 { return int64(r.Port) }); row != nil {
		return row
	}
	return find(complaintTag, func(r model.NodeInbound) int64 { return r.ID })
}

// nameNode puts the node's name into a server's complaint.
func (h *Handler) nameNode(kernelID int64, complaint string) string {
	rows, err := h.repo.ListNodeInboundsByKernel(kernelID)
	row := faultyNode(complaint, rows)
	if err != nil || row == nil {
		return complaint
	}
	start, reason := "", complaint
	for _, mark := range []string{refusedUntouched, refusedRestored, kernelDown} {
		if before, after, ok := strings.Cut(complaint, mark); ok {
			start, reason = before+mark, after
			break
		}
	}
	switch at := fmt.Sprintf(":%d: bind: ", row.Port); {
	case strings.Contains(reason, at+"address already in use"):
		reason = fmt.Sprintf("端口 %d 已被这台服务器上的其他程序占用", row.Port)
	case strings.Contains(reason, at+"cannot assign requested address"):
		reason = fmt.Sprintf("端口 %d 打不开，这台服务器没有监听地址 %s", row.Port, row.Listen)
	}
	if strings.HasPrefix(reason, "端口 ") {
		return start + "节点「" + row.Name + "」的" + reason
	}
	return start + "节点「" + row.Name + "」：" + reason
}

// nodeStates tells how every node stands. One that cannot start keeps its
// kernel from starting, or from taking a new configuration: then the kernel
// goes on with the one it had, and the other nodes work.
func nodeStates(kernels []model.NodeKernel, rows []model.NodeInbound, nodes map[int64]*model.Node) map[int64]nodeState {
	own := map[int64][]model.NodeInbound{}
	for _, row := range rows {
		own[row.KernelID] = append(own[row.KernelID], row)
	}
	out := make(map[int64]nodeState, len(rows))
	for _, k := range kernels {
		node, list := nodes[k.NodeID], own[k.ID]
		state := nodeState{status: kernelStatusOnNode(k.Status, node)}
		var faulty *model.NodeInbound
		if node != nil && node.Status == 1 && (k.Status == kernelStatusError || k.Status == kernelStatusPending) {
			faulty = faultyNode(k.LastError, list)
			state.problem = strings.TrimPrefix(k.LastError, kernelDown)
			if refused := refusedBy(errors.New(k.LastError)); refused != nil {
				state = nodeState{kernelStatusRunning, refused.reason}
			}
		}
		problem := state.problem
		if faulty != nil && k.KernelType == kernel.TypeSnell {
			// Snell runs a process for each node: the others do not notice.
			state = nodeState{status: kernelStatusRunning}
		}
		for i := range list {
			out[list[i].ID] = state
		}
		if faulty != nil {
			out[faulty.ID] = nodeState{kernelStatusFailed, problem}
		}
	}
	return out
}

// shownNodeStates is nodeStates for all nodes of the panel.
func (h *Handler) shownNodeStates(rows []model.NodeInbound) (map[int64]nodeState, error) {
	kernels, err := h.repo.ListNodeKernels(0)
	if err != nil {
		return nil, err
	}
	nodes := map[int64]*model.Node{}
	for _, k := range kernels {
		if _, ok := nodes[k.NodeID]; !ok {
			if nodes[k.NodeID], err = h.repo.GetNodeByID(k.NodeID); err != nil {
				return nil, err
			}
		}
	}
	return nodeStates(kernels, rows, nodes), nil
}
