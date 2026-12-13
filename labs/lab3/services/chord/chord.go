// Package chord routes keys and maintains ring membership independently of storage.
package chord

import (
	"errors"
	"math/big"
	"slices"
	"strconv"
	"sync"

	"github.com/Zakoroo/distributed-systems/labs/lab3/transport"
)

// NodeRef identifies one ring member. IDs are immutable after publication.
// Use a new big.Int as the receiver of arithmetic on an ID.
type NodeRef struct {
	Address string
	ID      *big.Int
}

// Service owns the local routing tables. Only self is immutable. Copy the
// routing data needed for an RPC under mu, then release mu before dialing.
type Service struct {
	self        NodeRef
	mu          sync.RWMutex
	successors  []NodeRef
	predecessor *NodeRef
	fingers     []NodeRef
	nextFinger  int
}

// New starts a singleton ring. An empty ID selects the hash of the address.
func New(address, id string, successors int) (*Service, error) {
	if err := transport.ValidateAddress(address); err != nil {
		return nil, err
	}
	self := NodeRef{Address: address, ID: HashString(address)}
	if id != "" {
		value, err := strconv.ParseInt(id, 10, 64)
		if err != nil || value < 0 {
			return nil, errors.New("expected a non-negative integer node ID")
		}
		self.ID = big.NewInt(value)
	}
	if successors < 1 || successors > 32 {
		return nil, errors.New("successor count must be between 1 and 32")
	}
	return &Service{
		self:       self,
		successors: slices.Repeat([]NodeRef{self}, successors),
		fingers:    slices.Repeat([]NodeRef{self}, m),
	}, nil
}

// Self returns the identity used for the lifetime of the service.
func (s *Service) Self() NodeRef { return s.self }

// Successors returns a snapshot that remains safe to iterate during stabilization.
func (s *Service) Successors() []NodeRef {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Clone(s.successors)
}

// Tables copies both tables together so a caller can format them without holding mu.
func (s *Service) Tables() (successors, fingers []NodeRef) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Clone(s.successors), slices.Clone(s.fingers)
}

// Placement describes the local view of a key and the peers following this node.
type Placement struct {
	Owns       bool
	Successors []NodeRef
}

// WithPlacement keeps the local ownership interval stable through a short decision.
// The caller takes any other locks first. The callback must not reenter Chord,
// acquire more locks or make network calls. Remote peers can still change.
func (s *Service) WithPlacement(id *big.Int, decide func(Placement) error) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	// Without a predecessor we can only confirm ownership of our exact ID.
	owns := id.Cmp(s.self.ID) == 0 ||
		(s.predecessor != nil && between(id, s.predecessor.ID, s.self.ID, true))
	return decide(Placement{Owns: owns, Successors: slices.Clone(s.successors)})
}
