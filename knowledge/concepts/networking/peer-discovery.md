# Peer discovery by following links

Parent [Networking and HTTP](networking-and-http.md)

A **seed** is an address you already know. If each peer can name some
neighbors, you can start at the seed and build a list of reachable peers.

```mermaid
flowchart LR
    A --> B
    A --> C
    B --> D
    C --> D
    D --> A
```

Start a queue with A and mark it as seen. Ask A for neighbors and add B
and C to the back of the queue. B adds D. When C also mentions D, skip it
because it is already queued. D points back to A, which you already visited.
The queue is empty and the scan ends. This is **breadth-first search**.

Mark each address when you enqueue it. Record a successful response
separately. If B fails, you can still reach D through C. If A fails before
you learn any other address, you need another seed.

Repeating a scan periodically is **polling**. Peers can join or leave between
replies, so one scan describes what the caller observed over time. A missing
peer might be offline or simply unreachable along the links you found.

## Project example

The [Lab 3 observer](../../../labs/lab3/docs/DESIGN.md#observing-a-ring)
follows successor links and remembers alternative seeds between scans.
