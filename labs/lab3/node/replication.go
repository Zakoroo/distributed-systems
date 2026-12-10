package node

import (
	"errors"
	"fmt"
	"log"
	"maps"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

const (
	fileRepairInterval  = 2 * time.Second
	unassignedFileGrace = 10 * time.Second
	storeFileTimeout    = 3 * fileTransferTimeout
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

type storedFile struct {
	version         FileVersion
	unassignedSince time.Time
	observedOwner   string
}

type FilePlacementRequest struct {
	Name   string
	Holder string
}

type FilePlacementReply struct {
	Version           FileVersion
	OwnsFile          bool
	HolderIsSuccessor bool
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
	*version = n.files[name].version
	return nil
}

// FilePlacement reports whether this node's current view still assigns a copy to the holder.
func (r *NodeRPC) FilePlacement(request FilePlacementRequest, reply *FilePlacementReply) error {
	if err := validateFilename(request.Name); err != nil {
		return err
	}
	n := (*Node)(r)
	id := HashString(request.Name)
	n.mu.RLock()
	defer n.mu.RUnlock()
	if n.storageDir == "" {
		return errors.New("file storage is closed")
	}
	*reply = FilePlacementReply{
		Version:  n.files[request.Name].version,
		OwnsFile: n.ownsIDLocked(id),
		HolderIsSuccessor: slices.ContainsFunc(n.Successors, func(peer NodeRef) bool {
			return peer.Address == request.Holder
		}),
	}
	return nil
}

// ownsIDLocked corroborates a lookup with this node's current predecessor.
// Without a predecessor there is no interval to use as evidence for deletion.
func (n *Node) ownsIDLocked(id *big.Int) bool {
	return id.Cmp(n.SelfRef.ID) == 0 ||
		(n.Predecessor != nil && between(id, n.Predecessor.ID, n.SelfRef.ID, true))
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
	file, exists := n.files[name]
	if !exists {
		return FileReplica{}, fmt.Errorf("file %q is no longer available locally", name)
	}
	data, err := os.ReadFile(filepath.Join(n.storageDir, name))
	if err != nil {
		return FileReplica{}, err
	}
	return FileReplica{Upload: FileUpload{Name: name, Contents: string(data)}, Version: file.version}, nil
}

// RepairFiles repairs current placements and prunes copies after a confirmed handoff.
func (n *Node) RepairFiles() {
	n.mu.RLock()
	files := maps.Clone(n.files)
	n.mu.RUnlock()
	for name, file := range files {
		n.repairFile(name, file.version)
	}
}

func (n *Node) repairFile(name string, version FileVersion) {
	id := HashString(name)
	owner, err := n.Find(id, n.SelfRef)
	if err != nil {
		_ = n.observeFilePlacement(name, id, version, "", false, time.Now())
		return
	}
	if owner.Address == n.SelfRef.Address {
		_ = n.observeFilePlacement(name, id, version, "", false, time.Now())
		if replica, err := n.readReplica(name); err == nil {
			_ = n.replicate(replica, n.successorSnapshot())
		}
		return
	}

	request := FilePlacementRequest{Name: name, Holder: n.SelfRef.Address}
	var placement FilePlacementReply
	err = callRPC(owner.Address, rpcServiceName+".FilePlacement", request, &placement)
	var unassignedOwner string
	if err == nil && placement.OwnsFile && !placement.HolderIsSuccessor {
		unassignedOwner = owner.Address
	}
	ownerHasCopy := err == nil && !version.newerThan(placement.Version)
	if pruneErr := n.observeFilePlacement(name, id, version, unassignedOwner, ownerHasCopy, time.Now()); pruneErr != nil {
		log.Printf("remove unassigned file %q: %v", name, pruneErr)
	}

	if err == nil && !ownerHasCopy {
		if replica, err := n.readReplica(name); err == nil {
			_ = callRPCWithTimeout(owner.Address, rpcServiceName+".StoreReplica", &replica, &struct{}{}, fileTransferTimeout)
		}
	}
}

// observeFilePlacement takes an owner address only for a verified unassigned copy.
func (n *Node) observeFilePlacement(name string, id *big.Int, version FileVersion, owner string, ownerHasCopy bool, now time.Time) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	file, exists := n.files[name]
	if !exists || file.version != version {
		return nil
	}
	if owner == "" || n.ownsIDLocked(id) {
		file.observedOwner = ""
		file.unassignedSince = time.Time{}
		n.files[name] = file
		return nil
	}
	if file.observedOwner != owner {
		file.observedOwner = owner
		file.unassignedSince = now
		n.files[name] = file
		return nil
	}
	if !ownerHasCopy || now.Sub(file.unassignedSince) < unassignedFileGrace {
		return nil
	}

	if err := os.Remove(filepath.Join(n.storageDir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	delete(n.files, name)
	return nil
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
