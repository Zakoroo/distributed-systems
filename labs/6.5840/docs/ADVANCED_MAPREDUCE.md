# Advanced MapReduce

On `lab2-advanced`, `mrcoordinator.go` and `mrworker.go` use TCP. Each process has its own filesystem. The basic submission and its supplied Unix-socket tests are on `main`. [Lab instructions, sections 2.1–2.3](Lab%202_%20Instructions.pdf)

## Reading the code

Follow one task through the system. The time boxes are a suggested first pass.

The coordinator and worker each have their own package, so two readers can follow either side independently. The packages meet at the shared RPC types in `mr`. Keep the schema handy as you read. It shows how the coordinator stores a task and its attempts, and which data it sends to a worker. [Shared structs](../src/mr/schema.go)

1. **Assignment and scheduling (30 minutes).** Start at `RunWorker`, follow the first `Fetch`, then read `Next`. The scheduler chooses an action. The coordinator saves a new attempt before replying. [Worker loop](../src/mr/worker/worker.go), [Assignments](../src/mr/coordinator/assignment.go), [Scheduler](../src/mr/internal/scheduler/scheduler.go)
2. **Execution and files (40 minutes).** Read `runMap` and `runReduce` first. Then follow an input download, a partition download, and a reduce upload. One key group counts as one reduce progress increment. [Execution](../src/mr/worker/execution.go), [Worker transfers](../src/mr/worker/transfer.go), [Coordinator transfers](../src/mr/coordinator/transfer.go), [Progress reporting](../src/mr/worker/progress.go)
3. **Recovery (50 minutes).** Read the checkpoint's `Active`, `Winner`, and `Pending` fields. Follow `Submit` and `finishPending` to see what happens if the coordinator crashes during publication. Then read `Missing` for mapper loss and `request` for reconnecting RPCs. [Job state](../src/mr/coordinator/state.go), [Publication and mapper recovery](../src/mr/coordinator/results.go), [RPC client](../src/mr/worker/rpc.go)
4. **Demo rehearsal (30 minutes).** Run the local `restart`, `lost-map`, and `speculation` cases below. Each scenario prints a completion time and verifies the word counts.

For this lab-sized workload, a single coordinator mutex serializes state changes. Each change writes the full checkpoint, and a reducer sorts its partition in memory. Larger jobs would put more pressure on disk writes and worker memory. Network downloads and uploads take place outside the coordinator's state lock.

The Python script launches the two Go commands and checks their output. Docker Compose launches those same commands in separate containers and gives the coordinator a persistent volume. You can read and run the Go code locally before using either tool. [Python test](../advanced/test-local.py), [Compose file](../advanced/compose.yaml)

## Command configuration

Pass flags before input files or the plugin path. For each address, a flag overrides its environment fallback. Supply the coordinator's bind address and both worker endpoints explicitly by one of those methods.

| Environment variable | Process | Purpose |
| --- | --- | --- |
| `MR_JOB_DIR` | Coordinator | Local directory for the checkpoint, uploads, and final outputs |
| `MR_BIND_ADDRESS` | Both | Equivalent to `--listen`. Required on the coordinator. A worker can omit it to bind all local interfaces on the advertised port. |
| `MR_REDUCE_TASK_COUNT` | Coordinator | Optional number of partitions for a new job, defaults to ten |
| `MR_COORDINATOR_ADDRESS` | Worker | Equivalent to `--coordinator`. Stable coordinator `host:port`. |
| `MR_WORKER_ADVERTISED_ADDRESS` | Worker | Equivalent to `--advertise`. Worker `host:port` reachable by the coordinator and other workers. |
| `MR_WORKER_DIR` | Worker | Private directory for local partitions and attempt files |
| `MR_REDUCE_GROUP_DELAY` | Worker | Optional artificial delay per reduce key group, such as `26ms` |

Rebuild application plugins alongside the coordinator and worker. A distributed coordinator keeps serving after the final output so late reconnecting workers can receive the job-complete reply. Stop it when you are done with the run.

### Load the local settings in Bash

From `labs/6.5840/src/main`, load the coordinator settings in one terminal:

```sh
source ../../advanced/load-env.sh coordinator
```

In the worker terminal, run `source ../../advanced/load-env.sh worker`. These files set up one coordinator and one worker on loopback. `source` exports the settings into the current shell, so future `go run` commands inherit them. The default coordinator directory is persistent. Set a different `MR_JOB_DIR` before starting a fresh job.

## Data flow

```mermaid
sequenceDiagram
    participant C as Coordinator
    participant M as Mapper
    participant R as Reducer
    M->>C: Fetch (RPC)
    M->>C: GET input
    M->>M: Publish local partition directory
    M->>C: Submit map location (RPC)
    R->>C: Fetch (RPC)
    C-->>R: Partition locations
    R->>M: GET partition
    R->>C: PUT staged reduce output
    R->>C: Submit reduce attempt (RPC)
    C->>C: Publish mr-out-N
```

Go RPC uses HTTP over TCP. The coordinator serves named inputs and receives reduce uploads on the same listener. A worker serves its own completed partitions on its advertised address. Intermediate files stay on their producing worker. The coordinator only stores their locations. Run the cluster on a private network. The lab endpoints assume trusted peers and use plain HTTP.

A reducer tries a failed partition fetch three times. If the coordinator confirms the partition is unavailable and the location still matches the current map result, it queues that map once and releases the reporting reduce attempt. Other reducers can finish with inputs they already fetched. A replacement reduce assignment has a fresh ten-second window. A reducer that is reassigned downloads its inputs again.

