# Chord presentation

Open [index.html](index.html) directly in a desktop browser. The six slides,
diagrams, fonts, notes and simulation work offline in that single file.
The [original export](Lab%203%20Chord.html) is unchanged.

## Ten-minute rehearsal

| Start | Slide | What to show |
|---|---|---|
| 0:00 | 1 · Lookup | Crash N38. Hover over N32 to show its stale entry. N42 answers before stabilization updates the list. |
| 1:15 | 2 · Slow peer | Move the delay slider. Release the lock before the RPC and show how the extra wait for a local read falls to zero. |
| 2:30 | 3 · Replication | Stop N42. N48 already has the file and serves reads before repair restores the fourth copy on N14. |
| 4:00 | 4 · Cleanup | Restart N42 empty. Restore its copy and choose one outcome for N14 after the ten-second wait. |
| 5:45 | 5 · Versions | Deliver v2 before v1. N48 rejects the late copy. Show how nodes resolve equal timestamps. |
| 7:30 | 6 · Cloud deployment | Show one connection per peer and why it matters on EC2. Trace a file request and a ping over that connection. Finish with the Zellij and VPC layout. |

The talk starts directly with the lookup and ends on the cloud setup.
Switch to the terminal demo at ten minutes. Save the optional experiment on
slide 3 for questions.

## Controls

| Key or control | Action |
|---|---|
| → / ↓ / Page Down / Space | Advance one step, then move to the next slide |
| ← / ↑ / Page Up / Backspace | Reverse one step, then return to the previous slide |
| Footer arrows | Step through the presentation |
| 1–6 or chapter names | Jump to a slide or the start of a chapter |
| Hover or Tab to a node | Inspect the predecessor, successors, selected fingers and file state |
| R | Reset the current slide or the open simulation |
| N | Toggle speaker notes on the same screen |
| F | Toggle fullscreen |
| Escape | Close notes, leave the simulation or dismiss node details |

The deck remembers each slide’s step while it is open. Reload to start over.
When the delay slider has focus, use Page Up and Page Down to advance or
reverse. The arrows adjust the slider. The deck respects reduced motion.

On slide 4, keys **1–3** choose an outcome at the cleanup decision. Advancing
without choosing uses the first outcome by default. **Try another outcome**
returns to the same decision.

- **1 · N42 confirms.** N14 deletes v1 after checking that its version is
  unchanged and that it has not become the owner.
- **2 · No reply.** N14 keeps v1. The next confirmation starts a fresh wait.
- **3 · N14 receives v2.** N14 keeps v2 because the reply covered v1.

## Slide 3 · Try failures

Select **Try failures**. Click a node to stop it. The first crash starts the
clock. Click an offline node to restart it with an empty directory.

- Stop N42 and hover over N38. N38 still lists N42 until stabilization updates
  its successors. Blue arrows mark changes to the first successor.
- Wait for repair. N48 sends the file to N14. Green arrows mark transfers.
- Restart N42. After ownership returns to N42, a surviving replica restores the
  file. N14 can delete its extra copy after ten seconds and a fresh check.
- Reset, choose **0.25×** and stop N42, N48, N51 and N8 before repair runs.
  Once all copies are gone, only a new upload can restore the file.

**Space** pauses or resumes the clock. You can still stop and restart nodes
while paused. **→** advances to the next maintenance tick and **←** undoes a
recent click or tick. Opening notes, leaving the slide or hiding the tab pauses
the clock. **Back to slide** returns to the guided example.

**Lookup** starts at the lowest live node ID. The blue owner reflects the
last routing result. Nodes can disagree during recovery. **Store** writes
a new version. Changing the successor count affects placement on subsequent
maintenance passes.

## What the diagrams assume

- The diagrams use key 40 and six-bit IDs to illustrate the 160-bit ring.
  With three distinct, up-to-date successors a node can lose the first two
  before the list is replenished. Losing the whole list can break routing.
  A red × marks a failed peer still in a local table.
- The simulation uses the [CLI defaults](../cmd/root.go). Every second,
  nodes check predecessors, stabilize and refresh one finger. Every two
  seconds, holders run [file repair](../services/files/replication.go).
  The simulation groups simultaneous ticks in that order, seeds a restart
  with the next live peer and treats transfers as instantaneous. The
  [Go service](../node/server.go) runs the timers independently.
- Slide 5 uses small numbers for [file versions](../services/files/files.go).
  The owner advances the timestamp even if its clock moves backwards.
  Replicas preserve the timestamp and writer address. Clock skew can still
  affect the ordering of writes by different owners.
- Slide 6 follows the [RPC transport](../transport/client.go) and the
  [cloud deployment guide](../deploy/README.md). The diagram uses the demo's
  private IPs and its 3 × 3 [Zellij layout](../deploy/chord.kdl).
