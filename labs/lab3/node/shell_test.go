package node

import (
	"bytes"
	"strconv"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func TestPrintStateAlignsLongValues(t *testing.T) {
	builder, err := New("[2001:db8:1234:5678:90ab:cdef:1234:5678]:4170", "")
	if err != nil {
		t.Fatal(err)
	}
	n := builder.Build()
	n.FingerTable[1] = NodeRef{Address: "127.0.0.1:4171", ID: HashString("peer")}
	var output bytes.Buffer
	cmd := &cobra.Command{}
	cmd.SetOut(&output)
	if err := n.printState(cmd, 0, 0); err != nil {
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
	builder, err := New("127.0.0.1:4170", "10")
	if err != nil {
		t.Fatal(err)
	}
	n := builder.SetMetric("r", 3).Build()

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
		cmd := n.shellCommand(&output, &output)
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
