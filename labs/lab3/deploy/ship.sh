#!/usr/bin/env bash
# Build the Chord image on this machine and install it on each EC2 host,
# together with the chord command from chord.bash.
#
#   deploy/ship.sh <ssh-host>...     e.g. deploy/ship.sh chord-a chord-b chord-c
#
# Optional setting:
#   CHORD_PLATFORM (linux/amd64; use linux/arm64 for Graviton instances)
set -euo pipefail

(($# > 0)) || {
	echo "usage: $0 <ssh-host>..." >&2
	exit 2
}

DEPLOY_DIR=$(cd "$(dirname "$0")" && pwd)
LAB_DIR=$(dirname "$DEPLOY_DIR")
IMAGE=chord-node:latest
PLATFORM="${CHORD_PLATFORM:-linux/amd64}"

echo "Building $IMAGE for $PLATFORM"
docker build --platform "$PLATFORM" -t "$IMAGE" "$LAB_DIR"

summary=()
for host in "$@"; do
	echo "[$host] installing the chord command"
	scp -q "$DEPLOY_DIR/chord.bash" "$host:chord.bash"
	# Load chord.bash in every new shell, and remove files from the older
	# chord.sh setup if they are still there.
	ssh "$host" 'grep -qxF "source ~/chord.bash" .bashrc || echo "source ~/chord.bash" >> .bashrc
	             rm -f chord.sh chord.env'

	echo "[$host] loading image"
	docker save "$IMAGE" | gzip | ssh "$host" 'gunzip | docker load'

	# The source address of the default route is the instance's private IP.
	ip=$(ssh "$host" 'ip -4 route get 1.1.1.1' | awk '{ for (i = 1; i < NF; i++) if ($i == "src") { print $(i + 1); exit } }')
	summary+=("$host  $ip")
done

echo "Done. Private IPs to use in -a, --ja and observe:"
printf '  %s\n' "${summary[@]}"
