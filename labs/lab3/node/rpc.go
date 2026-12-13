package node

import (
	"context"
	"errors"
	"math/big"
	"net"
	"net/rpc"
	"slices"
	"sync"
	"time"
)

const rpcServiceName = "NodeRPC"

// NodeRPC exposes the node's RPC methods through a separate method set.
type NodeRPC Node

func callRPC(address, method string, request, reply any) error {
	return callRPCWithTimeout(address, method, request, reply, time.Second*3)
}

func callRPCWithTimeout(address, method string, request, reply any, timeout time.Duration) error {
	return callRPCContext(context.Background(), address, method, request, reply, timeout)
}

// clients keeps one open connection per peer address. Opening a new TCP
// connection for every call created about 60 short-lived connections per
// second per EC2 instance. Each closed connection stays in the kernel's
// connection-tracking table for two minutes, which filled the table and made
// the kernel drop new connections.
var clients = clientPool{clients: make(map[string]*rpc.Client)}

type clientPool struct {
	mu      sync.Mutex // protects clients; never held during network I/O
	clients map[string]*rpc.Client
}

// get returns the open client for address, dialing one if needed. The bool
// reports whether the client was reused from an earlier call.
func (p *clientPool) get(ctx context.Context, address string) (*rpc.Client, bool, error) {
	p.mu.Lock()
	client, ok := p.clients[address]
	p.mu.Unlock()
	if ok {
		return client, true, nil
	}

	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, false, err
	}
	client = rpc.NewClient(conn)

	p.mu.Lock()
	defer p.mu.Unlock()
	// Another goroutine may have connected to the same peer meanwhile.
	if existing, ok := p.clients[address]; ok {
		client.Close()
		return existing, true, nil
	}
	p.clients[address] = client
	return client, false, nil
}

// drop closes client and forgets it, unless it was already replaced.
func (p *clientPool) drop(address string, client *rpc.Client) {
	p.mu.Lock()
	if p.clients[address] == client {
		delete(p.clients, address)
	}
	p.mu.Unlock()
	client.Close()
}

// callRPCContext calls method at address over a shared connection. The
// timeout covers dialing, the call, and one retry.
func callRPCContext(ctx context.Context, address, method string, request, reply any, timeout time.Duration) error {
	if method == "" {
		return errors.New("invalid RPC call")
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	for attempt := 1; ; attempt++ {
		client, reused, err := clients.get(ctx, address)
		if err != nil {
			return err
		}
		call := client.Go(method, request, reply, make(chan *rpc.Call, 1))
		select {
		case <-call.Done:
			err = call.Error
		case <-ctx.Done():
			// A shared connection cannot cancel one call, so close it. The
			// next call dials a fresh one. Wait until the call has stopped
			// writing to reply before returning.
			clients.drop(address, client)
			<-call.Done
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return errors.New("rpc timeout")
			}
			return ctx.Err()
		}

		var serverErr rpc.ServerError
		if err == nil || errors.As(err, &serverErr) {
			// The method ran (and maybe returned an error); the connection is fine.
			return err
		}
		// The connection broke, for example because the peer restarted.
		clients.drop(address, client)
		if !reused || attempt > 1 {
			return err
		}
		// A reused connection may have gone stale while idle; retry once
		// on a new connection.
	}
}

// Ping replies to a peer's liveness check.
func (r *NodeRPC) Ping(_ *struct{}, _ *struct{}) error {
	return nil
}

type FindReply struct {
	Ref   NodeRef
	Found bool
}

func (r *NodeRPC) FindSuccessor(id *big.Int, findReply *FindReply) error {
	if !validID(id) {
		return errors.New("invalid lookup ID")
	}
	n := (*Node)(r)
	found, successor := n.FindSuccessor(id)
	findReply.Found = found
	findReply.Ref = successor
	return nil
}

func (r *NodeRPC) FindPredecessor(_ *struct{}, reply *FindReply) error {
	*reply = (*Node)(r).findPredecessor()
	return nil
}

func (r *NodeRPC) SuccessorList(_ *struct{}, reply *[]NodeRef) error {
	n := (*Node)(r)
	n.mu.RLock()
	defer n.mu.RUnlock()
	*reply = slices.Clone(n.Successors)
	return nil
}

func (r *NodeRPC) Notify(ref *NodeRef, _ *struct{}) error {
	n := (*Node)(r)
	if ref == nil || !ref.valid() {
		return errors.New("invalid predecessor candidate")
	}
	if ref.ID.Cmp(n.SelfRef.ID) == 0 {
		return nil
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.Predecessor == nil || between(ref.ID, n.Predecessor.ID, n.SelfRef.ID, false) {
		candidate := *ref
		n.Predecessor = &candidate
	}
	return nil
}
