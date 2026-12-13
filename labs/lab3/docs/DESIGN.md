# Chord routing so far

A new node starts with itself in both routing tables. A joining node asks an
existing peer to find the owner of its ID, then uses that owner as its first
successor. Each lookup step returns either the owner or a peer to query next.
The caller tracks visited addresses to detect loops.

On each stabilization tick, a node looks for a reachable successor, checks
whether that successor knows a closer predecessor, refreshes its backup
successors, and tells its selected successor about itself. A node can return
to a singleton ring when its known peers disappear.

The RPC server and shell can read routing state while stabilization runs.
The node's mutex protects routing state, and stabilization copies the
references it needs before making RPC calls so other handlers can continue.
Node IDs in published references are treated as immutable.

The finger repair timer refreshes one entry per tick using an iterative lookup.
The predecessor timer probes the current predecessor and clears it on failure
if it is still the same entry. See the
[assignment instructions](Lab%203_%20Instructions.pdf) for the full requirements.

Use `PrintState --head 5` or `PrintState --tail 5` to show the first or
last five entries in each routing table. The flags take a positive count
and are mutually exclusive. Plain `PrintState` shows both full tables.

## RPC connections

Each node keeps one open TCP connection per peer and sends all calls to that
peer over it. Go's `rpc.Client` can carry several calls at once. A call that
times out closes its connection, since one call on a shared connection cannot
be cancelled. A failed call on a reused connection retries once on a new
connection, which handles a peer that restarted at the same address.

Opening a connection per call created about 60 new connections per second
per EC2 instance. Linux keeps each closed connection in its
connection-tracking table for two minutes. On a `t3.micro` the table holds
7,680 entries, so it filled up and the kernel dropped new connection
attempts. Nodes then saw live peers as dead. See
[`callRPCContext`](../node/rpc.go).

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

## Observing a ring

Run `./main observe 127.0.0.1:4170` from the Lab 3 directory, using the
address of any member. This client makes outgoing read-only RPCs and has
no listener, node storage, or ring membership.

The observer follows each member's advertised successors, so it can discover
the reachable ring even if each peer maintains only one successor. If the
entry node exits, later scans try peers from the last successful scan.

On an ANSI-capable Unix terminal the observer refreshes the table once per
second, or as soon as the current scan finishes if it takes longer. The view
fits the terminal and reports the total number of reachable nodes. Use
Ctrl+C to restore the previous screen and exit. Redirected output contains
one full snapshot as plain text.
