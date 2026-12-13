package chord

import (
	"errors"
	"math/big"
	"testing"
)

func TestSingletonLookup(t *testing.T) {
	n, err := New("127.0.0.1:4170", "10", 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(n.successors) != 3 || len(n.fingers) != m {
		t.Fatal("incorrect initial routing tables")
	}

	// A decoded node reference has an independent big.Int with the same value.
	start := NodeRef{Address: n.self.Address, ID: big.NewInt(10)}
	for _, key := range []int64{0, 10, 11} {
		got, err := n.find(big.NewInt(key), start)
		if err != nil || got != n.self {
			t.Fatalf("Find(%d) = %v, %v; want self", key, got, err)
		}
	}
}

func TestFindRejectsInvalidInputs(t *testing.T) {
	n, err := New("127.0.0.1:4170", "10", 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []*big.Int{nil, big.NewInt(-1), new(big.Int).Lsh(big.NewInt(1), m)} {
		if err := n.FindSuccessor(id, &FindReply{}); err == nil {
			t.Fatalf("RPC accepted invalid identifier %v", id)
		}
	}
	if _, err := n.find(big.NewInt(1), NodeRef{Address: n.self.Address}); err == nil {
		t.Fatal("lookup accepted a reference with a missing ID")
	}
}

func TestPredecessorNotifications(t *testing.T) {
	n, err := New("127.0.0.1:4170", "10", 1)
	if err != nil {
		t.Fatal(err)
	}
	reply := FindReply{Found: true}
	if err := n.FindPredecessor(&struct{}{}, &reply); err != nil || reply.Found {
		t.Fatalf("expected no predecessor, got %+v, %v", reply, err)
	}
	for _, id := range []int64{3, 7, 5} {
		ref := NodeRef{Address: "127.0.0.1:4171", ID: big.NewInt(id)}
		if err := n.Notify(&ref, &struct{}{}); err != nil {
			t.Fatal(err)
		}
	}
	if err := n.FindPredecessor(&struct{}{}, &reply); err != nil || !reply.Found || reply.Ref.ID.Int64() != 7 {
		t.Fatalf("expected predecessor 7, got %+v, %v", reply, err)
	}
}

func TestStabilizeSingleton(t *testing.T) {
	n, err := New("127.0.0.1:4170", "10", 3)
	if err != nil {
		t.Fatal(err)
	}
	n.Stabilize()
	if len(n.successors) != 1 || n.successors[0] != n.self || cap(n.successors) != 3 {
		t.Fatalf("unexpected singleton successor list: %v", n.successors)
	}
}

func TestFixFingersAdvancesPerNode(t *testing.T) {
	n, err := New("127.0.0.1:4170", "10", 1)
	if err != nil {
		t.Fatal(err)
	}
	first := n
	second, err := New("127.0.0.1:4171", "10", 1)
	if err != nil {
		t.Fatal(err)
	}
	first.successors = nil
	first.FixFingers()
	if first.nextFinger != 1 || second.nextFinger != 0 {
		t.Fatal("failed lookup must advance only the current node's cursor")
	}
	second.fingers[0] = NodeRef{}
	second.FixFingers()
	if second.fingers[0] != second.self || second.nextFinger != 1 {
		t.Fatal("singleton finger repair did not set the first entry")
	}
}

func TestCheckPredecessorWithoutPeer(t *testing.T) {
	n, err := New("127.0.0.1:4170", "10", 1)
	if err != nil {
		t.Fatal(err)
	}
	n.CheckPredecessor()
	if n.predecessor != nil {
		t.Fatal("predecessor should remain unset")
	}
	n.predecessor = &NodeRef{}
	n.CheckPredecessor()
	if n.predecessor != nil {
		t.Fatal("invalid predecessor should be cleared")
	}
}

// A writer must be excluded for the whole callback, including on an error path.
func TestPlacementGuardsDecision(t *testing.T) {
	ring, err := New("127.0.0.1:4170", "10", 1)
	if err != nil {
		t.Fatal(err)
	}
	err = ring.WithPlacement(big.NewInt(10), func(view Placement) error {
		if ring.mu.TryLock() {
			ring.mu.Unlock()
			t.Fatal("routing state can change during decision")
		}
		if !view.Owns {
			t.Fatal("node must own its own ID")
		}
		view.Successors[0] = NodeRef{}
		return errors.New("decision failed")
	})
	if err == nil || err.Error() != "decision failed" || !ring.mu.TryLock() {
		t.Fatal("decision error lost or read lock leaked")
	}
	defer ring.mu.Unlock()
	if ring.successors[0] != ring.self {
		t.Fatal("callback mutated routing state")
	}
}