## Restart and speculation

The scheduler receives a read-only snapshot and recommends what an idle worker should do. The coordinator handles repeated requests, creates attempts, and saves assignments before replying. The scheduler can be tested with a fixed clock and sample tasks. [Scheduler source](../src/mr/internal/scheduler/scheduler.go), [Coordinator source](../src/mr/coordinator/coordinator.go)

The coordinator's job directory contains `checkpoint.json`, local staged uploads, and the final outputs. The checkpoint contains job and task identifiers, input paths, map locations, completed reduce attempts, and outstanding assignments. Each change is written to a temporary file, synced, and renamed into place. On restart, the coordinator validates the checkpoint and resets outstanding deadlines to ten seconds. Use the same job directory and reachable address. The checkpoint supplies the input list on restart. The worker logs a lost connection and backs off until it reconnects. It exits after an explicit job-complete reply.

In `checkpoint.json`, `State` holds the job data and `SHA256` is the checksum of its JSON bytes. The checkpoint package verifies the checksum before decoding. The coordinator then checks that the decoded tasks and attempts are consistent. Use a fresh job directory for checkpoints written before checksums were added. [Checkpoint file package](../src/mr/internal/checkpoint/file.go)

Publishing a reduce result takes two checkpoint updates. The first records the pending attempt before the coordinator renames its staged file to `mr-out-N`. The second marks the task complete. If the coordinator crashes in between, it finishes the rename or recognizes the already-published file. The worker can repeat its completion RPC and receive the same acceptance for the winning attempt.

The checkpoint uses `TaskID` to identify the task for each attempt. The JSON encoder skips `Deadline` because restart gives active attempts a fresh window. [Go struct tags](../../../knowledge/concepts/go/json-and-payloads.md#struct-tags)

Idle workers first get ordinary tasks. Once two nonempty reduces have completed, their measured key-group rates provide an initial baseline. The coordinator may start one extra copy of a slow reduce if a fresh copy looks likely to finish sooner. It ranks candidates by estimated time remaining and accepts the first valid output. The ten-second reassignment rule still applies. The plugin interface treats a map call as one operation, so the current scheduler estimates progress only for reduces. [LATE paper, section 4](https://static.usenix.org/event/osdi08/tech/full_papers/zaharia/zaharia_html/index.html)

A reducer that reports zero completed increments can qualify once its reported elapsed time reaches the estimated cost of a fresh copy. An attempt without a progress sample still relies on the ten-second reassignment rule.

## Local Docker rehearsal

From `labs/6.5840/advanced`:

```sh
docker compose build coordinator
docker compose up
```

The two workers have separate writable container filesystems. Only the coordinator mounts `coordinator-state`. Open another terminal for `docker compose logs -f`, `docker compose kill worker1`, or `docker compose restart coordinator`. The coordinator remains online after completion for reconnecting workers. Its final files are available at `/state/mr-out-*` inside the container. Use a fresh Compose project or volume for an independent run. Reusing the same coordinator volume resumes the same job.

To demonstrate speculation, set `MR_WORKER2_DELAY` (for example `200us` with the bundled word-count inputs) and look for speculative assignments in the coordinator log. A workload that finishes before enough samples arrive will leave speculation idle.

## Repeatable local checks

The loopback test starts separate processes and private working directories. It kills a mapper after map publication, kills and restarts a coordinator while a worker is reducing, checks a healthy run, and checks that an idle worker takes a speculative copy in a run with a slowed reducer. Each run verifies the final counts.

From `labs/6.5840/src`:

```sh
build_dir=$(mktemp -d)
GOWORK=off go build -o "$build_dir/mrcoordinator" ./main/mrcoordinator.go
GOWORK=off go build -o "$build_dir/mrworker" ./main/mrworker.go
GOWORK=off go build -buildmode=plugin -o "$build_dir/wc.so" ./mrapps/wc.go
python3 ../advanced/test-local.py "$build_dir/mrcoordinator" "$build_dir/mrworker" "$build_dir/wc.so"
GOWORK=off go test -race ./mr/... ./observability
```

For a short rehearsal, append `--case restart` to the Python command. That one scenario kills the coordinator mid-job, checks that the worker reconnects, and verifies the final word counts. Use `--case lost-map` to show mapper recovery, or `--case speculation` to show a backup attempt.

## Multiple machines

Build the same image and make it available to each host. Give the coordinator its own local volume. Configure each worker to advertise a private address reachable from the coordinator and every other worker. For example, on private hosts where the coordinator is `10.0.0.10` and worker 1 is `10.0.0.11`:

```sh
# Coordinator host
docker run --name mr-coordinator -p 10.0.0.10:8080:8080 -v mr-state:/state \
  -e MR_JOB_DIR=/state mradvanced:local \
  /app/mrcoordinator --listen :8080 /app/inputs/pg-being_ernest.txt /app/inputs/pg-grimm.txt

# Worker host, with a unique reachable address per worker
docker run --name mr-worker -p 10.0.0.11:8081:8081 \
  -e MR_WORKER_DIR=/work mradvanced:local /app/mrworker \
  --coordinator 10.0.0.10:8080 --advertise 10.0.0.11:8081 /app/wc.so
```

Keep the coordinator on the same host and volume for the restart test. The checkpoint protects against coordinator process or container failure. Loss of the coordinator's disk would also lose that checkpoint and the outputs already published there.
