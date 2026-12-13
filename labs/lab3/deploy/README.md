# Running Chord on AWS EC2

This setup runs up to 12 Chord nodes in Docker on three EC2 instances, four
per instance. The laptop only displays them: each Zellij pane is an SSH shell
on an instance, where you type the node's command.

```
 Laptop (Zellij) ──SSH via public IPs──►  ┌───── default VPC (one region) ──────┐
                                          │  chord-a  nodes 4170-4173, observer │
                                          │  chord-b  nodes 4170-4173           │
                                          │  chord-c  nodes 4170-4173           │
                                          │   ▲ Chord RPC via private IPs ▲     │
                                          └─────────────────────────────────────┘
```

The laptop uses the instances' **public** IPs only for SSH, through the
aliases in `~/.ssh/config`. Chord commands use their **private** IPs, so
Chord traffic stays inside the VPC. Containers use host networking, so a node
binds to the private IP it advertises. The observer also runs on an instance,
because it connects to the private addresses that nodes advertise.

## Files

| File | Runs on | Purpose |
|---|---|---|
| [`../Dockerfile`](../Dockerfile) | laptop | Builds a small image with the node binary and the sample files under `samples/`. |
| [`ship.sh`](ship.sh) | laptop | Builds the image and installs it and the `chord` command on each instance. |
| [`chord.bash`](chord.bash) | instance | Defines `chord`, which runs a node or the observer in Docker. |
| [`chord.kdl`](chord.kdl) | laptop | Zellij layout: an observer pane and 12 node panes, each an SSH shell. |
| [`chord-local.kdl`](chord-local.kdl) | laptop | The same layout with 8 local shells, for rehearsing without AWS. |

`chord` passes its arguments to the node unchanged, so it takes the
assignment's flags. It names each node's container `chord-<port>`, so a node
can be crashed with `docker kill chord-<port>`.

## One-time AWS setup

These steps use an AWS Academy Learner Lab. Start the lab and open the console
from the lab page.

1. **Region and key:** use **us-east-1** for every step. On the lab page, open
   **AWS Details**, then **Download PEM**, and save `labsuser.pem` as
   `~/.ssh/labsuser.pem` with `chmod 600`. It is the private key of the lab's
   `vockey` key pair.
2. **Security group:** create `chord-sg` in the default VPC with:
   - Inbound: SSH, port 22, source *My IP*. Add another rule like this for
     each network you work from, such as campus.
   - Inbound: Custom TCP, ports `4170-4179`, source `chord-sg` itself. Create
     the group first, then edit its inbound rules to select it.
   - Outbound: All traffic to `0.0.0.0/0`. Nodes connect out to each other,
     and installing Docker needs internet access.
3. **Instances:** launch three instances at once: Amazon Linux 2023,
   64-bit (x86), `t3.micro`, key pair `vockey`, default VPC, public IP
   enabled, security group `chord-sg`. Rename them `chord-a`, `chord-b`
   and `chord-c`.
4. **SSH aliases:** add this to `~/.ssh/config` on the laptop and
   `chmod 600` it:

   ```
   Host chord-a
       HostName <public IP of chord-a>
       HostKeyAlias chord-a
   Host chord-b
       HostName <public IP of chord-b>
       HostKeyAlias chord-b
   Host chord-c
       HostName <public IP of chord-c>
       HostKeyAlias chord-c
   Host chord-*
       User ec2-user
       IdentityFile ~/.ssh/labsuser.pem
       StrictHostKeyChecking accept-new
   ```

   `HostKeyAlias` stores each host key under the alias rather than the IP,
   so a new public IP does not trigger host key prompts.
   Check with `for h in chord-a chord-b chord-c; do ssh "$h" hostname; done`.
5. **Docker:** install and start it on all instances:

   ```sh
   for h in chord-a chord-b chord-c; do
     ssh "$h" 'sudo dnf install -y -q docker && sudo systemctl enable --now docker && sudo usermod -aG docker ec2-user'
   done
   ```

   Each `ssh` is a new login, so later connections can use `docker` without
   `sudo`.
6. **Private IPs in the layout:** the pane titles in [`chord.kdl`](chord.kdl)
   show each instance's private IP. If you launch new instances, update them
   with the addresses `ship.sh` prints.

