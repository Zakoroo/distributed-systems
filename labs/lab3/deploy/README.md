# Running Chord on AWS EC2

Nine Chord nodes run in Docker on three EC2 instances (`chord-a`, `chord-b`,
`chord-c`), three per instance, plus an observer. Run laptop commands from
the repository root. Chord addresses are the instances' **private** IPs.

| Instance | Private IP |
|---|---|
| `chord-a` | `172.31.26.160` |
| `chord-b` | `172.31.26.222` |
| `chord-c` | `172.31.22.39` |

## One-time setup

In the AWS console (Learner Lab, `us-east-1`):

- Save the lab's `labsuser.pem` as `~/.ssh/labsuser.pem` (`chmod 600`).
- Security group `chord-sg`:
  - inbound SSH 22 from *My IP*;
  - inbound TCP `4170-4179` from `chord-sg`;
  - outbound all traffic.
- Launch three `t3.micro` instances: Amazon Linux 2023 x86, key `vockey`,
  public IP, group `chord-sg`.

`~/.ssh/config` on the laptop:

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

```sh
# Install Docker on all instances
for h in chord-a chord-b chord-c; do ssh "$h" 'sudo dnf install -y -q docker && sudo systemctl enable --now docker && sudo usermod -aG docker ec2-user'; done
```

## Each lab session

- Start the instances if they are stopped.
- Copy the new public IPs into the `HostName` lines of `~/.ssh/config`.
- If SSH times out, set the `chord-sg` SSH rule to *My IP* again.

```sh
# Check SSH to all instances
for h in chord-a chord-b chord-c; do ssh "$h" hostname; done
```

## Deploy

```sh
# Stop all nodes on all instances
for h in chord-a chord-b chord-c; do ssh "$h" 'docker ps -q --filter ancestor=chord-node | xargs -r docker kill'; done

# Build the image and install it with the chord command; prints private IPs
labs/lab3/deploy/ship.sh chord-a chord-b chord-c
```

Redeploy after every code change. Old and new builds should not share a ring.

## Demo

```sh
# Open the layout (observer + 9 SSH panes)
zellij --layout labs/lab3/deploy/chord.kdl

# Create the ring (pane a:4170)
chord -a 172.31.26.160 -p 4170 --ts 1000 --tff 300 --tcp 1000 -r 4

# Join the ring (other panes: own IP and port, --ja/--jp of a live node)
chord -a 172.31.26.160 -p 4171 --ja 172.31.26.160 --jp 4170 --ts 1000 --tff 300 --tcp 1000 -r 4
chord -a 172.31.26.222 -p 4171 --ja 172.31.26.160 --jp 4170 --ts 1000 --tff 300 --tcp 1000 -r 4
chord -a 172.31.22.39  -p 4171 --ja 172.31.26.160 --jp 4170 --ts 1000 --tff 300 --tcp 1000 -r 4

# Watch the ring (observer pane)
chord observe 172.31.26.160:4170
```

```
# Store, find, and inspect (at a chord> prompt)
StoreFile samples/pg-grimm.txt
Lookup pg-grimm.txt
PrintState --head 5

# Stop a node cleanly
Exit
```

```sh
# Crash a node (from the laptop, e.g. in a new pane: Alt+n)
ssh chord-b docker kill chord-4171

# Restart a node (its own pane: up-arrow, then point --ja/--jp at a live node)
chord -a 172.31.26.222 -p 4171 --ja 172.31.22.39 --jp 4170 --ts 1000 --tff 300 --tcp 1000 -r 4

# Fix "container name already in use"
docker kill chord-4171
```

- Kill at most 3 nodes (`-r` minus 1) at a time.
- Always restart with `--ja/--jp`; without them a node starts a separate ring.
- Zellij: **Alt+arrows** move, **Ctrl+p f** full screen, **Ctrl+q** quit.
  Quitting does not stop nodes; use the stop command from [Deploy](#deploy).

```sh
# Find an instance's private IP
ssh chord-a 'ip -4 route get 1.1.1.1' | awk '{for (i = 1; i < NF; i++) if ($i == "src") print $(i+1)}'
```

Stop the instances after use to save the lab budget.

## Test locally

Use Docker Engine, not Docker Desktop. Use `127.0.0.1` and ports 4170-4178.

```sh
# Build the image
docker build -t chord-node labs/lab3

# Open the local layout (observer + 9 shells)
zellij --layout labs/lab3/deploy/chord-local.kdl

# Load the chord command in any other terminal
source labs/lab3/deploy/chord.bash
```
