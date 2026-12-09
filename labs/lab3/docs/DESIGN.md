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
if it is still the same entry. File storage is deferred. See the
[assignment instructions](Lab%203_%20Instructions.pdf) for the full requirements.

Use `PrintState --head 5` or `PrintState --tail 5` to show the first or
last five entries in each routing table. The flags take a positive count
and are mutually exclusive. Plain `PrintState` shows both full tables.
