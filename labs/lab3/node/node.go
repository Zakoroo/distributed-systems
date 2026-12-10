package node

import (
	"errors"
	"fmt"
	"math/big"
	"slices"
	"sync"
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
	nextFinger int
	mu         sync.RWMutex // protects routing state once the server starts
	NodeMetrics
	SelfRef      NodeRef
	Successors   []NodeRef
	Predecessor  *NodeRef
	FingerTable  []NodeRef
	storageDir   string
	fileVersions map[string]FileVersion
	observation  *ringObservation
}

func (n *Node) invariant() bool {
	return n.SelfRef.valid() &&
		len(n.Successors) > 0 &&
		n.FingerTable != nil &&
		n.stabilizeInterval > 0 &&
		n.fixFingersInterval > 0 &&
		n.checkPredecessorInterval > 0
}

func (ref NodeRef) valid() bool {
	return ref.Address != "" && validID(ref.ID)
}

func validID(id *big.Int) bool {
	return id != nil && id.Sign() >= 0 && id.BitLen() <= m
}

func (n *Node) live(ref NodeRef, checked map[string]bool) bool {
	if !ref.valid() {
		return false
	}
	if ref.Address == n.SelfRef.Address {
		return ref.ID.Cmp(n.SelfRef.ID) == 0
	}
	if live, ok := checked[ref.Address]; ok {
		return live
	}
	err := callRPC(ref.Address, rpcServiceName+".Ping", &struct{}{}, &struct{}{})
	checked[ref.Address] = err == nil
	return err == nil
}

func (n *Node) ClosestPrecedingNode(id *big.Int) NodeRef {
	n.mu.RLock()
	fingers := slices.Clone(n.FingerTable)
	n.mu.RUnlock()
	return n.closestPrecedingNode(id, fingers, make(map[string]bool))
}

func (n *Node) closestPrecedingNode(id *big.Int, fingers []NodeRef, checked map[string]bool) NodeRef {
	if validID(id) {
		for _, finger := range slices.Backward(fingers) {
			if finger.valid() && between(finger.ID, n.SelfRef.ID, id, false) && n.live(finger, checked) {
				return finger
			}
		}
	}
	return n.SelfRef
}

func (n *Node) FindSuccessor(id *big.Int) (bool, NodeRef) {
	if !validID(id) {
		return false, NodeRef{}
	}
	if id.Cmp(n.SelfRef.ID) == 0 {
		return true, n.SelfRef
	}

	n.mu.RLock()
	successors, fingers := slices.Clone(n.Successors), slices.Clone(n.FingerTable)
	n.mu.RUnlock()
	checked := make(map[string]bool)
	for _, successor := range successors {
		if !n.live(successor, checked) {
			continue
		}
		if between(id, n.SelfRef.ID, successor.ID, true) {
			return true, successor
		}
		finger := n.closestPrecedingNode(id, fingers, checked)
		if finger.Address != n.SelfRef.Address {
			return false, finger
		}
		return false, successor
	}
	return false, n.closestPrecedingNode(id, fingers, checked)
}

func (n *Node) Find(id *big.Int, start NodeRef) (NodeRef, error) {
	if !validID(id) {
		return NodeRef{}, errors.New("invalid lookup ID")
	}

	next := start
	visited := make(map[string]bool)
	for range m {
		if !next.valid() {
			return NodeRef{}, errors.New("invalid lookup node")
		}
		if visited[next.Address] {
			return NodeRef{}, fmt.Errorf("lookup for id=%s revisited %s", id, next.Address)
		}
		visited[next.Address] = true

		var reply FindReply
		if next.Address == n.SelfRef.Address && next.ID.Cmp(n.SelfRef.ID) == 0 {
			reply.Found, reply.Ref = n.FindSuccessor(id)
		} else if err := callRPC(next.Address, rpcServiceName+".FindSuccessor", id, &reply); err != nil {
			return NodeRef{}, fmt.Errorf("FindSuccessor at %s: %w", next.Address, err)
		}
		if !reply.Ref.valid() {
			return NodeRef{}, errors.New("invalid successor returned by lookup")
		}
		if reply.Found {
			return reply.Ref, nil
		}
		next = reply.Ref
	}
	return NodeRef{}, fmt.Errorf("could not find successor to id=%s", id)
}

