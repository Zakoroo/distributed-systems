package chord

import (
	"context"
	"errors"
	"math/big"
	"net"
	"net/rpc"
	"slices"
	"testing"
)

func TestRingViewDoesNotShareSuccessorSlice(t *testing.T) {
	n, err := New("127.0.0.1:4170", "10", 1)
	if err != nil {
		t.Fatal(err)
	}
	var view RingView
	if err := n.RingView(&struct{}{}, &view); err != nil {
		t.Fatal(err)
	}
	if view.Self != n.self || len(view.Successors) != 1 || view.Successors[0] != n.self {
		t.Fatalf("unexpected ring view: %+v", view)
	}
	view.Successors[0] = NodeRef{}
	if n.successors[0] != n.self || n.predecessor != nil {
		t.Fatal("reading ring state changed the node's routing state")
	}
}

func TestScanRingFollowsSuccessorsAndSurvivesSeedLoss(t *testing.T) {
	a := NodeRef{Address: "127.0.0.1:4170", ID: big.NewInt(10)}
	b := NodeRef{Address: "127.0.0.1:4171", ID: big.NewInt(20)}
	c := NodeRef{Address: "127.0.0.1:4172", ID: big.NewInt(30)}
	views := map[string]RingView{
		a.Address: {Self: a, Successors: []NodeRef{b}},
		b.Address: {Self: b, Successors: []NodeRef{c}},
		c.Address: {Self: c, Successors: []NodeRef{a}},
	}
	read := func(address string) (RingView, error) {
		view, ok := views[address]
		if !ok {
			return RingView{}, errors.New("unreachable")
		}
		return view, nil
	}
	ctx := context.Background()
	peers := scanRing(ctx, a.Address, nil, read)
	if !slices.Equal(peers, []NodeRef{a, b, c}) {
		t.Fatalf("scan returned %v, want all three peers", peers)
	}
	delete(views, a.Address)
	if got := scanRing(ctx, a.Address, peers, read); !slices.Equal(got, []NodeRef{b, c}) {
		t.Fatalf("scan after seed loss returned %v, want surviving peers", got)
	}
}

func TestRingViewOverRPC(t *testing.T) {
	n, err := New("127.0.0.1:4170", "10", 1)
	if err != nil {
		t.Fatal(err)
	}
	server := rpc.NewServer()
	if err := server.RegisterName("Chord", n); err != nil {
		t.Fatal(err)
	}
	serverConn, clientConn := net.Pipe()
	go server.ServeConn(serverConn)
	client := rpc.NewClient(clientConn)
	defer client.Close()
	var view RingView
	if err := client.Call("Chord.RingView", &struct{}{}, &view); err != nil {
		t.Fatal(err)
	}
	if view.Self.Address != "127.0.0.1:4170" || view.Self.ID.Int64() != 10 ||
		len(view.Successors) != 1 || view.Successors[0].ID.Cmp(view.Self.ID) != 0 {
		t.Fatalf("unexpected RPC response: %+v", view)
	}
}
