package node

import (
	"net"
	"net/rpc"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFileRPC(t *testing.T) {
	builder, err := New("127.0.0.1:4170", "10")
	if err != nil {
		t.Fatal(err)
	}
	node := builder.Build()
	if err := node.openStorage(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := node.CloseStorage(); err != nil {
			t.Error(err)
		}
	})
	dir := node.storageDir
	if !strings.HasPrefix(filepath.Base(dir), "node-10-") {
		t.Fatalf("unexpected storage directory %q", dir)
	}
	server := rpc.NewServer()
	if err := server.RegisterName(rpcServiceName, (*NodeRPC)(node)); err != nil {
		t.Fatal(err)
	}
	serverConn, clientConn := net.Pipe()
	go server.ServeConn(serverConn)
	client := rpc.NewClient(clientConn)
	defer client.Close()

	store := func(name, contents string) error {
		return client.Call(rpcServiceName+".StoreFile", &FileUpload{Name: name, Contents: contents}, &struct{}{})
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
	if err := client.Call(rpcServiceName+".FetchFile", "example.txt", &contents); err != nil || contents != "hello\n" {
		t.Fatalf("fetch returned %q, %v", contents, err)
	}
	if err := client.Call(rpcServiceName+".FetchFile", "missing.txt", &contents); err == nil {
		t.Fatal("fetch succeeded for a missing file")
	}
	if data, err := os.ReadFile(filepath.Join(dir, "example.txt")); err != nil || string(data) != "hello\n" {
		t.Fatalf("stored file = %q, %v", data, err)
	}
	if err := node.CloseStorage(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("node storage should be removed, stat returned %v", err)
	}

}

func TestRepairCopyCannotOverwriteNewerFile(t *testing.T) {
	builder, err := New("127.0.0.1:4170", "10")
	if err != nil {
		t.Fatal(err)
	}
	n := builder.Build()
	if err := n.openStorage(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	rpc := (*NodeRPC)(n)
	replica := FileReplica{
		Upload:  FileUpload{Name: "handoff.txt", Contents: "original"},
		Version: FileVersion{Stamp: 1, Writer: "old-owner"},
	}
	if err := rpc.StoreReplica(&replica, &struct{}{}); err != nil {
		t.Fatal(err)
	}
	if err := rpc.StoreFile(&FileUpload{Name: replica.Upload.Name, Contents: "replacement"}, &struct{}{}); err != nil {
		t.Fatal(err)
	}
	if err := rpc.StoreReplica(&replica, &struct{}{}); err != nil {
		t.Fatal(err)
	}
	var contents string
	if err := rpc.FetchFile(replica.Upload.Name, &contents); err != nil || contents != "replacement" {
		t.Fatalf("fetch after stale repair = %q, %v", contents, err)
	}
}

func TestUnassignedFileGrace(t *testing.T) {
	builder, err := New("127.0.0.1:4170", "10")
	if err != nil {
		t.Fatal(err)
	}
	n := builder.Build()
	if err := n.openStorage(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	replica := FileReplica{
		Upload:  FileUpload{Name: "handoff.txt", Contents: "original"},
		Version: FileVersion{Stamp: 1, Writer: "original-owner"},
	}
	if err := (*NodeRPC)(n).StoreReplica(&replica, &struct{}{}); err != nil {
		t.Fatal(err)
	}
	name := replica.Upload.Name
	id, start := HashString(name), time.Now()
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
	builder, err := New("127.0.0.1:4170", "10")
	if err != nil {
		t.Fatal(err)
	}
	n := builder.Build()
	if err := n.openStorage(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	rpc := (*NodeRPC)(n)
	upload := FileUpload{Name: "handoff.txt", Contents: "original"}
	if err := rpc.StoreFile(&upload, &struct{}{}); err != nil {
		t.Fatal(err)
	}
	version := n.files[upload.Name].version
	id, start := HashString(upload.Name), time.Now()
	const owner = "127.0.0.1:4171"
	if err := n.observeFilePlacement(upload.Name, id, version, owner, true, start); err != nil {
		t.Fatal(err)
	}
	upload.Contents = "replacement"
	if err := rpc.StoreFile(&upload, &struct{}{}); err != nil {
		t.Fatal(err)
	}
	if err := n.observeFilePlacement(upload.Name, id, version, owner, true, start.Add(unassignedFileGrace)); err != nil {
		t.Fatal(err)
	}
	var contents string
	if err := rpc.FetchFile(upload.Name, &contents); err != nil || contents != "replacement" {
		t.Fatalf("fetch after stale placement check = %q, %v", contents, err)
	}
}
