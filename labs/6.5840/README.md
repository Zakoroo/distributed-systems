# Lab 2 · MapReduce

We implemented the [coordinator and workers](src/mr/) for a distributed
MapReduce assignment based on MIT's 6.5840 starter code. Workers request tasks
over RPC, and the coordinator reassigns tasks that time out. Each attempt writes
to its own directory, so the coordinator can publish the first valid result
without exposing partial output. Reduce tasks become available once all map
outputs are ready.

## Count words in a text file

Use Linux with Go 1.27.3 or newer and a C compiler for the Go plugin build.
In the first terminal, start from the repository root and build into a fresh
directory so the job's output stays separate from previous runs.

```sh
cd labs/6.5840/src/main
run_dir=$(mktemp -d)
go build -buildmode=plugin -o "$run_dir/wc.so" ../mrapps/wc.go
go build -o "$run_dir/mrcoordinator" mrcoordinator.go
go build -o "$run_dir/mrworker" mrworker.go
cd "$run_dir"
printf 'Job directory %s\n' "$run_dir"
```

Create a small sample file and start the coordinator.

```sh
printf 'apple pear apple\npear plum\n' > input.txt
./mrcoordinator input.txt
```

To count words in your own file, use its absolute path, for example
`./mrcoordinator "$HOME/Documents/notes.txt"`. Pass multiple quoted paths to
count across several files. Run one coordinator at a time per user because the
workers connect through a shared local Unix socket.

Once the coordinator reports that the job has started, open a second terminal
and change to the job directory printed above. Start a worker there.

```sh
./mrworker ./wc.so
```

After both processes exit, combine and sort the reducer output files from the
job directory.

```sh
LC_ALL=C sort mr-out-*
```

For the sample file, the result is one line per word with its count.

```text
apple 2
pear 2
plum 1
```

## Run the tests

With Go 1.27.3 or newer, run the focused tests from the repository root.

```sh
go test -race ./labs/6.5840/src/mr ./labs/6.5840/src/observability
```

On Linux with Bash and a C compiler, run the supplied end-to-end script from
the repository root. It builds the Go plugins, runs the coordinator with multiple
workers, and checks output, parallelism, and worker crash recovery.

```sh
cd labs/6.5840/src/main
bash test-mr.sh
```

- [Assignment instructions (PDF)](docs/Lab%202_%20Instructions.pdf)
- [Coordinator](src/mr/coordinator.go) · [Worker](src/mr/worker.go) · [End-to-end tests](src/main/test-mr.sh)
