package files

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/Zakoroo/distributed-systems/labs/lab3/services/chord"
)

// FileUpload carries the basename and contents of a primary write.
type FileUpload struct {
	Name     string
	Contents string
}

// FileReplica preserves the original version during replication and handoff.
type FileReplica struct {
	Upload  FileUpload
	Version FileVersion
}

// FilePlacementRequest asks whether a holder should keep its copy.
type FilePlacementRequest struct {
	Name   string
	Holder string
}

// FilePlacementReply combines the local version with the current ring assignment.
type FilePlacementReply struct {
	Version           FileVersion
	OwnsFile          bool
	HolderIsSuccessor bool
}

// StoreFile commits the primary before contacting successors without the file lock.
func (s *Service) StoreFile(upload *FileUpload, _ *struct{}) error {
	replica := FileReplica{Upload: *upload}
	if err := s.writeFile(&replica, true); err != nil {
		return err
	}
	if err := s.replicate(replica, s.chord.Successors()); err != nil {
		return fmt.Errorf("stored primary copy, but replication was incomplete: %w", err)
	}
	return nil
}

// FetchFile reads one local copy, whether primary or replica.
func (s *Service) FetchFile(name string, contents *string) error {
	if err := validateFilename(name); err != nil {
		return err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.storageDir == "" {
		return errors.New("file storage is closed")
	}
	data, err := os.ReadFile(filepath.Join(s.storageDir, name))
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("file %q not found", name)
	}
	if err != nil {
		return err
	}
	*contents = string(data)
	return nil
}

// StoreReplica accepts a versioned copy without triggering further replication.
func (s *Service) StoreReplica(replica *FileReplica, _ *struct{}) error {
	if replica.Version.Stamp <= 0 || replica.Version.Writer == "" {
		return errors.New("invalid file version")
	}
	return s.writeFile(replica, false)
}

// FileVersion reports the zero version when a peer needs the whole file.
func (s *Service) FileVersion(name string, version *FileVersion) error {
	if err := validateFilename(name); err != nil {
		return err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.storageDir == "" {
		return errors.New("file storage is closed")
	}
	*version = s.files[name].version
	return nil
}

// FilePlacement reports whether this node's current view still assigns a copy to the holder.
func (s *Service) FilePlacement(request FilePlacementRequest, reply *FilePlacementReply) error {
	if err := validateFilename(request.Name); err != nil {
		return err
	}
	id := chord.HashString(request.Name)
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.storageDir == "" {
		return errors.New("file storage is closed")
	}
	// Keep the version stable while Chord reads the interval and successors together.
	return s.chord.WithPlacement(id, func(view chord.Placement) error {
		*reply = FilePlacementReply{
			Version:  s.files[request.Name].version,
			OwnsFile: view.Owns,
			HolderIsSuccessor: slices.ContainsFunc(view.Successors, func(peer chord.NodeRef) bool {
				return peer.Address == request.Holder
			}),
		}
		return nil
	})
}
