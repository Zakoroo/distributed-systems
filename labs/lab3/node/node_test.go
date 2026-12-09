package node

import (
	"math/big"
	"testing"
	"time"
)

func TestSingletonLookup(t *testing.T) {
	builder, err := New("127.0.0.1:4170", "10")
	if err != nil {
		t.Fatal(err)
	}
	n := builder.SetMetric("r", 3).SetMetric("ts", 5).Build()
	if len(n.Successors) != 3 || len(n.FingerTable) != m || n.stabilizeInterval != 5*time.Millisecond {
		t.Fatal("incorrect initial routing tables or interval")
	}

	// A decoded node reference has an independent big.Int with the same value.
	start := NodeRef{Address: n.SelfRef.Address, ID: big.NewInt(10)}
	for _, key := range []int64{0, 10, 11} {
		got, err := n.Find(big.NewInt(key), start)
		if err != nil || got != n.SelfRef {
			t.Fatalf("Find(%d) = %v, %v; want self", key, got, err)
		}
	}
}

func TestFindRejectsInvalidInputs(t *testing.T) {
	builder, err := New("127.0.0.1:4170", "10")
	if err != nil {
		t.Fatal(err)
	}
	n := builder.Build()
	for _, id := range []*big.Int{nil, big.NewInt(-1), new(big.Int).Lsh(big.NewInt(1), m)} {
		if err := (*NodeRPC)(n).FindSuccessor(id, &FindReply{}); err == nil {
			t.Fatalf("RPC accepted invalid identifier %v", id)
		}
	}
	if _, err := n.Find(big.NewInt(1), NodeRef{Address: n.SelfRef.Address}); err == nil {
		t.Fatal("lookup accepted a reference with a missing ID")
	}
}

func TestPredecessorNotifications(t *testing.T) {
	builder, err := New("127.0.0.1:4170", "10")
	if err != nil {
		t.Fatal(err)
	}
	n := builder.Build()
	rpc := (*NodeRPC)(n)
	reply := FindReply{Found: true}
	if err := rpc.FindPredecessor(&struct{}{}, &reply); err != nil || reply.Found {
		t.Fatalf("expected no predecessor, got %+v, %v", reply, err)
	}
	for _, id := range []int64{3, 7, 5} {
		ref := NodeRef{Address: "127.0.0.1:4171", ID: big.NewInt(id)}
		if err := rpc.Notify(&ref, &struct{}{}); err != nil {
			t.Fatal(err)
		}
	}
	if err := rpc.FindPredecessor(&struct{}{}, &reply); err != nil || !reply.Found || reply.Ref.ID.Int64() != 7 {
		t.Fatalf("expected predecessor 7, got %+v, %v", reply, err)
	}
}

func TestStabilizeSingleton(t *testing.T) {
	builder, err := New("127.0.0.1:4170", "10")
	if err != nil {
		t.Fatal(err)
	}
	n := builder.SetMetric("r", 3).Build()
	n.Stabilize()
	if len(n.Successors) != 1 || n.Successors[0] != n.SelfRef || cap(n.Successors) != 3 {
		t.Fatalf("unexpected singleton successor list: %v", n.Successors)
	}
}

func TestFixFingersAdvancesPerNode(t *testing.T) {
	builder, err := New("127.0.0.1:4170", "10")
	if err != nil {
		t.Fatal(err)
	}
	first, second := builder.Build(), builder.Build()
	first.Successors = nil
	first.FixFingers()
	if first.nextFinger != 1 || second.nextFinger != 0 {
		t.Fatal("failed lookup must advance only the current node's cursor")
	}
	second.FingerTable[0] = NodeRef{}
	second.FixFingers()
	if second.FingerTable[0] != second.SelfRef || second.nextFinger != 1 {
		t.Fatal("singleton finger repair did not set the first entry")
	}
}

func TestCheckPredecessorWithoutPeer(t *testing.T) {
	builder, err := New("127.0.0.1:4170", "10")
	if err != nil {
		t.Fatal(err)
	}
	n := builder.Build()
	n.CheckPredecessor()
	if n.Predecessor != nil {
		t.Fatal("predecessor should remain unset")
	}
	n.Predecessor = &NodeRef{}
	n.CheckPredecessor()
	if n.Predecessor != nil {
		t.Fatal("invalid predecessor should be cleared")
	}
}
