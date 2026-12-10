package node

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

const (
	fileRepairInterval = 2 * time.Second
	storeFileTimeout   = 3 * fileTransferTimeout
)

// FileVersion orders copies of the same filename. The writer breaks timestamp ties.
type FileVersion struct {
	Stamp  int64
	Writer string
}

func (v FileVersion) newerThan(other FileVersion) bool {
	return v.Stamp > other.Stamp || (v.Stamp == other.Stamp && v.Writer > other.Writer)
}

type FileReplica struct {
	Upload  FileUpload
	Version FileVersion
}

func (r *NodeRPC) StoreReplica(replica *FileReplica, _ *struct{}) error {
	if replica.Version.Stamp <= 0 || replica.Version.Writer == "" {
		return errors.New("invalid file version")
	}
	return (*Node)(r).writeFile(replica, false)
}

func (r *NodeRPC) FileVersion(name string, version *FileVersion) error {
	if err := validateFilename(name); err != nil {
		return err
	}
	n := (*Node)(r)
	n.mu.RLock()
	defer n.mu.RUnlock()
	if n.storageDir == "" {
		return errors.New("file storage is closed")
	}
	*version = n.fileVersions[name]
	return nil
}

func (n *Node) successorSnapshot() []NodeRef {
	n.mu.RLock()
	defer n.mu.RUnlock()
	return slices.Clone(n.Successors)
}

func (n *Node) replicate(replica FileReplica, peers []NodeRef) error {
	seen := map[string]bool{n.SelfRef.Address: true}
	failures := make([]error, len(peers))
	var pending sync.WaitGroup
	for i, peer := range peers {
		address := peer.Address
		if address == "" || seen[address] {
			continue
		}
		seen[address] = true
		pending.Go(func() {
			if err := sendReplica(address, &replica); err != nil {
				failures[i] = fmt.Errorf("replica at %s: %w", address, err)
			}
		})
	}
	pending.Wait()
	return errors.Join(failures...)
}

func sendReplica(address string, replica *FileReplica) error {
	var remote FileVersion
	if err := callRPC(address, rpcServiceName+".FileVersion", replica.Upload.Name, &remote); err != nil {
		return err
	}
	if !replica.Version.newerThan(remote) {
		return nil
	}
	return callRPCWithTimeout(address, rpcServiceName+".StoreReplica", replica, &struct{}{}, fileTransferTimeout)
}

func (n *Node) readReplica(name string) (FileReplica, error) {
	n.mu.RLock()
	defer n.mu.RUnlock()
	version, exists := n.fileVersions[name]
	if !exists {
		return FileReplica{}, fmt.Errorf("file %q is no longer available locally", name)
	}
	data, err := os.ReadFile(filepath.Join(n.storageDir, name))
	if err != nil {
		return FileReplica{}, err
	}
	return FileReplica{Upload: FileUpload{Name: name, Contents: string(data)}, Version: version}, nil
}

// RepairFiles hands a copy to the current owner. Owners also repair their backups.
func (n *Node) RepairFiles() {
	files, err := n.storedFiles()
	if err != nil {
		return
	}
	for _, file := range files {
		name := file.Name()
		owner, err := n.Find(HashString(name), n.SelfRef)
		if err != nil {
			continue
		}
		replica, err := n.readReplica(name)
		if err != nil {
			continue
		}
		if owner.Address == n.SelfRef.Address {
			_ = n.replicate(replica, n.successorSnapshot())
		} else {
			_ = sendReplica(owner.Address, &replica)
		}
	}
}

func (n *Node) fetchFromOwner(owner NodeRef, name string) (string, error) {
	fetch := func(address string, contents *string) error {
		if address == n.SelfRef.Address {
			return (*NodeRPC)(n).FetchFile(name, contents)
		}
		return callRPCWithTimeout(address, rpcServiceName+".FetchFile", name, contents, fileTransferTimeout)
	}

	var contents string
	err := fetch(owner.Address, &contents)
	if err == nil {
		return contents, nil
	}

	var successors []NodeRef
	if owner.Address == n.SelfRef.Address {
		successors = n.successorSnapshot()
	} else if listErr := callRPC(owner.Address, rpcServiceName+".SuccessorList", &struct{}{}, &successors); listErr != nil {
		return "", fmt.Errorf("fetch %q from %s: %w", name, owner.Address, err)
	}

	seen := map[string]bool{owner.Address: true}
	for _, successor := range successors {
		address := successor.Address
		if address == "" || seen[address] {
			continue
		}
		seen[address] = true
		if fetch(address, &contents) == nil {
			return contents, nil
		}
	}
	return "", fmt.Errorf("fetch %q from %s or its successors: %w", name, owner.Address, err)
}
