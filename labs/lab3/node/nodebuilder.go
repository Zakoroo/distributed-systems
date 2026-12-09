package node

import (
	"math/big"
	"slices"
	"strconv"
	"time"
)

type NodeBulider struct {
	NodeRef
	NodeMetrics
	r int // number of successors
}

func New(address string, id string) (*NodeBulider, error) {
	var nodeID *big.Int
	if id == "" {
		nodeID = HashString(address)
	} else {
		value, err := strconv.ParseInt(id, 10, 64)
		if err != nil {
			return nil, err
		}
		nodeID = big.NewInt(value)
	}
	return &NodeBulider{NodeRef: NodeRef{Address: address, ID: nodeID}}, nil
}

func (nb *NodeBulider) SetMetric(metric string, value any) *NodeBulider {
	v, ok := value.(int)
	if !ok {
		return nb
	}

	switch metric {
	case "r":
		nb.r = v
	case "ts":
		nb.stabilizeInterval = time.Duration(v) * time.Millisecond
	case "tff":
		nb.fixFingersInterval = time.Duration(v) * time.Millisecond
	case "tcp":
		nb.checkPredecessorInterval = time.Duration(v) * time.Millisecond
	}
	return nb
}

func (nb *NodeBulider) Build() *Node {
	if nb.r <= 0 {
		nb.r = 1
	}
	if nb.stabilizeInterval <= 0 {
		nb.stabilizeInterval = time.Second
	}
	if nb.fixFingersInterval <= 0 {
		nb.fixFingersInterval = 300 * time.Millisecond
	}
	if nb.checkPredecessorInterval <= 0 {
		nb.checkPredecessorInterval = time.Second
	}

	return &Node{
		NodeMetrics: nb.NodeMetrics,
		SelfRef:     nb.NodeRef,
		Successors:  slices.Repeat([]NodeRef{nb.NodeRef}, nb.r),
		FingerTable: slices.Repeat([]NodeRef{nb.NodeRef}, m),
		Files:       make(map[string]string),
	}
}
