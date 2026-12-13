package files

import (
	"math/big"
	"net"
	"net/rpc"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Zakoroo/distributed-systems/labs/lab3/services/chord"
)

// newTestService isolates disk contents from other tests and running nodes.
func newTestService(t *testing.T) *Service {
	t.Helper()
	ring, err := chord.New("127.0.0.1:4170", "10", 1)
	if err != nil {
		t.Fatal(err)
	}
	service, err := New(ring, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return service
}

func TestFileRPC(t *testing.T) {
	node := newTestService(t)
	t.Cleanup(func() {
		if err := node.Close(); err != nil {
			t.Error(err)
		}
	})
	dir := node.storageDir
	if !strings.HasPrefix(filepath.Base(dir), "node-10-") {
		t.Fatalf("unexpected storage directory %q", dir)
	}
	server := rpc.NewServer()
	if err := server.RegisterName("Files", node); err != nil {
		t.Fatal(err)
	}
	serverConn, clientConn := net.Pipe()
	go server.ServeConn(serverConn)
	client := rpc.NewClient(clientConn)
	defer client.Close()

	store := func(name, contents string) error {
		return client.Call("Files.StoreFile", &FileUpload{Name: name, Contents: contents}, &struct{}{})
	}
	if err := store("example.txt", "hello\n"); err != nil {
		t.Fatal(err)
	}
	if err := store("example.txt", strings.Repeat("x", maxFileSize+1)); err == nil {
		t.Fatal("oversized upload accepted")
	}
	if err := store("../example.txt", "invalid"); err == nil {
		t.Fatal("path accepted as a filename")
	}
	var contents string
	if err := client.Call("Files.FetchFile", "example.txt", &contents); err != nil || contents != "hello\n" {
		t.Fatalf("fetch returned %q, %v", contents, err)
	}
	if err := client.Call("Files.FetchFile", "missing.txt", &contents); err == nil {
		t.Fatal("fetch succeeded for a missing file")
	}
	if data, err := os.ReadFile(filepath.Join(dir, "example.txt")); err != nil || string(data) != "hello\n" {
		t.Fatalf("stored file = %q, %v", data, err)
	}
	if err := node.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("node storage should be removed, stat returned %v", err)
	}

}

func TestRepairCopyCannotOverwriteNewerFile(t *testing.T) {
	n := newTestService(t)
	replica := FileReplica{
		Upload:  FileUpload{Name: "handoff.txt", Contents: "original"},
		Version: FileVersion{Stamp: 1, Writer: "old-owner"},
	}
	if err := n.StoreReplica(&replica, &struct{}{}); err != nil {
		t.Fatal(err)
	}
	if err := n.StoreFile(&FileUpload{Name: replica.Upload.Name, Contents: "replacement"}, &struct{}{}); err != nil {
		t.Fatal(err)
	}
	if err := n.StoreReplica(&replica, &struct{}{}); err != nil {
		t.Fatal(err)
	}
	var contents string
	if err := n.FetchFile(replica.Upload.Name, &contents); err != nil || contents != "replacement" {
		t.Fatalf("fetch after stale repair = %q, %v", contents, err)
	}
}

func TestUnassignedFileGrace(t *testing.T) {
	n := newTestService(t)
	replica := FileReplica{
		Upload:  FileUpload{Name: "handoff.txt", Contents: "original"},
		Version: FileVersion{Stamp: 1, Writer: "original-owner"},
	}
	if err := n.StoreReplica(&replica, &struct{}{}); err != nil {
		t.Fatal(err)
	}
	name := replica.Upload.Name
	id, start := chord.HashString(name), time.Now()
	const owner = "127.0.0.1:4171"
	observe := func(after time.Duration, owner string, ownerHasCopy bool) {
		t.Helper()
		if err := n.observeFilePlacement(name, id, replica.Version, owner, ownerHasCopy, start.Add(after)); err != nil {
			t.Fatal(err)
		}
	}
	observe(0, owner, true)
	observe(9*time.Second, "", true) // Assigned again, so the first grace period ends.
	observe(10*time.Second, owner, true)
	observe(19*time.Second, owner, true)
	observe(21*time.Second, owner, false) // Elapsed grace is insufficient without a good copy.
	path := filepath.Join(n.storageDir, name)
	if data, err := os.ReadFile(path); err != nil || string(data) != "original" {
		t.Fatalf("file removed too soon: %q, %v", data, err)
	}
	observe(22*time.Second, owner, true)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("file was not removed: %v", err)
	}
	if _, exists := n.files[name]; exists {
		t.Fatal("removed file still has local metadata")
	}
}

