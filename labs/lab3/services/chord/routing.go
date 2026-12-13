package chord

import (
	"errors"
	"fmt"
	"math/big"
	"slices"

	"github.com/Zakoroo/distributed-systems/labs/lab3/transport"
)

// valid rejects incomplete references before they become routing candidates.
func (ref NodeRef) valid() bool {
	return ref.Address != "" && validID(ref.ID)
}

// validID accepts keys in the unsigned 160-bit ring.
func validID(id *big.Int) bool {
	return id != nil && id.Sign() >= 0 && id.BitLen() <= m
}

// live caches each liveness probe for one routing or maintenance pass.
func (s *Service) live(ref NodeRef, checked map[string]bool) bool {
	if !ref.valid() {
		return false
	}
	if ref.Address == s.self.Address {
		return ref.ID.Cmp(s.self.ID) == 0
	}
	if live, ok := checked[ref.Address]; ok {
		return live
	}
	err := Ping(ref.Address)
	checked[ref.Address] = err == nil
	return err == nil
}

// closestPrecedingNode scans backwards to take the largest safe clockwise jump.
func (s *Service) closestPrecedingNode(id *big.Int, fingers []NodeRef, checked map[string]bool) NodeRef {
	for _, finger := range slices.Backward(fingers) {
		if finger.valid() && between(finger.ID, s.self.ID, id, false) && s.live(finger, checked) {
			return finger
		}
	}
	return s.self
}

// findSuccessor returns either the owner or the next peer for the caller to query.
func (s *Service) findSuccessor(id *big.Int) (bool, NodeRef) {
	if id.Cmp(s.self.ID) == 0 {
		return true, s.self
	}

	// A liveness probe can block. Read both tables before contacting any peer.
	successors, fingers := s.Tables()
	checked := make(map[string]bool)
	for _, successor := range successors {
		if !s.live(successor, checked) {
			continue
		}
		if between(id, s.self.ID, successor.ID, true) {
			return true, successor
		}
		finger := s.closestPrecedingNode(id, fingers, checked)
		if finger.Address != s.self.Address {
			return false, finger
		}
		return false, successor
	}
	return false, s.closestPrecedingNode(id, fingers, checked)
}

// Find resolves a key starting at this node.
func (s *Service) Find(id *big.Int) (NodeRef, error) {
	return s.find(id, s.self)
}

// find follows one hop per RPC. A joining node starts at a known member.
func (s *Service) find(id *big.Int, start NodeRef) (NodeRef, error) {
	if !validID(id) {
		return NodeRef{}, errors.New("invalid lookup ID")
	}

	next := start
	// Stop on loops while peers disagree about the ring during a join or failure.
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
		if next.Address == s.self.Address && next.ID.Cmp(s.self.ID) == 0 {
			reply.Found, reply.Ref = s.findSuccessor(id)
		} else if err := transport.Call(next.Address, "Chord.FindSuccessor", id, &reply); err != nil {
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

// Join seeds the first successor. Stabilization fills the remaining slots.
func (s *Service) Join(address string) error {
	if err := transport.ValidateAddress(address); err != nil {
		return err
	}
	if address == s.self.Address {
		return errors.New("cannot join through this node's own address")
	}
	// Only the seed address is needed to ask for the first hop.
	successor, err := s.find(s.self.ID, NodeRef{Address: address, ID: HashString(address)})
	if err != nil {
		return fmt.Errorf("join through %s: %w", address, err)
	}
	if successor.ID.Cmp(s.self.ID) == 0 {
		return errors.New("node ID already exists in the ring")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.predecessor = nil
	s.successors[0] = successor
	return nil
}
