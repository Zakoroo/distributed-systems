# Networking and HTTP

Parent: [Concepts](../README.md).

1. [TCP and connections](tcp-and-connections.md): addresses, ports, listeners,
   accepting connections, blocking, and deadlines.
2. [HTTP basics](http-basics.md): methods, paths, headers, bodies, status codes,
   content types, and where a message ends.
3. [Routing and middleware](routing-and-middleware.md): selecting behavior,
   fallbacks, function composition, and separation of responsibilities.
4. [RPC clients and servers](rpc-clients.md) explains who initiates a call,
   how a reply reaches the caller, and why retries need care.
5. [Peer discovery by following links](peer-discovery.md) covers seeds,
   breadth-first search, and the limits of polling.

[Streams and buffering](../files/streams-and-buffering.md) connects the transport
to Go's reader/writer APIs. The [regex guide](../regex-basics-in-go.md) explains
one possible way to recognize paths.
