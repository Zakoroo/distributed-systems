package mr

import (
	"io"
	"io/ioutil"
	"net/http"
	"os"
	"strconv"
)

// serveInput exposes coordinator inputs by task ID.
func (c *distributedCoordinator) serveInput(w http.ResponseWriter, r *http.Request) {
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
func (c *distributedCoordinator) receiveOutput(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut {
		http.Error(w, "PUT required", http.StatusMethodNotAllowed)
		return
	}
	id, err := strconv.Atoi(r.URL.Query().Get("id"))
	a := Attempt{Kind: Reduce, Task: id, Token: r.URL.Query().Get("token"), Worker: r.URL.Query().Get("worker")}
	if err != nil || !validToken(a.Token) {
		http.Error(w, "invalid upload", http.StatusBadRequest)
		return
	}
	c.mu.Lock()
	current := c.state.current(a)
	c.mu.Unlock()
	if !current {
		http.Error(w, "attempt is no longer current", http.StatusConflict)
		return
	}

	file, err := ioutil.TempFile(c.dir, ".receiving-")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer os.Remove(file.Name())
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
	if !c.state.current(a) {
		http.Error(w, "attempt is no longer current", http.StatusConflict)
		return
	}
	if c.state.Pending != nil && sameAttempt(*c.state.Pending, a) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err := os.Rename(file.Name(), c.upload(a)); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
