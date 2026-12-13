package chord

import (
	"slices"

	"github.com/Zakoroo/distributed-systems/labs/lab3/transport"
)

// Stabilize selects a reachable successor, then asks whether a closer peer has joined.
func (s *Service) Stabilize() {
	s.mu.RLock()
	old := slices.Clone(s.successors)
	limit := max(1, cap(s.successors))
	s.mu.RUnlock()

	checked := make(map[string]bool)
	localPredecessor := s.findPredecessor()
	successor := s.self
	for _, ref := range old {
		if ref.Address != s.self.Address && s.live(ref, checked) {
			successor = ref
			break
		}
	}

	var predecessor FindReply
	if successor.Address == s.self.Address {
		predecessor = localPredecessor
	} else {
		_ = transport.Call(successor.Address, "Chord.FindPredecessor", &struct{}{}, &predecessor)
	}
	if predecessor.Found && s.live(predecessor.Ref, checked) &&
		between(predecessor.Ref.ID, s.self.ID, successor.ID, false) {
		successor = predecessor.Ref
	}

	var peers []NodeRef
	if successor.Address != s.self.Address {
		peers, _ = s.SuccessorsOf(successor.Address)
	}
	// Fill spare slots from the old list if the successor returned too few peers.
	next := make([]NodeRef, 0, limit)
	next = append(next, successor)
	seen := map[string]bool{s.self.Address: true, successor.Address: true}
	for _, candidates := range [][]NodeRef{peers, old} {
		for _, ref := range candidates {
			if len(next) == limit {
				break
			}
			if live, checked := checked[ref.Address]; checked && !live {
				continue
			}
			if ref.valid() && !seen[ref.Address] && successor.Address != s.self.Address {
				next = append(next, ref)
				seen[ref.Address] = true
			}
		}
	}
	// Keep backup successors in clockwise order, including across ID zero.
	slices.SortFunc(next, func(a, b NodeRef) int {
		aWrap, bWrap := a.ID.Cmp(s.self.ID) <= 0, b.ID.Cmp(s.self.ID) <= 0
		if aWrap != bWrap {
			if aWrap {
				return 1
			}
			return -1
		}
		return a.ID.Cmp(b.ID)
	})
	s.mu.Lock()
	s.successors = next
	s.mu.Unlock()

	if next[0].Address != s.self.Address {
		_ = transport.Call(next[0].Address, "Chord.Notify", &s.self, &struct{}{})
	}
}

// findPredecessor distinguishes an unknown predecessor from a real peer with ID zero.
func (s *Service) findPredecessor() FindReply {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.predecessor == nil {
		return FindReply{}
	}
	return FindReply{Ref: *s.predecessor, Found: true}
}

// FixFingers rotates through the table, advancing even if lookup fails.
func (s *Service) FixFingers() {
	s.mu.Lock()
	if len(s.fingers) == 0 {
		s.mu.Unlock()
		return
	}
	index := s.nextFinger
	s.nextFinger = (index + 1) % len(s.fingers)
	s.mu.Unlock()

	successor, err := s.Find(FingerStart(s.self.ID, index+1))
	if err != nil {
		return
	}
	s.mu.Lock()
	s.fingers[index] = successor
	s.mu.Unlock()
}

// CheckPredecessor clears a failed peer only if it is still our predecessor.
func (s *Service) CheckPredecessor() {
	s.mu.RLock()
	predecessor := s.predecessor
	s.mu.RUnlock()

	if predecessor == nil || s.live(*predecessor, make(map[string]bool)) {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	// Notify may have replaced the predecessor while the probe was in flight.
	if s.predecessor == predecessor {
		s.predecessor = nil
	}
}
