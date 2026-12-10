package node

import (
	"context"
	"fmt"
	"net"
	"slices"
	"time"

	"github.com/spf13/cobra"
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

// The node mutex guards the published observation and its latest results.
type ringObservation struct {
	address string
	cancel  context.CancelFunc
	peers   []NodeRef
	scanned bool
}

func (n *Node) observe(cmd *cobra.Command, args []string) error {
	address := args[0]
	if err := ValidateBind(address); err != nil {
		return err
	}
	host, _, _ := net.SplitHostPort(address)
	if host == "" {
		return fmt.Errorf("observe address must include a host")
	}

	ctx, cancel := context.WithCancel(context.Background())
	watch := &ringObservation{address: address, cancel: cancel}
	n.mu.Lock()
	if n.observation != nil {
		n.observation.cancel()
	}
	n.observation = watch
	n.mu.Unlock()

	go n.observeRing(ctx, watch)
	cmd.Printf("Observing %s. Use PrintState to see the ring.\n", address)
	return nil
}

func (n *Node) stopObserving() {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.observation != nil {
		n.observation.cancel()
		n.observation = nil
	}
}

func (n *Node) observeRing(ctx context.Context, watch *ringObservation) {
	ticker := time.NewTicker(n.stabilizeInterval)
	defer ticker.Stop()

	// Keep the last reachable peers as alternate entry points if the seed exits.
	var known []NodeRef
	for {
		peers := scanRing(ctx, watch.address, known, readRingView)
		n.mu.Lock()
		if n.observation != watch {
			n.mu.Unlock()
			return
		}
		watch.peers, watch.scanned = peers, true
		n.mu.Unlock()
		if len(peers) > 0 {
			known = peers
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func readRingView(address string) (RingView, error) {
	var view RingView
	err := callRPC(address, rpcServiceName+".RingView", &struct{}{}, &view)
	return view, err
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