### Each lab session

The lab stops the instances when a session ends and starts them again in the
next one. Their disks, the image and the `chord` command are kept, and so are
their private IPs. Their public IPs change, so update the three `HostName`
lines in `~/.ssh/config`. The instance list shows the new addresses.

## Deploy

From the repository root, with Docker running on the laptop:

```sh
labs/lab3/deploy/ship.sh chord-a chord-b chord-c
```

It finishes by printing each instance's private IP. Rerun it after code
changes, after stopping all nodes (see [Reset](#reset)). Running containers
keep using the old image until they are restarted.

## Demo commands

The examples use these private IPs. Replace them with yours.

| Instance | Private IP |
|---|---|
| `chord-a` | `172.31.26.160` |
| `chord-b` | `172.31.26.222` |
| `chord-c` | `172.31.22.39` |

### Open the layout

```sh
zellij --layout labs/lab3/deploy/chord.kdl
```

Each pane title shows a suggested port and the instance's private IP, for
example `b:4171 · 172.31.26.222`. Move between panes with **Alt+arrow keys**
or by clicking.

### Start the ring

In the first pane, `a:4170`, create the ring. Leave out `--ja` and `--jp`:

```sh
chord -a 172.31.26.160 -p 4170 --ts 1000 --tff 300 --tcp 1000 -r 4
```

In every other node pane, join through any node that is already running. Use
the pane's own IP for `-a` and the pane's port for `-p`:

```sh
chord -a 172.31.26.222 -p 4171 --ja 172.31.26.160 --jp 4170 --ts 1000 --tff 300 --tcp 1000 -r 4
```

Start the observer in the observer pane once at least one node runs:

```sh
chord observe 172.31.26.160:4170
```

The observer keeps working if that node later dies, because it remembers the
other nodes it has seen.

### Use the ring

At any node's `chord>` prompt:

```
StoreFile samples/pg-grimm.txt
Lookup pg-grimm.txt
PrintState
PrintState --head 5
```

The image includes the sample files under `samples/`. Toggle full screen for
the focused pane with **Ctrl+p** then **f** to read `PrintState`.

### Crash and restart nodes

Crash a node with no clean shutdown. Open a temporary pane with **Alt+n**,
run one of these, and close the pane with **Ctrl+d**:

```sh
ssh chord-b docker kill chord-4171      # from the laptop
docker kill chord-4171                  # or from a shell on that instance
```

`Exit` at a node's prompt stops it cleanly instead.

Restart a node in its own pane: press **up-arrow** to recall its command, then
make sure `--ja` and `--jp` point to a node that is still running. Check the
observer for live nodes. Do not restart a node without `--ja`/`--jp`, even the
first one, while the ring exists. It would create a second, separate ring.

Kill at most 3 nodes (`-r` minus 1) at a time, then wait a few seconds before
killing more. Each node then keeps at least one live successor.

### Reset

Stop every node and observer on all instances:

```sh
for h in chord-a chord-b chord-c; do ssh "$h" 'docker ps -q --filter ancestor=chord-node | xargs -r docker kill'; done
```

Leave Zellij with **Ctrl+q**. Quitting Zellij closes the SSH sessions but
does not stop running nodes, so run the reset command as well.

### Troubleshooting

- **`The container name "/chord-4171" is already in use`:** a node from an
  earlier session is still running on that port. Run `docker kill chord-4171`
  and start it again.
- **A join fails:** the node in `--ja`/`--jp` is not running. Pick another
  node from the observer.
- **`bind: cannot assign requested address`:** `-a` is not this instance's
  private IP. Check the pane title.
- **SSH hangs:** your network changed. Update the SSH rule in `chord-sg` to
  *My IP*.

## Test locally first

Use Docker Engine rather than Docker Desktop. Docker Desktop runs containers
in a VM, so its host network is not the laptop's network.

```sh
docker build -t chord-node labs/lab3
zellij --layout labs/lab3/deploy/chord-local.kdl
```

Open the layout from the repository root. Its panes have the `chord` command
loaded. Use the commands above with `127.0.0.1` for every address and ports
4170-4177. In a plain terminal, run `source labs/lab3/deploy/chord.bash`
first.

Stop the instances when you are not using them. Running instances use the
Learner Lab budget.
