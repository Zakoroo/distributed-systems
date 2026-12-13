# 0008 · Lab 3 services

**Accepted.** The group wants to understand and reuse Chord independently of
file storage. The former node shared one mutex across disk I/O and routing.

## Decision

Register Chord and Files on one Go RPC server and share the outbound client
pool. Files depends on Chord. Each service owns its state. Files acquires
its own lock first whenever a placement decision also needs a stable local
view of the ring.

## Alternatives and consequences

Two independent accept loops cannot select a service for each request
on a persistent connection. Go RPC already makes that choice. A single
state mutex would simplify deletion but could stall stabilization during
every disk write. Independent snapshots alone could leave a gap between
checking ownership and deleting a replica.

The new RPC names require upgrading the ring and observer together.
The shell commands and node port remain unchanged. The
[Lab 3 design](../../labs/lab3/docs/DESIGN.md) describes the lock order,
remaining distributed consistency limits and tests.
