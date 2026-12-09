package node

import (
	"math/big"
	"time"
)

type NodeRef struct {
	// Concatenation of ip and port: "<IP>:<Port>"
	Address string
	ID      *big.Int
}

type NodeMetrics struct {
	stabilizeInterval        time.Duration
	fixFingersInterval       time.Duration
	checkPredecessorInterval time.Duration
}

type Node struct {
	NodeMetrics
	SelfRef     NodeRef
	Successors  []NodeRef
	Predecessor *NodeRef
	FingerTable []NodeRef
	Files       map[string]string
}

type NodeRPC Node

func (n *Node) invariant() bool {
	return n.SelfRef.Address != "" &&
		n.SelfRef.ID != nil &&
		n.SelfRef.ID.Sign() >= 0 &&
		n.Successors != nil &&
		n.FingerTable != nil &&
		n.Files != nil &&
		n.stabilizeInterval > 0 &&
		n.fixFingersInterval > 0 &&
		n.checkPredecessorInterval > 0
}
