# Defines the `chord` command for starting nodes in Docker. ship.sh installs
# this file on each instance and loads it from ~/.bashrc. To use it on your
# own machine, run: source labs/lab3/deploy/chord.bash
#
#   chord -a <ip> -p <port> [--ja <ip> --jp <port>] [other node flags]
#   chord observe <ip>:<port>
#
# All arguments go to the node unchanged. The container uses host networking,
# so the node binds to the machine's own address. A node's container is named
# chord-<port>, so it can be crashed with: docker kill chord-<port>
chord() {
	local port='' prev='' arg
	for arg in "$@"; do
		if [[ $prev == -p || $prev == --port ]]; then
			port=$arg
		fi
		prev=$arg
	done
	docker run -it --rm --network host ${port:+--name "chord-$port"} chord-node "$@"
}
