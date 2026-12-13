package shell

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Zakoroo/distributed-systems/labs/lab3/node"
	"github.com/spf13/cobra"
)

func TestPrintStateAlignsLongValues(t *testing.T) {
	n, err := node.New(node.Config{Address: "[2001:db8:1234:5678:90ab:cdef:1234:5678]:4170", StorageRoot: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}

	var output bytes.Buffer
	cmd := &cobra.Command{}
	cmd.SetOut(&output)
	if err := printState(n, cmd, 0, 0); err != nil {
		t.Fatal(err)
	}

	for _, heading := range []string{"** Successor List **\n", "** Finger Table **\n"} {
		_, table, found := strings.Cut(output.String(), heading)
		if !found {
			t.Fatalf("missing table %q", heading)
		}
		table, _, _ = strings.Cut(table, "\n\n")
		lines := strings.Split(strings.TrimSpace(table), "\n")
		if len(lines) < 2 {
			t.Fatalf("missing rows in %q", heading)
		}
		for _, line := range lines[1:] {
			offset := 0
			for i, r := range lines[0] {
				if r != '|' {
					continue
				}
				index := strings.IndexByte(line[offset:], '|')
				if index < 0 || offset+index != i {
					t.Fatalf("misaligned row: %q under %q", line, lines[0])
				}
				offset = i + 1
			}
		}
	}
}

func TestPrintStateLimits(t *testing.T) {
	n, err := node.New(node.Config{Address: "127.0.0.1:4170", ID: "10", Successors: 3, StorageRoot: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	const m = 160 // One finger per bit of a SHA-1 key.

	for _, tc := range []struct {
		args                             []string
		successors, fingers, firstFinger int
		invalid                          bool
	}{
		{args: []string{"--head", "2"}, successors: 2, fingers: 2},
		{args: []string{"--tail", "2"}, successors: 2, fingers: 2, firstFinger: m - 2},
		{args: []string{"--tail", "200"}, successors: 3, fingers: m},
		{args: []string{"--head", "0"}, invalid: true},
		{args: []string{"--tail", "-1"}, invalid: true},
		{args: []string{"--head", "1", "--tail", "1"}, invalid: true},
		{successors: 3, fingers: m},
	} {
		var output bytes.Buffer
		cmd := shellCommand(n, &output, &output)
		cmd.SetArgs(append([]string{"PrintState"}, tc.args...))
		err := cmd.Execute()
		if tc.invalid {
			if err == nil {
				t.Fatalf("%v: expected validation error", tc.args)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		for _, table := range []struct {
			heading      string
			count, first int
		}{
			{"** Successor List **\n", tc.successors, 3 - tc.successors},
			{"** Finger Table **\n", tc.fingers, tc.firstFinger},
		} {
			_, body, found := strings.Cut(output.String(), table.heading)
			body, _, _ = strings.Cut(body, "\n\n")
			lines := strings.Split(strings.TrimSpace(body), "\n")
			if !found || len(lines) != table.count+1 {
				t.Fatalf("%v: expected %d rows in %s, got %q", tc.args, table.count, table.heading, body)
			}
			first := table.first
			if len(tc.args) > 0 && tc.args[0] == "--head" {
				first = 0
			}
			if got := strings.Fields(lines[1])[0]; got != strconv.Itoa(first) {
				t.Fatalf("%v: first index = %s, want %d", tc.args, got, first)
			}
		}
	}
}

func TestStoreAndLookupCommands(t *testing.T) {
	root := t.TempDir()
	n, err := node.New(node.Config{Address: "127.0.0.1:4170", ID: "10", StorageRoot: root})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "example.txt")
	if err := os.WriteFile(path, []byte("hello"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ command, arg, want string }{
		{"StoreFile", path, "Stored \"example.txt\" at 127.0.0.1:4170\n"},
		{"lookup", "example.txt", "Node ID: 10\nAddress: 127.0.0.1:4170\nhello\n"},
	} {
		var output bytes.Buffer
		cmd := shellCommand(n, &output, &output)
		cmd.SetArgs([]string{test.command, test.arg})
		if err := cmd.Execute(); err != nil || output.String() != test.want {
			t.Errorf("%s returned %q, %v", test.command, output.String(), err)
		}
	}
}
