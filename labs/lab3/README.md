# Lab 3 · Chord distributed file store

Nodes form a Chord ring and use finger tables to route each filename to its owner.
The owner replicates files to successors, and a background repair loop updates
replica placement as nodes join or leave. A separate command shows the live ring.

Use the same build for every node and observer. RPC methods now use the
`Chord.` and `Files.` prefixes. Older `NodeRPC.` clients cannot join this ring.

## Try a two-node ring

From the repository root, build with Go 1.27.3 or newer, Make, and a C compiler
for race detection. Then start the first node.

```sh
make -C labs/lab3
./labs/lab3/main -a 127.0.0.1 -p 4170
```

In a second terminal at the repository root, join that node.

```sh
./labs/lab3/main -a 127.0.0.1 -p 4171 --ja 127.0.0.1 --jp 4170
```

At either Chord prompt, run `StoreFile labs/lab3/Makefile`.
At the other prompt, run `Lookup Makefile` to print the file or
`PrintState --head 5` to inspect the routing tables.

To see both nodes in a third terminal at the repository root, run
`./labs/lab3/main observe 127.0.0.1:4170`. Use **Ctrl+C** to exit the viewer.
Enter `Exit` at each node prompt to stop the ring, then run
`make -C labs/lab3 clean` to remove the binary and any remaining temporary storage.

- [Design notes](docs/DESIGN.md) · [Assignment instructions (PDF)](docs/Lab%203_%20Instructions.pdf)
- [Cloud deployment on AWS EC2 with Docker](deploy/README.md)
- [Interactive presentation](presentation/index.html) · [Presenter guide](presentation/README.md)
- [Node lifecycle](node/) · [Chord](services/chord/) · [File storage](services/files/)
- [RPC transport](transport/) · [Shell](cmd/shell/) · [Ring viewer](cmd/observe/)
