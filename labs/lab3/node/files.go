package node

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

const (
	maxFileSize         = 1 << 20 // 1 MiB
	fileTransferTimeout = 10 * time.Second
)

type FileUpload struct {
	Name     string
	Contents string
}

// OpenStorage creates the directory used for uploads during this run.
func (n *Node) OpenStorage() error {
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	return n.openStorage(filepath.Join(filepath.Dir(executable), ".node-tmp"))
}

func (n *Node) openStorage(root string) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.storageDir != "" {
		return nil
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(root, "node-"+n.SelfRef.ID.String()+"-")
	if err != nil {
		return err
	}
	n.storageDir = dir
	n.files = make(map[string]storedFile)
	return nil
}

// CloseStorage removes the node's temporary files.
func (n *Node) CloseStorage() error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.storageDir == "" {
		return nil
	}
	if err := os.RemoveAll(n.storageDir); err != nil {
		return err
	}
	n.storageDir = ""
	n.files = nil
	return nil
}

func (n *Node) storedFiles() ([]os.DirEntry, error) {
	n.mu.RLock()
	defer n.mu.RUnlock()
	if n.storageDir == "" {
		return nil, nil
	}
	return os.ReadDir(n.storageDir)
}

func validateFilename(name string) error {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\\x00") {
		return fmt.Errorf("invalid filename %q", name)
	}
	return nil
}

func (r *NodeRPC) StoreFile(upload *FileUpload, _ *struct{}) error {
	n := (*Node)(r)
	replica := FileReplica{Upload: *upload}
	if err := n.writeFile(&replica, true); err != nil {
		return err
	}
	if err := n.replicate(replica, n.successorSnapshot()); err != nil {
		return fmt.Errorf("stored primary copy, but replication was incomplete: %w", err)
	}
	return nil
}

func (n *Node) writeFile(replica *FileReplica, primary bool) error {
	upload := replica.Upload
	if err := validateFilename(upload.Name); err != nil {
		return err
	}
	if len(upload.Contents) > maxFileSize {
		return fmt.Errorf("file exceeds %d bytes", maxFileSize)
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.storageDir == "" {
		return errors.New("file storage is closed")
	}

	current := n.files[upload.Name].version
	if primary {
		replica.Version = FileVersion{
			Stamp:  max(time.Now().UnixNano(), current.Stamp+1),
			Writer: n.SelfRef.Address,
		}
	} else if !replica.Version.newerThan(current) {
		return nil
	}

	file, err := os.CreateTemp(n.storageDir, ".upload-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.WriteString(upload.Contents)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	if err := os.Rename(file.Name(), filepath.Join(n.storageDir, upload.Name)); err != nil {
		return err
	}
	n.files[upload.Name] = storedFile{version: replica.Version}
	return nil
}

func (r *NodeRPC) FetchFile(name string, contents *string) error {
	if err := validateFilename(name); err != nil {
		return err
	}
	n := (*Node)(r)
	n.mu.RLock()
	defer n.mu.RUnlock()
	if n.storageDir == "" {
		return errors.New("file storage is closed")
	}
	data, err := os.ReadFile(filepath.Join(n.storageDir, name))
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("file %q not found", name)
	}
	if err != nil {
		return err
	}
	*contents = string(data)
	return nil
}

func (n *Node) storeFile(cmd *cobra.Command, args []string) error {
	path := args[0]
	name := filepath.Base(path)
	if err := validateFilename(name); err != nil {
		return err
	}
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%q is not a regular file", path)
	}
	data, err := io.ReadAll(io.LimitReader(file, maxFileSize+1))
	if err != nil {
		return err
	}
	if len(data) > maxFileSize {
		return fmt.Errorf("file exceeds %d bytes", maxFileSize)
	}
	owner, err := n.Find(HashString(name), n.SelfRef)
	if err != nil {
		return err
	}
	upload := &FileUpload{Name: name, Contents: string(data)}
	if owner.Address == n.SelfRef.Address {
		err = (*NodeRPC)(n).StoreFile(upload, &struct{}{})
	} else {
		err = callRPCWithTimeout(owner.Address, rpcServiceName+".StoreFile", upload, &struct{}{}, storeFileTimeout)
	}
	if err != nil {
		return fmt.Errorf("store %q at %s: %w", name, owner.Address, err)
	}
	cmd.Printf("Stored %q at %s\n", name, owner.Address)
	return nil
}

func (n *Node) lookupFile(cmd *cobra.Command, args []string) error {
	name := args[0]
	if err := validateFilename(name); err != nil {
		return err
	}
	owner, err := n.Find(HashString(name), n.SelfRef)
	if err != nil {
		return err
	}
	contents, err := n.fetchFromOwner(owner, name)
	if err != nil {
		return err
	}
	cmd.Printf("Node ID: %s\nAddress: %s\n", owner.ID, owner.Address)
	cmd.Print(contents)
	if contents != "" && !strings.HasSuffix(contents, "\n") {
		cmd.Println()
	}
	return nil
}
