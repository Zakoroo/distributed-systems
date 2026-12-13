# Distributed Systems in Go

Three projects built by our student group for a distributed systems course.

| Project | What we built | Source |
| --- | --- | --- |
| [Lab 1 · HTTP file server and pub-sub](labs/lab1/README.md) | An HTTP server over raw TCP with bounded request concurrency, atomic file appends, and a long-polling publish-subscribe broker. | [`labs/lab1/src`](labs/lab1/src/) |
| [Lab 2 · MapReduce](labs/6.5840/README.md) | An RPC coordinator and workers that run map and reduce tasks in parallel and reassign tasks after timeouts. | [`labs/6.5840/src/mr`](labs/6.5840/src/mr/) |
| [Lab 3 · Chord distributed file store](labs/lab3/README.md) | A peer-to-peer file store with Chord routing, successor replication, and a live ring viewer. | [Node](labs/lab3/node/) · [Services](labs/lab3/services/) · [CLI](labs/lab3/cmd/) |

Lab 1 uses the shared [HTTP transport and router](httpserver/) and
[file access and locking utilities](concurrent/).

[Course notes and design decisions](knowledge/README.md)
