package node

import (
	"net"
	"net/rpc"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
