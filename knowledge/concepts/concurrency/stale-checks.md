# Snapshots and stale checks

Parent [Concurrency](concurrency.md) · Background [Mutexes and races](mutexes-and-races.md)

A snapshot is a copy of what was true at one moment. It works well for
displaying the number of seats left on a train. Selling a ticket requires
a stronger guarantee.

Imagine one seat remains. Two cashiers read the count under a lock, release
it, and each sell a ticket. Even if every read and write uses a lock, the
second cashier acted on an old answer. This is a **time-of-check to
time-of-use** problem, often shortened to **TOCTOU**.

```mermaid
sequenceDiagram
    participant A as Cashier A
    participant B as Cashier B
    A->>A: Read one available seat
    B->>B: Reserve the last seat
    A->>A: Recheck before reserving
    Note over A: No seats left
```

Keep the final check and change in the same critical section. Both cashiers
must use the same lock for this inventory.

```go
type Inventory struct {
    mu sync.Mutex
    left int
}

func (i *Inventory) Reserve() bool {
    i.mu.Lock()
    defer i.mu.Unlock()
    if i.left == 0 {
        return false
    }
    i.left--
    return true
}
```

If a decision also requires a second lock, choose one order everywhere.
For example, lock inventory first and the booking register second. Taking
them in opposite orders can leave each cashier waiting for the other.
Keep slow network requests outside the locks and recheck local assumptions
when the response arrives. Local locks cannot freeze another machine.

## Project example

[Lab 3 replica cleanup](../../../labs/lab3/docs/DESIGN.md#coordination-during-repair)
checks whether the version or local ownership changed during a remote request.
