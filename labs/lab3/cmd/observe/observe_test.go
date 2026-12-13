package observe

import (
	"math/big"
	"strings"
	"testing"

	"github.com/Zakoroo/distributed-systems/labs/lab3/services/chord"
)

func TestObservedRingFrameFitsTerminal(t *testing.T) {
	peers := []chord.NodeRef{
		{Address: "[2001:db8:1234:5678:90ab:cdef:1234:5678]:4170", ID: big.NewInt(100)},
		{Address: "127.0.0.1:4171", ID: big.NewInt(200)},
		{Address: "127.0.0.1:4172", ID: big.NewInt(300)},
	}
	const width, height = 50, 5
	frame := formatObservedRing(peers[0].Address, peers, width, height)
	lines := strings.Split(frame, "\n")
	if len(lines) != height || !strings.Contains(lines[1], "3 reachable nodes (showing 2)") {
		t.Fatalf("unexpected frame: %q", frame)
	}
	for _, line := range lines {
		if len(line) > width {
			t.Fatalf("line exceeds terminal width: %q", line)
		}
	}
	snapshot := formatObservedRing(peers[0].Address, peers, 0, 0)
	for _, peer := range peers {
		if !strings.Contains(snapshot, peer.Address) {
			t.Fatalf("snapshot omitted %s", peer.Address)
		}
	}
	if strings.Contains(snapshot, "showing") || strings.Contains(snapshot, "Ctrl+C") {
		t.Fatalf("snapshot contains terminal-only text: %q", snapshot)
	}
}

func TestObservedRingEscapesTerminalControls(t *testing.T) {
	peers := []chord.NodeRef{{Address: "peer\x1b[2J", ID: big.NewInt(100)}}
	if frame := formatObservedRing("seed", peers, 0, 0); strings.ContainsRune(frame, '\x1b') {
		t.Fatalf("frame contains an escape from a peer address: %q", frame)
	}
}
