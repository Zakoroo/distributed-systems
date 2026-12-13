// Package transport shares outbound RPC connections across services.
package transport

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/rpc"
	"strconv"
	"sync"
	"time"
)

// Call uses the normal peer timeout for short requests.
func Call(address, method string, request, reply any) error {
	return CallContext(context.Background(), address, method, request, reply, 3*time.Second)
}

// clients keeps one open connection per peer address. Opening a new TCP
// connection for every call created about 60 short-lived connections per
// second per EC2 instance. Each closed connection stays in the kernel's
// connection-tracking table for two minutes, which filled the table and made
// the kernel drop new connections.
var clients = clientPool{clients: make(map[string]*rpc.Client)}

// clientPool serializes updates to the address map. Each rpc.Client supports concurrent calls.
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
	// Another goroutine may have connected while we dialed. Release the
	// map lock before closing the redundant connection.
	if existing, ok := p.clients[address]; ok {
		p.mu.Unlock()
		client.Close()
		return existing, true, nil
	}
	p.clients[address] = client
	p.mu.Unlock()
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

// CallContext calls method at address over a shared connection. The
// timeout covers dialing, the call, and one retry.
func CallContext(ctx context.Context, address, method string, request, reply any, timeout time.Duration) error {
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

// ValidateAddress checks the address format and excludes the ephemeral port zero.
func ValidateAddress(address string) error {
	_, port, err := net.SplitHostPort(address)
	number, portErr := strconv.Atoi(port)
	if err != nil || portErr != nil || number < 1 || number > 65535 {
		return fmt.Errorf("expected a TCP address with a port from 1 to 65535, got %q", address)
	}
	return nil
}
