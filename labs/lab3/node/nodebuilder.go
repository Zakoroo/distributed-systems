package node

import (
	"crypto/sha1"
	"math/big"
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
		nodeID = hashString(address)
	} else {
		value, err := strconv.ParseInt(id, 10, 64)
		if err != nil {
			return nil, err
		}
		nodeID = big.NewInt(value)
	}
	return &NodeBulider{NodeRef: NodeRef{Address: address, ID: nodeID}}, nil
}

func hashString(input string) *big.Int {
	digest := sha1.Sum([]byte(input))
	return new(big.Int).SetBytes(digest[:])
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
		nb.stabilizeInterval = time.Duration(v)
	case "tff":
		nb.fixFingersInterval = time.Duration(v)
	case "tcp":
		nb.checkPredecessorInterval = time.Duration(v)
	}
	return nb
}

func (nb *NodeBulider) Build() *Node {
	if nb.r <= 0 {
		nb.r = 10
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
		Successors:  append(make([]NodeRef, nb.r), nb.NodeRef),
		FingerTable: make([]NodeRef, sha1.Size*8),
		Files:       make(map[string]string),
	}
}
