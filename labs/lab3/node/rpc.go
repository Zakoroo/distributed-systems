package node

import (
	"errors"
	"log"
	"net"
	"net/rpc"
	"time"
)

const rpcServiceName = "NodeRPC"

// NodeRPC exposes the node's RPC methods through a separate method set.
type NodeRPC Node

func callRPC(address, method string, request, reply any) error {
	if method == "" {
		return errors.New("invalid RPC call")
	}

	const timeout = time.Second
	conn, err := net.DialTimeout("tcp", address, timeout)
	if err != nil {
		return err
	}
	client := rpc.NewClient(conn)
	defer client.Close()

	rpcCall := client.Go(method, request, reply, nil)
	select {
	case completed := <-rpcCall.Done:
		return completed.Error
	case <-time.After(timeout):
		return errors.New("rpc timeout")
	}
}

// Ping replies to a peer's liveness check.
func (n *NodeRPC) Ping(_ *struct{}, _ *struct{}) error {
	log.Println("Ping received!")
	return nil
}
