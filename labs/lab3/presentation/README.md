# Chord presentation

Open [index.html](index.html) directly in a desktop browser. You can copy that
file alone to the presentation laptop. Fonts, animations, diagrams and speaker
notes work offline. The original export remains separate.

The seven slides cover the **first ten minutes** of the lab demo. The guided
talk ends with the result of the connection reuse test. Switch to the terminals
for the live demo and leave the source walkthrough for the final ten minutes.

Each step names the action or result in the heading. Give the audience a
moment to follow the highlighted nodes. The notes under **N** cover the
implementation details if the TA asks.

## Rehearsal

| Start | Topic | What to show |
|---|---|---|
| 0:00 | Chord | Follow one file through failure and recovery. |
| 0:20 | Basic Chord | Crash N38. Inspect N32’s cached successors and explain why the lookup still succeeds. |
| 1:30 | Slow peer | Increase the peer delay. Show why releasing the routing lock before the RPC lets local reads continue. |
| 2:35 | Robust file storage | N42 saves hello.txt and sends three replicas. Crash N42. Read the file from N48 before N48 copies it to N14. |
| 4:05 | Rejoin and cleanup | Restart N42 without its file. N48 serves a read, then restores N42’s copy. Can N14 delete its extra copy? |
| 5:50 | File versions | Deliver v2 before v1. Show why N48 keeps v2 and how nodes break a timestamp tie. |
| 7:30 | Cloud deployment | Explain why new connections failed on EC2. Trace two calls on one connection and finish with the loopback test. |

On slide 5, ask whether ten seconds is enough to authorize deletion. Pick one
outcome for the timed talk. **Try another outcome** returns to the same decision.

| Key | Event | Result at N14 |
|---|---|---|
| 1 | N42 has v1 or newer and confirms N14’s copy is extra | Delete v1 after checking the version is unchanged and N14 has not become the owner. |
| 2 | N42 does not reply | Keep v1. Start a new ten-second wait on the next confirmation. |
| 3 | N14 receives v2 before N42 replies | Keep v2. The check covered only v1. |

## Controls

| Key or control | Action |
|---|---|
| → / ↓ / Page Down / Space | Advance one step, crossing to the next slide at the end |
| ← / ↑ / Page Up / Backspace | Reverse one step, crossing to the previous slide at the beginning |
| Footer arrows | Step through the animation just like the keyboard |
| Small bars above the explanation | Jump to a step |
| Footer bars, chapter names or M | Jump to a slide or open the timed outline |
| Hover or Tab to a ring node | Inspect successors, selected fingers and file state |
| B on slide 2 | Open or leave **Break chain** at the current lookup step |
| R | Reset the current slide or the open sandbox |
| P | Pause or resume illustrative traffic |
| N | Show speaker notes on the **same screen** |
| A | Open six optional examples for questions |
| F | Toggle fullscreen |
| Escape | Close a panel, leave an experiment or return from the appendix |

The guided slides wait for input. Returning to a slide restores its step, slider values,
decision and any open experiment for the current browser session. Reload the
file to start the entire deck again. At the cleanup decision, advancing takes
the highlighted outcome. At the end of slide 7 it opens the optional appendix.

A keyboard-focused slider uses the arrows to change its value. Tab away or
use Page Up and Page Down to step through the talk. The deck respects the
operating system’s reduced-motion preference.

## Slide 2 · What if N32 loses all three successors?

Press **B** during the lookup. N38, N42 and N48 go offline together. N32
has no live finger strictly between 32 and 40, so it returns itself as the
next hop. N8 detects the repeat and ends that request. The rest of the
animation follows **stabilization** and finishes with a fresh lookup.

After **Check N32’s fingers**, choose how N32 learns about N21.

- **1 · Use N21** follows the predecessor N32 already knows.
- **2 · No predecessor** leaves N32 pointing to itself. N21 still has a route to
  N32 and can notify it. Without a surviving or incoming reference, the two
  components can remain separate.

Hover over N32 as you advance. Its successor list changes while its fingers
stay stale. This example uses a fixed order of maintenance calls. N51 has
cleared its failed predecessor. N32 takes four passes once N21 is known.

| Pass | With N21 already known | After N21’s notification |
|---|---|---|
| 1 | N21 | N38 ×, N42 ×, N21 |
| 2 | N38 ×, N14, N21 | N14, N21 |
| 3 | N8, N14, N21 | N8, N14, N21 |
| 4 | N51, N8, N14 | N51, N8, N14 |

