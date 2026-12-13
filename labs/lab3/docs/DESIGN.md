# Lab 3 design

## One node, two services

[Node](../node/node.go) assembles two services using a typed configuration.
Before building it, [the CLI](../cmd/root.go#L42-L59) checks four numeric
flags using an [array of anonymous structs](../../../knowledge/concepts/go/values-and-control-flow.md#array-literals-with-inferred-length).
[Serve](../node/server.go) owns a single listener. Go's RPC server reads each
request and uses the service prefix to choose a receiver. A connection can
carry a lookup and an upload concurrently.

```mermaid
flowchart TD
    Peer[Peer] -->|TCP| RPC[Node RPC server]
    RPC -->|Chord.FindSuccessor| C[Chord]
    RPC -->|Files.StoreFile| F[Files]
    F -->|Lookup and placement| C
    C --> T[Shared RPC client pool]
    F --> T
```

[Chord](../services/chord/) can run without storage. [Files](../services/files/)
uses Chord for routing and decides when to copy or remove a file. The
[shell](../cmd/shell/) handles argument parsing and display. The standalone
[observer](../cmd/observe/) only needs the Chord client.

Each maintenance task runs on its own ticker. A slow pass delays that task's
next pass. On cancellation, the server closes the listener and incoming
connections and waits for active handlers and maintenance passes before the
CLI removes storage. Each connection worker [unregisters its cancellation
callback](../../../knowledge/concepts/go/context-and-cancellation.md#unblocking-a-read-with-afterfunc)
when the peer disconnects first. Outgoing calls in progress can delay shutdown.

See the [service boundary decision](../../../knowledge/decisions/0008-lab3-services.md)
for alternatives and the RPC compatibility change.

## Chord routing

A new node starts with itself in both routing tables. A joining node asks an
existing peer to find the owner of its ID, then uses that owner as its first
successor. Each lookup step returns either the owner or a peer to query next.
The caller tracks visited addresses to detect loops.

On each stabilization tick, a node looks for a reachable successor, checks
whether that successor knows a closer predecessor, refreshes its backup
successors, and tells its selected successor about itself. A node can return
to a singleton ring when its known peers disappear.

Chord owns the predecessor, successors, fingers and finger cursor. Its read
lock protects the table copies used for routing and display. The caller can
iterate over those snapshots after unlocking. Slices are copied shallowly.
Treat published node IDs as immutable and use a fresh `big.Int` for arithmetic.

The finger repair timer refreshes one entry per tick using an iterative lookup.
The predecessor timer probes the current predecessor and clears it on failure
if it is still the same entry. See the
[assignment instructions](Lab%203_%20Instructions.pdf) for the full requirements.

Use `PrintState --head 5` or `PrintState --tail 5` to show the first or
last five entries in each routing table. The flags take a positive count
and are mutually exclusive. Plain `PrintState` shows both full tables.

## RPC connections

Each node acts as an [RPC client](../../../knowledge/concepts/networking/rpc-clients.md)
when contacting a peer and as a server when answering requests. The two
[`Ping` functions](../services/chord/rpc.go) show both roles. Chord and Files
share one cached outgoing `rpc.Client` per peer address. Several requests
can be in flight on that connection.

If the context expires while waiting for a reply, the client closes the
connection, which can interrupt other calls. A server error leaves the
connection open. A transport failure on a reused connection triggers one
retry to handle stale connections. A lost reply can also cause a retry
after the peer has already performed the operation.

Opening a connection per call created about 60 new connections per second
per EC2 instance. Linux keeps each closed connection in its
connection-tracking table for two minutes. On a `t3.micro` the table holds
7,680 entries, so it filled up and the kernel dropped new connection
attempts. Nodes then saw live peers as dead. See
[`transport.CallContext`](../transport/client.go).

## File transfer

`StoreFile <path>` hashes the basename and sends the file to the owner via
RPC. `Lookup <filename>` finds the owner and fetches the contents. Each node
stores files in a private temporary directory named `node-<id>-<suffix>`
under `.node-tmp` next to the executable. The node removes its directory on
exit, and `make clean` clears the entire `.node-tmp` directory. A successful
upload of the same name replaces the previous contents. Files are capped at
1 MiB. Fetch and replica writes use a 10-second transfer deadline. A primary
upload allows 30 seconds for the owner to finish its replica calls. Routing
RPCs use a three-second deadline, which leaves room for TCP to resend a lost
connection attempt after one second.

The owner sends a replica to each distinct peer in its successor list and
reports incomplete replication if a peer cannot be reached. A repair loop
runs every two seconds. Each holder resolves the filename again and offers
its copy to the current owner. The owner checks its successors and fills in
missing or older copies. Lookup checks the owner first and tries its
successors if the owner cannot serve the file.

Replica writes carry a version consisting of a timestamp and writer address.
A repair copy cannot replace a higher version. Clock skew can affect the
ordering of concurrent uploads to different owners during a membership change.

Repair starts a 10-second grace period when a node is neither the owner nor
one of the owner's designated successors. Becoming a maintainer again,
finding a different owner, or losing confirmation of placement resets the
timer. On a later repair pass, an expired copy is removed only if the
current owner confirms that it has the same or a newer version. A write
that replaces a local copy also resets its timer. Ownership handoff and
cleanup are eventual, and recovery requires at least one reachable copy.

## Coordination during repair

Files protects the directory, versions and cleanup timers with one mutex.
Ordinary writes and reads leave Chord free to update its tables. Neither
service holds its state lock during an outgoing RPC.

Two decisions need both local views. [FilePlacement](../services/files/rpc.go)
reports the version, ownership and successor membership together.
[Cleanup](../services/files/replication.go) must keep both the version and
ownership stable through removal. Both paths take the Files lock first, then
use [WithPlacement](../services/chord/chord.go) to hold a Chord read lock.
The callback must never call back into Chord or acquire another service lock.

```mermaid
sequenceDiagram
    participant F as Files
    participant P as Remote owner
    participant C as Local Chord
    F->>P: Ask about placement without local locks
    P-->>F: Version and assignment
    F->>F: Lock files and recheck local version
    F->>C: WithPlacement takes a read lock
    C-->>F: Run decision with local ownership stable
    F->>F: Keep copy or remove after confirmed handoff
    F-->>C: Return from decision and release read lock
    F->>F: Unlock files
```

An intervening upload invalidates the old decision. A predecessor change
can also make this node responsible again. Holding both locks through
removal can briefly delay routing updates. Remote topology can still change,
so the grace period and repeated checks remain necessary.

See [snapshots and stale checks](../../../knowledge/concepts/concurrency/stale-checks.md),
the [ownership regression tests](../services/files/files_test.go) and the
[two-node handoff test](../node/server_test.go).

## Observing a ring

Run `./main observe 127.0.0.1:4170` from the Lab 3 directory, using the
address of any member. This client makes outgoing read-only RPCs and has
no listener, node storage, or ring membership.

The [scanner](../services/chord/observe.go) uses [breadth-first search](../../../knowledge/concepts/networking/peer-discovery.md)
to follow the successors returned by `Chord.RingView`. It queries peers
one at a time and sorts valid replies by node ID. Only a failed or invalid
seed response triggers a fallback to the last nonempty scan. A broken link
farther along can therefore leave some live nodes out of the table.

On an ANSI-capable Unix terminal the observer refreshes the table once per
second, or as soon as the current scan finishes if it takes longer. The view
fits the terminal and reports the total number of reachable nodes. Use
Ctrl+C to restore the previous screen and exit. Redirected output contains
one full snapshot as plain text.
