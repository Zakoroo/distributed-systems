package node

import (
	"errors"
	"fmt"
	"net"
	"net/rpc"
	"strconv"
	"time"
)

func (n *Node) Run() error {
	if !n.invariant() {
		return errors.New("node run (invariant violation)")
	}
	if err := ValidateBind(n.SelfRef.Address); err != nil {
		return fmt.Errorf("node run: %w", err)
	}

	listener, err := net.Listen("tcp", n.SelfRef.Address)
	if err != nil {
		return err
	}
	defer listener.Close()

	server := rpc.NewServer()
	if err := server.RegisterName(rpcServiceName, (*NodeRPC)(n)); err != nil {
		return err
	}

	done := make(chan struct{})
	defer close(done)
	go runPeriodically(done, n.stabilizeInterval, n.Stabilize)
	go runPeriodically(done, n.fixFingersInterval, n.FixFingers)
	go runPeriodically(done, n.checkPredecessorInterval, n.CheckPredecessor)
	go runPeriodically(done, fileRepairInterval, n.RepairFiles)
	server.Accept(listener)
	return nil
}

func runPeriodically(done <-chan struct{}, interval time.Duration, run func()) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			run()
		case <-done:
			return
		}
	}
}

func ValidateBind(address string) error {
	_, port, err := net.SplitHostPort(address)
	number, portErr := strconv.Atoi(port)
	if err != nil || portErr != nil || number < 1 || number > 65535 {
		return fmt.Errorf("expected a TCP address with a port from 1 to 65535, got %q", address)
	}
	return nil
}