func TestPlacementObservationDoesNotRemoveUpdatedFile(t *testing.T) {
	n := newTestService(t)
	upload := FileUpload{Name: "handoff.txt", Contents: "original"}
	if err := n.StoreFile(&upload, &struct{}{}); err != nil {
		t.Fatal(err)
	}
	version := n.files[upload.Name].version
	id, start := chord.HashString(upload.Name), time.Now()
	const owner = "127.0.0.1:4171"
	if err := n.observeFilePlacement(upload.Name, id, version, owner, true, start); err != nil {
		t.Fatal(err)
	}
	upload.Contents = "replacement"
	if err := n.StoreFile(&upload, &struct{}{}); err != nil {
		t.Fatal(err)
	}
	if err := n.observeFilePlacement(upload.Name, id, version, owner, true, start.Add(unassignedFileGrace)); err != nil {
		t.Fatal(err)
	}
	var contents string
	if err := n.FetchFile(upload.Name, &contents); err != nil || contents != "replacement" {
		t.Fatalf("fetch after stale placement check = %q, %v", contents, err)
	}
}

// A lookup can finish before a notification changes the local ownership interval.
// The final cleanup decision must check the current interval as well as the version.
func TestCleanupRechecksLocalOwnership(t *testing.T) {
	n := newTestService(t)
	name := "handoff.txt"
	id := chord.HashString(name)
	upload := FileUpload{Name: name, Contents: "keep me"}
	if err := n.StoreFile(&upload, &struct{}{}); err != nil {
		t.Fatal(err)
	}
	version := n.files[name].version
	start := time.Now()
	const owner = "127.0.0.1:4171"
	if err := n.observeFilePlacement(name, id, version, owner, true, start); err != nil {
		t.Fatal(err)
	}

	// The interval (id-1, 10] wraps through zero and now contains the file.
	pred := chord.NodeRef{Address: "127.0.0.1:4172", ID: new(big.Int).Sub(id, big.NewInt(1))}
	if err := n.chord.Notify(&pred, &struct{}{}); err != nil {
		t.Fatal(err)
	}
	if err := n.observeFilePlacement(name, id, version, owner, true, start.Add(unassignedFileGrace)); err != nil {
		t.Fatal(err)
	}
	if file, ok := n.files[name]; !ok || !file.unassignedSince.IsZero() {
		t.Fatalf("local ownership should cancel cleanup, got %+v", file)
	}
	var contents string
	if err := n.FetchFile(name, &contents); err != nil || contents != upload.Contents {
		t.Fatalf("fetch after ownership change = %q, %v", contents, err)
	}
}

// Exercise both lock acquisition paths while Chord replaces its routing tables.
// Each new primary write must retain a complete version throughout repair.
func TestConcurrentRoutingAndFileRepair(t *testing.T) {
	service := newTestService(t)
	upload := FileUpload{Name: "current.txt", Contents: "complete"}
	if err := service.StoreFile(&upload, &struct{}{}); err != nil {
		t.Fatal(err)
	}
	var workers sync.WaitGroup
	workers.Go(func() {
		for range 30 {
			service.chord.Stabilize()
			service.chord.FixFingers()
		}
	})
	workers.Go(func() {
		for range 30 {
			if err := service.StoreFile(&upload, &struct{}{}); err != nil {
				t.Error(err)
				return
			}
		}
	})
	workers.Go(func() {
		request := FilePlacementRequest{Name: upload.Name, Holder: service.chord.Self().Address}
		for range 30 {
			service.RepairFiles()
			var reply FilePlacementReply
			if err := service.FilePlacement(request, &reply); err != nil || !reply.HolderIsSuccessor || reply.Version.Stamp == 0 {
				t.Errorf("placement = %+v, %v", reply, err)
				return
			}
		}
	})
	workers.Wait()
	if _, contents, err := service.Lookup(upload.Name); err != nil || contents != upload.Contents {
		t.Fatalf("lookup = %q, %v", contents, err)
	}
}
