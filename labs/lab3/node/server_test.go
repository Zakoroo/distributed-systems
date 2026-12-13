package node

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/Zakoroo/distributed-systems/labs/lab3/services/chord"
)

// servePeer uses a real listener and long routing intervals so the test drives
// membership changes explicitly. Stopping waits for idle RPC connections too.
func servePeer(t *testing.T, id string) (*Node, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	n, err := New(Config{
		Address:                  ln.Addr().String(),
		ID:                       id,
		StorageRoot:              t.TempDir(),
		StabilizeInterval:        time.Minute,
		FixFingersInterval:       time.Minute,
		CheckPredecessorInterval: time.Minute,
	})
	if err != nil {
		ln.Close()
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- n.Serve(ctx, ln) }()
	stop := sync.OnceFunc(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(5 * time.Second):
			t.Error("Serve did not stop after cancellation")
		}
		if err := n.Files.Close(); err != nil {
			t.Error(err)
		}
	})
	t.Cleanup(stop)
	return n, stop
}

// The filename hashes beyond both small IDs, so it belongs to the first node
// clockwise after zero. Joining at 10 transfers ownership away from 20.
func TestHandoffAndOwnerFailure(t *testing.T) {
	original, _ := servePeer(t, "20")
	const name = "handoff.txt"
	path := filepath.Join(t.TempDir(), name)
	store := func(contents string, owner *Node) {
		t.Helper()
		if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
		ref, err := original.Files.Store(path)
		if err != nil || ref.Address != owner.Chord.Self().Address {
			t.Fatalf("store returned %v, %v, want %v", ref, err, owner.Chord.Self())
		}
	}
	store("before join", original)

	joined, stop := servePeer(t, "10")
	if err := joined.Chord.Join(original.Chord.Self().Address); err != nil {
		t.Fatal(err)
	}
	joined.Chord.Stabilize()
	original.Chord.Stabilize()
	if peers := chord.ScanRing(t.Context(), original.Chord.Self().Address, nil); len(peers) != 2 {
		t.Fatalf("observer found %v, want both nodes", peers)
	}

	// Before handoff, the new owner's successor still holds the original copy.
	owner, data, err := original.Files.Lookup(name)
	if err != nil || owner.Address != joined.Chord.Self().Address || data != "before join" {
		t.Fatalf("lookup during handoff = %v, %q, %v", owner, data, err)
	}
	original.Files.RepairFiles()
	var contents string
	if err := joined.Files.FetchFile(name, &contents); err != nil || contents != "before join" {
		t.Fatalf("handoff to new owner = %q, %v", contents, err)
	}

	// A remote primary upload must have reached its replica before it returns.
	store("after join", joined)
	stop()
	original.Chord.CheckPredecessor()
	original.Chord.Stabilize()
	owner, data, err = original.Files.Lookup(name)
	if err != nil || owner.Address != original.Chord.Self().Address || data != "after join" {
		t.Fatalf("lookup after owner loss = %v, %q, %v", owner, data, err)
	}
}
