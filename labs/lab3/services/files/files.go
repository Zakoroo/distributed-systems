// Package files stores versioned files and repairs their placement as the ring changes.
package files

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Zakoroo/distributed-systems/labs/lab3/services/chord"
	"github.com/Zakoroo/distributed-systems/labs/lab3/transport"
)

const (
	maxFileSize         = 1 << 20 // 1 MiB
	fileTransferTimeout = 10 * time.Second
	storeFileTimeout    = 3 * fileTransferTimeout // allow time for the owner's replica calls
)

// Service owns the directory, file versions and handoff timers. mu protects
// both disk and metadata so readers always see the bytes for the same version.
// When both services must be locked, take mu first, then Chord's read lock.
type Service struct {
	chord      *chord.Service
	mu         sync.RWMutex
	storageDir string
	files      map[string]storedFile
}

// New gives this run a private directory even if another node shares the root.
func New(ring *chord.Service, root string) (*Service, error) {
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp(root, "node-"+ring.Self().ID.String()+"-")
	if err != nil {
		return nil, err
	}
	return &Service{chord: ring, storageDir: dir, files: make(map[string]storedFile)}, nil
}

// Close removes the node's temporary files.
func (s *Service) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.storageDir == "" {
		return nil
	}
	if err := os.RemoveAll(s.storageDir); err != nil {
		return err
	}
	s.storageDir = ""
	s.files = nil
	return nil
}

// List reads the local directory for PrintState.
func (s *Service) List() ([]os.DirEntry, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.storageDir == "" {
		return nil, nil
	}
	return os.ReadDir(s.storageDir)
}

// validateFilename restricts storage keys to one path component.
func validateFilename(name string) error {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\\x00") {
		return fmt.Errorf("invalid filename %q", name)
	}
	return nil
}

// writeFile publishes a primary upload or a strictly newer replica by atomic rename.
func (s *Service) writeFile(replica *FileReplica, primary bool) error {
	upload := replica.Upload
	if err := validateFilename(upload.Name); err != nil {
		return err
	}
	if len(upload.Contents) > maxFileSize {
		return fmt.Errorf("file exceeds %d bytes", maxFileSize)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.storageDir == "" {
		return errors.New("file storage is closed")
	}

	current := s.files[upload.Name].version
	// A primary write advances the version even if the local clock moved backwards.
	if primary {
		replica.Version = FileVersion{
			Stamp:  max(time.Now().UnixNano(), current.Stamp+1),
			Writer: s.chord.Self().Address,
		}
	} else if !replica.Version.newerThan(current) {
		return nil
	}

	file, err := os.CreateTemp(s.storageDir, ".upload-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.WriteString(upload.Contents)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	if err := os.Rename(file.Name(), filepath.Join(s.storageDir, upload.Name)); err != nil {
		return err
	}
	s.files[upload.Name] = storedFile{version: replica.Version}
	return nil
}

// Store reads a bounded local file and sends the basename and contents to its owner.
func (s *Service) Store(path string) (chord.NodeRef, error) {
	name := filepath.Base(path)
	if err := validateFilename(name); err != nil {
		return chord.NodeRef{}, err
	}
	file, err := os.Open(path)
	if err != nil {
		return chord.NodeRef{}, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return chord.NodeRef{}, err
	}
	if !info.Mode().IsRegular() {
		return chord.NodeRef{}, fmt.Errorf("%q is not a regular file", path)
	}
	data, err := io.ReadAll(io.LimitReader(file, maxFileSize+1))
	if err != nil {
		return chord.NodeRef{}, err
	}
	if len(data) > maxFileSize {
		return chord.NodeRef{}, fmt.Errorf("file exceeds %d bytes", maxFileSize)
	}
	owner, err := s.chord.Find(chord.HashString(name))
	if err != nil {
		return chord.NodeRef{}, err
	}
	upload := &FileUpload{Name: name, Contents: string(data)}
	if owner.Address == s.chord.Self().Address {
		err = s.StoreFile(upload, &struct{}{})
	} else {
		err = transport.CallContext(context.Background(), owner.Address, "Files.StoreFile", upload, &struct{}{}, storeFileTimeout)
	}
	if err != nil {
		return chord.NodeRef{}, fmt.Errorf("store %q at %s: %w", name, owner.Address, err)
	}
	return owner, nil
}

// Lookup resolves the basename and tries the owner's replicas if fetching fails.
func (s *Service) Lookup(name string) (chord.NodeRef, string, error) {
	if err := validateFilename(name); err != nil {
		return chord.NodeRef{}, "", err
	}
	owner, err := s.chord.Find(chord.HashString(name))
	if err != nil {
		return chord.NodeRef{}, "", err
	}
	contents, err := s.fetchFromOwner(owner, name)
	return owner, contents, err
}

// fetchFromOwner tries each address once, including a possible local replica.
func (s *Service) fetchFromOwner(owner chord.NodeRef, name string) (string, error) {
	fetch := func(address string, contents *string) error {
		if address == s.chord.Self().Address {
			return s.FetchFile(name, contents)
		}
		return transport.CallContext(context.Background(), address, "Files.FetchFile", name, contents, fileTransferTimeout)
	}

	var contents string
	err := fetch(owner.Address, &contents)
	if err == nil {
		return contents, nil
	}

	successors, listErr := s.chord.SuccessorsOf(owner.Address)
	if listErr != nil {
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
