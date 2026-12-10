package node

import (
	"errors"
	"math/big"
	"net"
	"net/rpc"
	"slices"
	"time"
)

const rpcServiceName = "NodeRPC"

// NodeRPC exposes the node's RPC methods through a separate method set.
type NodeRPC Node

func callRPC(address, method string, request, reply any) error {
	return callRPCWithTimeout(address, method, request, reply, time.Second)
}

func callRPCWithTimeout(address, method string, request, reply any, timeout time.Duration) error {
	if method == "" {
		return errors.New("invalid RPC call")
	}

	conn, err := net.DialTimeout("tcp", address, timeout)
	if err != nil {
		return err
	}
	if err := conn.SetDeadline(time.Now().Add(timeout)); err != nil {
		conn.Close()
		return err
	}
	client := rpc.NewClient(conn)
	defer client.Close()

	err = client.Call(method, request, reply)
	var networkError net.Error
	if errors.As(err, &networkError) && networkError.Timeout() {
		return errors.New("rpc timeout")
	}
	return err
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
