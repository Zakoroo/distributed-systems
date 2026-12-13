# RPC clients and servers

Parent [Networking and HTTP](networking-and-http.md) · Background [TCP and connections](tcp-and-connections.md)

A **client** asks for work. A **server** handles the request and replies.
One program can play both roles. For example, a weather station might
answer temperature queries and ask another station for its wind readings.

A **remote procedure call (RPC)** lets a client name an operation and send
its input to a server. The server runs the operation and sends back a result
or an error. The client library matches each reply to the call that sent it.

```mermaid
sequenceDiagram
    participant A as Station A
    participant B as Station B
    A->>B: Weather.Wind for the harbor
    B-->>A: 12 km/h
    B->>A: Weather.Temperature for the hill
    A-->>B: 16 °C
```

Station A is the client for the first call. Station B is the client for
the second. Sending a reply alone does not make a station a client.

With an already connected Go `*rpc.Client`, a wind query could look like this.

```go
var speed int
err := client.Call("Weather.Wind", "harbor", &speed)
if err == nil {
    fmt.Println(speed, "km/h")
}
```

The pointer `&speed` stays in the client process. The library decodes the
reply into that variable. If the connection breaks, the client may have
no way to tell whether the server ran the operation. Repeating a read is
usually safe. Repeating a request to add a payment could charge someone twice.

## Project example

[Lab 3 RPC connections](../../../labs/lab3/docs/DESIGN.md#rpc-connections)
explains how peers reuse one outgoing client for several operations.