The × marks an offline peer. A [stabilization pass](../services/chord/maintenance.go)
remembers its own failed probes. A later pass can copy a stale address from
another node. That explains why N38 can reappear and why the next pass checks
it again. The exact sequence depends on timing. Four passes are illustrative.

Use this branch in place of the ordinary failure example or save it for
questions. **Escape** restores the guided step. **R** replays the branch.

## Appendix 6 · Will hello.txt survive?

Press **A** and choose **Multiple failures**. Click any node to stop it.
The first click starts the clock. Click an offline node to restart it with
an empty directory. You control every crash and restart.

| Try this | What to watch |
|---|---|
| Stop N42 and hover over N38 | N38 still lists N42 until stabilization updates its successors. Blue arrows show new successor links. |
| Wait for file repair | N48 sends hello.txt to N14. Green arrows show file transfers. |
| Restart N42 | After N42 regains ownership, a surviving replica restores the file. N14 can delete its extra copy after ten seconds and a fresh check. |
| Reset, then stop N42, N48, N51 and N8 before repair | The last copy disappears. Restarting a node cannot recover the file. Use **Store** to write a new version. |

Select **0.25×** to slow down the clock or **1×** for real time. **Space**
pauses or resumes. You can still click nodes while paused. **→** advances to
the next maintenance tick and **←** undoes a recent click or tick. **R**
restores all eight nodes and the original four copies. Opening notes, leaving
the slide or hiding the tab pauses the clock.

**Lookup** starts at the lowest live node ID. Gold marks the owner seen
from there. During recovery, other nodes can disagree. **Store** writes a
new version. Changing **r** changes how many successors each node maintains.
The timers handle the resulting changes to file placement.

The simulation uses the [CLI defaults](../cmd/root.go) for the routing
timers. Every second, nodes check predecessors, stabilize and refresh one
finger in a six-bit example. Every two seconds, nodes with a copy run
[file repair](../services/files/replication.go). The model groups simultaneous
ticks in that order, seeds a restarting node with the next live peer and
treats transfers as instantaneous. The [Go service](../node/server.go)
runs the timers independently, and actual network calls take time.

## Experiments and assumptions

- **Inject loop** on slide 2 simulates a repeated address in a lookup.
  The node inspector uses a six-bit example with selected finger offsets.
  A red × marks a cached reference to a failed peer. The actual implementation
  uses 160-bit SHA-1 identifiers.
- **Explore ring** on slides 4 and 5 opens a separate copy of the scene
  with a file already stored. Select nodes to stop or restart them. Change
  `r`, store a new version, look up the file or run a repair phase. On slide 4,
  try losing N42, N48, N51 and N8 before repair. Compare with repairing
  after each failure. Leaving the experiment restores the guided step.
- The ring uses evenly spaced nodes and key 40. The manual sandbox on slides 4 and 5 assumes routing
  converges between actions, restarts have empty storage and transfers to
  online peers succeed. It keeps extra copies for inspection. Slide 5
  separately models [cleanup checks](../services/files/replication.go).
- Slide 6 uses small numbers for [file versions](../services/files/files.go).
  When the owner saves an edit, it advances the file’s timestamp even if its
  clock moves backwards. Replicas keep the timestamp and the writer’s address.
  The address breaks ties.
  Clock skew can still affect ordering across different owners.
- The [deployment notes](../docs/DESIGN.md#rpc-connections) give the old rate
  and the 7,680-entry instance allowance. The extra 600 entries are a simulated
  burst. With one address per peer, a stable eight-node full mesh has seven
  outgoing peer clients per node. In the illustrated 3 / 3 / 2 layout, a
  three-node host can have 15 outgoing and 15 incoming cross-host peer
  connections. This count excludes other traffic, stale clients and temporary
  dials. The pool has no configured size cap.
- The [loopback test](../node/rpc_test.go#L82) counts accepted connections
  for one warm-up ping and 20 overlapping calls to one address. It provides
  evidence of reuse. The slides use no live EC2 telemetry or throughput data.

## Editing

The deck is hand-editable HTML, CSS and JavaScript. Search for `const slides`
for the narrative, `const decisions` for the cleanup outcomes, `class Ring`
for the shared model, `class TimedRing` for Appendix 6 and `const extras`
for the appendix descriptions. The embedded font
blocks and license notices come from the original presentation.
