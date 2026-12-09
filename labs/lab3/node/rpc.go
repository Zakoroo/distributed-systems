package node

import (
	"errors"
	"net"
	"net/rpc"
	"time"
)

func (n *Node) call(address string, method string, request any, reply any) error {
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

	done := make(chan *rpc.Call, 1)
	rpcCall := client.Go(method, request, reply, done)
	select {
	case <-done:
		return rpcCall.Error
	case <-time.After(timeout):
		return errors.New("rpc timeout")
	}
}

// Ping another node assuming it serving the rp
func (n *NodeRPC) Ping(_ *struct{}, _ *struct{}) error {
	return nil
}
