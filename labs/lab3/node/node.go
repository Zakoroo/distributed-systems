// Package node assembles a Chord ring member and its file store.
package node

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/Zakoroo/distributed-systems/labs/lab3/services/chord"
	"github.com/Zakoroo/distributed-systems/labs/lab3/services/files"
)

// Config describes one node. Zero intervals and successor count use defaults.
// An empty StorageRoot puts temporary files beside the executable.
type Config struct {
	Address                  string
	ID                       string
	Successors               int
	StorageRoot              string
	StabilizeInterval        time.Duration
	FixFingersInterval       time.Duration
	CheckPredecessorInterval time.Duration
}

// Node wires the two services together once. Each service protects its own data.
type Node struct {
	Chord  *chord.Service
	Files  *files.Service
	config Config
}

// New prepares a singleton node. The caller must close Files after serving stops.
func New(cfg Config) (*Node, error) {
	if cfg.Successors == 0 {
		cfg.Successors = 1
	}
	if cfg.StabilizeInterval == 0 {
		cfg.StabilizeInterval = time.Second
	}
	if cfg.FixFingersInterval == 0 {
		cfg.FixFingersInterval = 300 * time.Millisecond
	}
	if cfg.CheckPredecessorInterval == 0 {
		cfg.CheckPredecessorInterval = time.Second
	}
	if cfg.StabilizeInterval < 0 || cfg.FixFingersInterval < 0 || cfg.CheckPredecessorInterval < 0 {
		return nil, errors.New("maintenance intervals cannot be negative")
	}

	ring, err := chord.New(cfg.Address, cfg.ID, cfg.Successors)
	if err != nil {
		return nil, err
	}
	if cfg.StorageRoot == "" {
		executable, err := os.Executable()
		if err != nil {
			return nil, err
		}
		cfg.StorageRoot = filepath.Join(filepath.Dir(executable), ".node-tmp")
	}
	store, err := files.New(ring, cfg.StorageRoot)
	if err != nil {
		return nil, fmt.Errorf("open node storage: %w", err)
	}
	return &Node{Chord: ring, Files: store, config: cfg}, nil
}
