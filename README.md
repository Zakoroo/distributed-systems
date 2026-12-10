# Distributed systems assignments

Coursework for a student group working through four distributed-systems labs.
The first three labs are mandatory. AI assistance is permitted provided the group
understands and can explain the implementation.

## Repository layout

| Path | Purpose |
| --- | --- |
| [labs/lab1](labs/lab1/README.md) | HTTP file server and small pub-sub broker; build, run, and curl examples. |
| [labs/lab3](labs/lab3/) | Chord node scaffold with an interactive shell and TCP Ping RPC. |
| `labs/lab2/`, `labs/lab4/` | Placeholders for later assignments. |
| [httpserver](httpserver/) | Reusable HTTP transport, routing, and middleware composition over TCP. |
| [concurrent](concurrent/) | Reusable file-access, keyed-lock, and semaphore utilities. |
| [knowledge](knowledge/README.md) | Beginner concept notes, diagrams, lab learning maps, and design decisions. |
| [BACKLOG.md](BACKLOG.md) | Ideas and work shared by the group and agents. |

## Setup

Install a Go toolchain compatible with the module files, currently **Go 1.27.3 or
newer**. The client examples also require **curl**. Check your installations with
`go version` and `curl --version`.

The checked-in `go.work` connects the modules. If you use a custom workspace,
include the lab and shared modules from the repository root:

```sh
if [ ! -f go.work ]; then
    go work init ./concurrent ./httpserver ./labs/lab1 ./labs/lab3
else
    go work use ./concurrent ./httpserver ./labs/lab1 ./labs/lab3
fi
```

## Run Lab 1

After workspace setup, run these commands from the repository root:

```sh
cd labs/lab1
./setup.sh
./http_server 8080
```

Leave that terminal running. See the [Lab 1 README](labs/lab1/README.md) for curl
commands for files, pub-sub, and error responses.
Use **Ctrl+C** in the server terminal to stop it.

## Run Lab 3

From the repository root, build and start a local Chord node:

```sh
make -C labs/lab3
./labs/lab3/main -a 127.0.0.1 -p 4170
```

To watch that ring from another terminal, run
`./labs/lab3/main observe 127.0.0.1:4170`. Use **Ctrl+C** to exit the live view.

Stop running nodes with `Exit`, then use `make -C labs/lab3 clean` to remove
the binary and any remaining temporary node storage.

## Check the implementation

Run these commands from the **repository root**, with the workspace configured:

```sh
go test -race ./httpserver/... ./labs/lab1/... ./labs/lab3/... ./concurrent/...
go vet ./httpserver/... ./labs/lab1/... ./labs/lab3/... ./concurrent/...
```

The repository has multiple modules and no root `go.mod`, so the explicit paths
select the lab and shared modules. Format changed Go files with `gofmt`.

## Learn and contribute

Start with the [knowledge index](knowledge/README.md) or the
[Lab 1 design](labs/lab1/docs/DESIGN.md). Open the repository root as an
Obsidian vault if you prefer that interface; the notes also work as plain Markdown.

Capture ideas in the [backlog](BACKLOG.md). Agents should read the root
[AGENTS.md](AGENTS.md) and the relevant lab's guide before changing code. Keep
reusable components independent of lab-specific policy, and update the READMEs
when build steps or client-visible behavior change.
