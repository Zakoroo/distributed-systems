package node

import (
	"context"
	"net"
	"net/rpc"
	"sync"
	"time"
)

// rpcServer lets net/rpc dispatch each call by service name. Both services can
// handle requests on a single connection, including concurrent requests.
func (n *Node) rpcServer() (*rpc.Server, error) {
	server := rpc.NewServer()
	if err := server.RegisterName("Chord", n.Chord); err != nil {
		return nil, err
	}
	if err := server.RegisterName("Files", n.Files); err != nil {
		return nil, err
	}
	return server, nil
}

// Serve owns the listener and incoming connections until cancellation or a
// listener error. Wait for in-flight work before the caller removes storage.
func (n *Node) Serve(ctx context.Context, listener net.Listener) error {
	defer listener.Close()
	server, err := n.rpcServer()
	if err != nil {
		return err
	}

	ctx, cancel := context.WithCancel(ctx)
	var workers sync.WaitGroup
	defer workers.Wait()
	defer cancel()
	// Unblock Accept even when no peer is currently dialing.
	context.AfterFunc(ctx, func() { listener.Close() })

	// Each job runs serially on its own ticker. A slow repair cannot queue
	// overlapping repair passes or prevent stabilization from running.
	schedule := func(interval time.Duration, run func()) {
		workers.Go(func() {
			ticker := time.NewTicker(interval)
			defer ticker.Stop()
			for {
				select {
				case <-ticker.C:
					run()
				case <-ctx.Done():
					return
				}
			}
		})
	}
	schedule(n.config.StabilizeInterval, n.Chord.Stabilize)
	schedule(n.config.FixFingersInterval, n.Chord.FixFingers)
	schedule(n.config.CheckPredecessorInterval, n.Chord.CheckPredecessor)
	schedule(2*time.Second, n.Files.RepairFiles)

	for {
		conn, err := listener.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		workers.Go(func() {
			// Peers reuse connections indefinitely. Wake idle readers on shutdown
			// and unregister the callback when a peer disconnects first.
			stop := context.AfterFunc(ctx, func() { conn.Close() })
			defer stop()
			server.ServeConn(conn)
		})
	}
}
