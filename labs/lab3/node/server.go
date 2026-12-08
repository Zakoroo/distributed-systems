package node

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/rpc"
	"strconv"
	"time"
)

func (n *Node) Run() error {
	if !n.invariant() {
		return errors.New("node run (invariant violation)")
	}
	if err := ValidateBind(n.SelfRef.Address); err != nil {
		return fmt.Errorf("nod run: %w", err)
	}

	listener, err := net.Listen("tcp", n.SelfRef.Address)
	if err != nil {
		return err
	}
	defer listener.Close()

	handler, err := n.Handler()
	if err != nil {
		return err
	}

	server := &http.Server{Handler: handler, ReadHeaderTimeout: 3 * time.Second}
	return server.Serve(listener)
}

func ValidateBind(address string) error {
	_, port, err := net.SplitHostPort(address)
	number, portErr := strconv.Atoi(port)
	if err != nil || portErr != nil || number < 1 || number > 65535 {
		return fmt.Errorf("expected a TCP address with a port from 1 to 65535, got %q", address)
	}
	return nil
}

func (n *Node) Handler() (http.Handler, error) {
	server := rpc.NewServer()
	if err := server.RegisterName("node-"+n.SelfRef.ID.String(), n); err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.Handle(rpc.DefaultRPCPath, server)
	return mux, nil
}

func (n *Node) Ping(_ *struct{}, _ *struct{}) error {
	return nil
}
