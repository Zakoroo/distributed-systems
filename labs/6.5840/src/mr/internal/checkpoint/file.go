// Package checkpoint stores checksummed JSON snapshots.
package checkpoint

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/ioutil"
	"os"
	"path/filepath"
)

type snapshot struct {
	SHA256 string
	State  json.RawMessage
}

// Load verifies the saved JSON bytes before decoding state into dst.
func Load(path string, dst interface{}) error {
	data, err := ioutil.ReadFile(path)
	if err != nil {
		return err
	}
	var file snapshot
	if err := json.Unmarshal(data, &file); err != nil {
		return fmt.Errorf("decode checkpoint: %w", err)
	}
	if len(file.State) == 0 || file.SHA256 != checksum(file.State) {
		return fmt.Errorf("checkpoint checksum mismatch: %s", path)
	}
	if err := json.Unmarshal(file.State, dst); err != nil {
		return fmt.Errorf("decode checkpoint state: %w", err)
	}
	return nil
}

// Save atomically replaces path with a single file containing state and its checksum.
func Save(path string, state interface{}) error {
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	file, err := ioutil.TempFile(filepath.Dir(path), ".checkpoint-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())

	saved := snapshot{SHA256: checksum(data), State: data}
	if err = json.NewEncoder(file).Encode(saved); err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

func checksum(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