func (n *Node) Join(ref NodeRef) error {
	if ref.Address == n.SelfRef.Address {
		return errors.New("cannot join through this node's own address")
	}
	successor, err := n.Find(n.SelfRef.ID, ref)
	if err != nil {
		return fmt.Errorf("join through %s: %w", ref.Address, err)
	}
	if successor.ID.Cmp(n.SelfRef.ID) == 0 {
		return errors.New("node ID already exists in the ring")
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	n.Predecessor = nil
	n.Successors[0] = successor
	return nil
}

func (n *Node) Stabilize() {
	n.mu.RLock()
	old := slices.Clone(n.Successors)
	limit := max(1, cap(n.Successors))
	n.mu.RUnlock()

	checked := make(map[string]bool)
	localPredecessor := n.findPredecessor()
	successor := n.SelfRef
	for _, ref := range old {
		if ref.Address != n.SelfRef.Address && n.live(ref, checked) {
			successor = ref
			break
		}
	}

	var predecessor FindReply
	if successor.Address == n.SelfRef.Address {
		predecessor = localPredecessor
	} else {
		_ = callRPC(successor.Address, rpcServiceName+".FindPredecessor", &struct{}{}, &predecessor)
	}
	if predecessor.Found && n.live(predecessor.Ref, checked) &&
		between(predecessor.Ref.ID, n.SelfRef.ID, successor.ID, false) {
		successor = predecessor.Ref
	}

	var peers []NodeRef
	if successor.Address != n.SelfRef.Address {
		_ = callRPC(successor.Address, rpcServiceName+".SuccessorList", &struct{}{}, &peers)
	}
	next := make([]NodeRef, 0, limit)
	next = append(next, successor)
	seen := map[string]bool{n.SelfRef.Address: true, successor.Address: true}
	for _, candidates := range [][]NodeRef{peers, old} {
		for _, ref := range candidates {
			if len(next) == limit {
				break
			}
			if live, checked := checked[ref.Address]; checked && !live {
				continue
			}
			if ref.valid() && !seen[ref.Address] && successor.Address != n.SelfRef.Address {
				next = append(next, ref)
				seen[ref.Address] = true
			}
		}
	}
	// Keep backup successors in clockwise order, including across ID zero.
	slices.SortFunc(next, func(a, b NodeRef) int {
		aWrap, bWrap := a.ID.Cmp(n.SelfRef.ID) <= 0, b.ID.Cmp(n.SelfRef.ID) <= 0
		if aWrap != bWrap {
			if aWrap {
				return 1
			}
			return -1
		}
		return a.ID.Cmp(b.ID)
	})
	n.mu.Lock()
	n.Successors = next
	n.mu.Unlock()

	if next[0].Address != n.SelfRef.Address {
		_ = callRPC(next[0].Address, rpcServiceName+".Notify", &n.SelfRef, &struct{}{})
	}
}

func (n *Node) findPredecessor() FindReply {
	n.mu.RLock()
	defer n.mu.RUnlock()
	if n.Predecessor == nil {
		return FindReply{}
	}
	return FindReply{Ref: *n.Predecessor, Found: true}
}

func (n *Node) FixFingers() {
	n.mu.Lock()
	if len(n.FingerTable) == 0 {
		n.mu.Unlock()
		return
	}
	index := n.nextFinger
	n.nextFinger = (index + 1) % len(n.FingerTable)
	n.mu.Unlock()

	successor, err := n.Find(jump(n.SelfRef.ID, index+1), n.SelfRef)
	if err != nil {
		return
	}
	n.mu.Lock()
	n.FingerTable[index] = successor
	n.mu.Unlock()
}

func (n *Node) CheckPredecessor() {
	n.mu.RLock()
	predecessor := n.Predecessor
	n.mu.RUnlock()

	if predecessor == nil || n.live(*predecessor, make(map[string]bool)) {
		return
	}

	n.mu.Lock()
	defer n.mu.Unlock()
	// Notify may have replaced the predecessor while the probe was in flight.
	if n.Predecessor == predecessor {
		n.Predecessor = nil
	}
}
