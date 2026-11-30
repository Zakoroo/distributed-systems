package coordinator

import (
	"fmt"
	"io"
	"io/ioutil"
	"net/http"
	"os"
	"strconv"

	"6.5840/mr"
	"6.5840/mr/internal/transport"
)

// serveInput exposes coordinator inputs by task ID.
func (c *Coordinator) serveInput(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "GET required", http.StatusMethodNotAllowed)
		return
	}
	id, err := strconv.Atoi(r.URL.Query().Get("id"))
	c.mu.Lock()
	if err != nil || id < 0 || id >= len(c.state.Inputs) {
		c.mu.Unlock()
		http.NotFound(w, r)
		return
	}
	name := c.state.Inputs[id]
	c.mu.Unlock()
	http.ServeFile(w, r, name)
}

// receiveOutput streams a reduce upload to disk, then checks the assignment
// again before replacing the staged file. Submit publishes the final name.
func (c *Coordinator) receiveOutput(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut {
		http.Error(w, "PUT required", http.StatusMethodNotAllowed)
		return
	}
	id, err := strconv.Atoi(r.URL.Query().Get("id"))
	a := mr.Attempt{
		Kind:   mr.Reduce,
		TaskID: id,
		Token:  r.URL.Query().Get("token"),
		Worker: r.URL.Query().Get("worker"),
	}
	if err != nil || !transport.ValidToken(a.Token) {
		http.Error(w, "invalid upload", http.StatusBadRequest)
		return
	}
	c.mu.Lock()
	eligible := c.state.eligible(a)
	c.mu.Unlock()
	if !eligible {
		http.Error(w, "attempt is no longer eligible", http.StatusConflict)
		return
	}

	file, err := ioutil.TempFile(c.dir, ".receiving-")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer os.Remove(file.Name())
	// Stream without the coordinator lock so scheduling can continue.
	_, err = io.Copy(file, r.Body)
	if err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	// A reassignment or speculative winner may have retired this upload.
	if !c.state.eligible(a) {
		http.Error(w, "attempt is no longer eligible", http.StatusConflict)
		return
	}
	if c.state.Pending != nil && sameAttempt(*c.state.Pending, a) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err := os.Rename(file.Name(), c.stagedUploadPath(a)); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// requireRegularFile verifies that a path refers to a regular file.
func requireRegularFile(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", path)
	}
	return nil
}
