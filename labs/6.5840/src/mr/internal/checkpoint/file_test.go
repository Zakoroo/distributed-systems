package checkpoint

import (
	"bytes"
	"io/ioutil"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadRejectsChangedState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "checkpoint.json")
	state := struct{ Status string }{Status: "ready"}
	if err := Save(path, state); err != nil {
		t.Fatal(err)
	}
	var loaded struct{ Status string }
	if err := Load(path, &loaded); err != nil || loaded.Status != state.Status {
		t.Fatalf("round trip got %+v, err=%v", loaded, err)
	}
	data, err := ioutil.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	changed := bytes.Replace(data, []byte("ready"), []byte("ended"), 1)
	if err := ioutil.WriteFile(path, changed, 0600); err != nil {
		t.Fatal(err)
	}
	if err := Load(path, &loaded); err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("expected checksum failure for changed JSON, got %v", err)
	}
}
