package node

import (
	"context"
	"slices"
	"time"
)

type RingView struct {
	Self       NodeRef
	Successors []NodeRef
}

// RingView shares a snapshot without updating any ring pointers.
func (r *NodeRPC) RingView(_ *struct{}, reply *RingView) error {
	n := (*Node)(r)
	n.mu.RLock()
	defer n.mu.RUnlock()
	*reply = RingView{Self: n.SelfRef, Successors: slices.Clone(n.Successors)}
	return nil
}

// ScanRing follows read-only successor links from the seed. Known peers provide
// alternate entry points if the seed is unreachable.
func ScanRing(ctx context.Context, seed string, known []NodeRef) []NodeRef {
	return scanRing(ctx, seed, known, func(address string) (RingView, error) {
		var view RingView
		err := callRPCContext(ctx, address, rpcServiceName+".RingView", &struct{}{}, &view, time.Second*3)
		return view, err
	})
}

func scanRing(ctx context.Context, seed string, known []NodeRef, readView func(string) (RingView, error)) []NodeRef {
	queue := []string{seed}
	seen := map[string]bool{seed: true}
	var peers []NodeRef
	enqueue := func(refs []NodeRef) {
		for _, ref := range refs {
			if ref.valid() && !seen[ref.Address] {
				queue = append(queue, ref.Address)
				seen[ref.Address] = true
			}
		}
	}

	discovered := make(map[string]bool)
	for i := 0; i < len(queue) && ctx.Err() == nil; i++ {
		view, err := readView(queue[i])
		if err != nil || !view.Self.valid() {
			if i == 0 {
				enqueue(known)
			}
			continue
		}
		seen[view.Self.Address] = true
		if !discovered[view.Self.Address] {
			peers = append(peers, view.Self)
			discovered[view.Self.Address] = true
		}
		enqueue(view.Successors)
	}
	slices.SortFunc(peers, func(a, b NodeRef) int {
		return a.ID.Cmp(b.ID)
	})
	return peers
}
