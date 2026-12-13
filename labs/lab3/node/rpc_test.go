package node

import (
	"context"
	"math/big"
	"net"
	"net/rpc"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Zakoroo/distributed-systems/labs/lab3/services/chord"
	"github.com/Zakoroo/distributed-systems/labs/lab3/services/files"
	"github.com/Zakoroo/distributed-systems/labs/lab3/transport"
)

// SlowRPC blocks until release is closed, to test call timeouts.
type SlowRPC struct{ release chan struct{} }

func (s *SlowRPC) Wait(_ *struct{}, _ *struct{}) error {
	<-s.release
	return nil
}

// testServer serves a node's RPCs and counts accepted connections.
type testServer struct {
	listener net.Listener
	accepted atomic.Int32
	mu       sync.Mutex
	conns    []net.Conn
}

func startTestServer(t *testing.T, address string, slow *SlowRPC) *testServer {
	t.Helper()
	listener, err := net.Listen("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	n, err := New(Config{Address: listener.Addr().String(), ID: "10", StorageRoot: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	server, err := n.rpcServer()
	if err != nil {
		t.Fatal(err)
	}
	if slow != nil {
		if err := server.RegisterName("Slow", slow); err != nil {
			t.Fatal(err)
		}
	}
	s := &testServer{listener: listener}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			s.accepted.Add(1)
			s.mu.Lock()
			s.conns = append(s.conns, conn)
			s.mu.Unlock()
			go server.ServeConn(conn)
		}
	}()
	t.Cleanup(s.stop)
	return s
}

// stop closes the listener and every accepted connection, like a crash.
func (s *testServer) stop() {
	s.listener.Close()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, conn := range s.conns {
		conn.Close()
	}
	s.conns = nil
}

func TestCallsReuseOneConnection(t *testing.T) {
	s := startTestServer(t, "127.0.0.1:0", nil)
	address := s.listener.Addr().String()
	// Warm the shared connection, then overlap Chord and Files calls on it.
	if err := chord.Ping(address); err != nil {
		t.Fatal(err)
	}
	var pending sync.WaitGroup
	for range 10 {
		pending.Go(func() {
			var version files.FileVersion
			if err := transport.Call(address, "Files.FileVersion", "missing.txt", &version); err != nil {
				t.Error(err)
			}
		})
		pending.Go(func() {
			if err := chord.Ping(address); err != nil {
				t.Error(err)
			}
		})
	}
	pending.Wait()
	if got := s.accepted.Load(); got != 1 {
		t.Fatalf("mixed calls opened %d connections, want 1", got)
	}
}

func TestCallReconnectsAfterPeerRestart(t *testing.T) {
	first := startTestServer(t, "127.0.0.1:0", nil)
	address := first.listener.Addr().String()
	if err := chord.Ping(address); err != nil {
		t.Fatal(err)
	}
	first.stop()

	second := startTestServer(t, address, nil)
	if err := chord.Ping(address); err != nil {
		t.Fatalf("ping after restart: %v", err)
	}
	if got := second.accepted.Load(); got != 1 {
		t.Fatalf("restarted server accepted %d connections, want 1", got)
	}
}

func TestCallTimeoutReplacesConnection(t *testing.T) {
	slow := &SlowRPC{release: make(chan struct{})}
	defer close(slow.release)
	s := startTestServer(t, "127.0.0.1:0", slow)
	address := s.listener.Addr().String()

	start := time.Now()
	err := transport.CallContext(context.Background(), address, "Slow.Wait", &struct{}{}, &struct{}{}, 100*time.Millisecond)
	if err == nil || err.Error() != "rpc timeout" {
		t.Fatalf("slow call returned %v, want rpc timeout", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("timeout took %v", elapsed)
	}
	// The stuck connection was closed, so the next call uses a new one.
	if err := chord.Ping(address); err != nil {
		t.Fatal(err)
	}
	if got := s.accepted.Load(); got != 2 {
		t.Fatalf("accepted %d connections, want 2", got)
	}
}

func TestMethodErrorKeepsConnection(t *testing.T) {
	s := startTestServer(t, "127.0.0.1:0", nil)
	address := s.listener.Addr().String()
	var reply chord.FindReply
	err := transport.Call(address, "Chord.FindSuccessor", big.NewInt(-1), &reply)
	if _, ok := err.(rpc.ServerError); !ok {
		t.Fatalf("invalid lookup returned %v, want a server error", err)
	}
	if err := chord.Ping(address); err != nil {
		t.Fatal(err)
	}
	if got := s.accepted.Load(); got != 1 {
		t.Fatalf("accepted %d connections, want 1", got)
	}
}
