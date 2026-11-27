# Advanced MapReduce

The supplied `mrcoordinator.go` and `mrworker.go` commands enable the advanced backend when `MR_MODE=distributed`. Each process has its own filesystem and uses a TCP endpoint. The default mode runs the shared-filesystem lab over a Unix socket. [Lab instructions, sections 2.1–2.3](Lab%202_%20Instructions.pdf)

## Command configuration

Use the same input-file argument list for the coordinator and the same plugin argument for the worker as in the basic lab. Set `MR_MODE=distributed` on every process.

| Environment variable | Process | Purpose |
| --- | --- | --- |
| `MR_JOB_DIR` | Coordinator | Local directory for the checkpoint, uploads, and final outputs |
| `MR_LISTEN` | Both | TCP bind address, defaults to `:8080` on the coordinator and `:8081` on a worker |
| `MR_REDUCE` | Coordinator | Optional number of partitions for a new job, defaults to the supplied command's ten |
| `MR_SPECULATE` | Coordinator | Set to `true` to enable speculative reduce attempts |
| `MR_COORDINATOR` | Worker | Stable coordinator `host:port` |
| `MR_ADVERTISE` | Worker | Worker `host:port` reachable by the coordinator and other workers |
| `MR_WORKER_DIR` | Worker | Private directory for local partitions and attempt files |
| `MR_REDUCE_GROUP_DELAY` | Worker | Optional artificial delay per reduce key group, such as `26ms` |

Rebuild application plugins alongside the coordinator and worker. A distributed coordinator keeps serving after the final output so late reconnecting workers can receive the job-complete reply. Stop it when you are done with the run.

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

The coordinator's job directory contains `checkpoint.json`, local staged uploads, and the final outputs. The checkpoint contains a schema version, job and task identifiers, input paths, map locations, completed reduce attempts, and outstanding assignments. Each change is written to a temporary file, synced, and renamed into place. On restart, the coordinator validates the checkpoint and resets outstanding deadlines to ten seconds. Rerun the same coordinator command with the same job directory and reachable address. The worker logs a lost connection and backs off until it reconnects. It exits after an explicit job-complete reply.

Publishing a reduce result takes two checkpoint updates. The first records the pending attempt before the coordinator renames its staged file to `mr-out-N`. The second marks the task complete. If the coordinator crashes in between, it finishes the rename or recognizes the already-published file. The worker can repeat its completion RPC and receive the same acceptance for the winning attempt.

With `MR_SPECULATE=true`, idle workers first get ordinary tasks. Once two nonempty reduces have completed, their measured key-group rates provide an initial baseline. The coordinator may start one extra copy of a slow reduce if a fresh copy looks likely to finish sooner. It ranks candidates by estimated time remaining and accepts the first valid output. The ten-second reassignment rule still applies. The plugin interface treats a map call as one operation, so the current scheduler estimates progress only for reduces. [LATE paper, section 4](https://static.usenix.org/event/osdi08/tech/full_papers/zaharia/zaharia_html/index.html)

## Local Docker rehearsal

From `labs/6.5840/advanced`:

```sh
docker compose build coordinator
docker compose up
```

The two workers have separate writable container filesystems. Only the coordinator mounts `coordinator-state`. Open another terminal for `docker compose logs -f`, `docker compose kill worker1`, or `docker compose restart coordinator`. The coordinator remains online after completion for reconnecting workers. Its final files are available at `/state/mr-out-*` inside the container. Use a fresh Compose project or volume for an independent run. Reusing the same coordinator volume resumes the same job.

For a slowdown comparison, set `MR_WORKER2_DELAY` (for example `200us` with the bundled word-count inputs) and run once with `MR_SPECULATE=false` and once with `MR_SPECULATE=true`. Use the same workload and delay on both runs. Compare the coordinator's start and finish timestamps and look for speculative assignments. A workload that finishes before enough samples arrive will leave speculation idle.

## Repeatable local checks

The loopback test starts separate processes and private working directories. It kills a mapper after map publication, kills and restarts a coordinator while a worker is reducing, checks a healthy run, and compares timeout-only scheduling with speculation using the same synthetic word-count input. Each run verifies the final counts.

From `labs/6.5840/src`:

```sh
build_dir=$(mktemp -d)
GOWORK=off go build -o "$build_dir/mrcoordinator" ./main/mrcoordinator.go
GOWORK=off go build -o "$build_dir/mrworker" ./main/mrworker.go
GOWORK=off go build -buildmode=plugin -o "$build_dir/wc.so" ./mrapps/wc.go
python3 ../advanced/test-local.py "$build_dir/mrcoordinator" "$build_dir/mrworker" "$build_dir/wc.so"
GOWORK=off go test -race ./mr ./observability
```

## Multiple machines

Build the same image and make it available to each host. Give the coordinator its own local volume. Configure each worker to advertise a private address reachable from the coordinator and every other worker. For example, on private hosts where the coordinator is `10.0.0.10` and worker 1 is `10.0.0.11`:

```sh
# Coordinator host
docker run --name mr-coordinator -p 10.0.0.10:8080:8080 -v mr-state:/state \
  -e MR_JOB_DIR=/state -e MR_SPECULATE=true mradvanced:local \
  /app/mrcoordinator /app/inputs/pg-being_ernest.txt /app/inputs/pg-grimm.txt

# Worker host, with a unique reachable address per worker
docker run --name mr-worker -p 10.0.0.11:8081:8081 \
  -e MR_COORDINATOR=10.0.0.10:8080 -e MR_ADVERTISE=10.0.0.11:8081 \
  -e MR_WORKER_DIR=/work mradvanced:local /app/mrworker /app/wc.so
```

Keep the coordinator on the same host and volume for the restart test. The checkpoint protects against coordinator process or container failure. Loss of the coordinator's disk would also lose that checkpoint and the outputs already published there.
