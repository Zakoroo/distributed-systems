package files

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"math/big"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/Zakoroo/distributed-systems/labs/lab3/services/chord"
	"github.com/Zakoroo/distributed-systems/labs/lab3/transport"
)

const unassignedFileGrace = 10 * time.Second

// FileVersion orders copies of the same filename. The writer breaks timestamp ties.
type FileVersion struct {
	Stamp  int64
	Writer string
}

// newerThan breaks timestamp ties consistently across all peers.
func (v FileVersion) newerThan(other FileVersion) bool {
	return v.Stamp > other.Stamp || (v.Stamp == other.Stamp && v.Writer > other.Writer)
}

// storedFile tracks the version and the owner observed throughout a cleanup grace period.
type storedFile struct {
	version         FileVersion
	unassignedSince time.Time
	observedOwner   string
}

// replicate sends to each distinct successor in parallel, with one result slot per peer.
func (s *Service) replicate(replica FileReplica, peers []chord.NodeRef) error {
	seen := map[string]bool{s.chord.Self().Address: true}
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

// sendReplica skips the transfer when the peer already has this version or a newer one.
func sendReplica(address string, replica *FileReplica) error {
	var remote FileVersion
	if err := transport.Call(address, "Files.FileVersion", replica.Upload.Name, &remote); err != nil {
		return err
	}
	if !replica.Version.newerThan(remote) {
		return nil
	}
	return transport.CallContext(context.Background(), address, "Files.StoreReplica", replica, &struct{}{}, fileTransferTimeout)
}

// readReplica reads the contents and version under the same lock.
func (s *Service) readReplica(name string) (FileReplica, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	file, exists := s.files[name]
	if !exists {
		return FileReplica{}, fmt.Errorf("file %q is no longer available locally", name)
	}
	data, err := os.ReadFile(filepath.Join(s.storageDir, name))
	if err != nil {
		return FileReplica{}, err
	}
	return FileReplica{Upload: FileUpload{Name: name, Contents: string(data)}, Version: file.version}, nil
}

// RepairFiles repairs current placements and prunes copies after a confirmed handoff.
func (s *Service) RepairFiles() {
	s.mu.RLock()
	// Release the file lock before lookups. Cleanup rechecks each version later.
	files := maps.Clone(s.files)
	s.mu.RUnlock()
	for name, file := range files {
		s.repairFile(name, file.version)
	}
}

// repairFile checks the current placement, offering the owner a missing or older copy.
func (s *Service) repairFile(name string, version FileVersion) {
	id := chord.HashString(name)
	owner, err := s.chord.Find(id)
	// An uncertain or local assignment always cancels pending cleanup.
	if err != nil || owner.Address == s.chord.Self().Address {
		_ = s.observeFilePlacement(name, id, version, "", false, time.Now())
		if err != nil {
			return
		}
		if replica, err := s.readReplica(name); err == nil {
			_ = s.replicate(replica, s.chord.Successors())
		}
		return
	}

	request := FilePlacementRequest{Name: name, Holder: s.chord.Self().Address}
	var placement FilePlacementReply
	err = transport.Call(owner.Address, "Files.FilePlacement", request, &placement)
	// Only the owner can confirm that this holder is outside its successor list.
	var unassignedOwner string
	if err == nil && placement.OwnsFile && !placement.HolderIsSuccessor {
		unassignedOwner = owner.Address
	}
	ownerHasCopy := err == nil && !version.newerThan(placement.Version)
	if pruneErr := s.observeFilePlacement(name, id, version, unassignedOwner, ownerHasCopy, time.Now()); pruneErr != nil {
		log.Printf("remove unassigned file %q: %v", name, pruneErr)
	}

	if err == nil && !ownerHasCopy {
		if replica, err := s.readReplica(name); err == nil {
			_ = transport.CallContext(context.Background(), owner.Address, "Files.StoreReplica", &replica, &struct{}{}, fileTransferTimeout)
		}
	}
}

// observeFilePlacement takes an owner address only for a verified unassigned copy.
func (s *Service) observeFilePlacement(name string, id *big.Int, version FileVersion, owner string, ownerHasCopy bool, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	file, exists := s.files[name]
	// An upload that beat the remote reply must keep its own placement history.
	if !exists || file.version != version {
		return nil
	}
	// A notification may have changed ownership during the remote check.
	// Keep the local interval stable from this last check through removal.
	return s.chord.WithPlacement(id, func(view chord.Placement) error {
		if owner == "" || view.Owns {
			file.observedOwner = ""
			file.unassignedSince = time.Time{}
			s.files[name] = file
			return nil
		}
		// A different owner starts a new grace period, even for the same version.
		if file.observedOwner != owner {
			file.observedOwner = owner
			file.unassignedSince = now
			s.files[name] = file
			return nil
		}
		if !ownerHasCopy || now.Sub(file.unassignedSince) < unassignedFileGrace {
			return nil
		}

		if err := os.Remove(filepath.Join(s.storageDir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		delete(s.files, name)
		return nil
	})
}
