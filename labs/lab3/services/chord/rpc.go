package chord

import (
	"errors"
	"math/big"

	"github.com/Zakoroo/distributed-systems/labs/lab3/transport"
)

// Ping asks a remote Chord service to confirm it is reachable.
func Ping(address string) error {
	return transport.Call(address, "Chord.Ping", &struct{}{}, &struct{}{})
}

// Ping replies to a peer's liveness check.
func (s *Service) Ping(_ *struct{}, _ *struct{}) error {
	return nil
}

// FindReply distinguishes a final answer from a suggested next hop.
type FindReply struct {
	Ref   NodeRef
	Found bool
}

// FindSuccessor serves one step of an iterative lookup.
func (s *Service) FindSuccessor(id *big.Int, findReply *FindReply) error {
	if !validID(id) {
		return errors.New("invalid lookup ID")
	}
	findReply.Found, findReply.Ref = s.findSuccessor(id)
	return nil
}

// FindPredecessor reports the current predecessor for a stabilizing peer.
func (s *Service) FindPredecessor(_ *struct{}, reply *FindReply) error {
	*reply = s.findPredecessor()
	return nil
}

// SuccessorsOf reads the list from its owner, avoiding a round trip for self.
func (s *Service) SuccessorsOf(address string) ([]NodeRef, error) {
	if address == s.self.Address {
		return s.Successors(), nil
	}
	var refs []NodeRef
	err := transport.Call(address, "Chord.SuccessorList", &struct{}{}, &refs)
	return refs, err
}

// SuccessorList gives peers a snapshot for failover.
func (s *Service) SuccessorList(_ *struct{}, reply *[]NodeRef) error {
	*reply = s.Successors()
	return nil
}

// Notify accepts a closer predecessor in the clockwise interval ending at self.
func (s *Service) Notify(ref *NodeRef, _ *struct{}) error {
	if ref == nil || !ref.valid() {
		return errors.New("invalid predecessor candidate")
	}
	if ref.ID.Cmp(s.self.ID) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.predecessor == nil || between(ref.ID, s.predecessor.ID, s.self.ID, false) {
		candidate := *ref
		s.predecessor = &candidate
	}
	return nil
}
