"""Run advanced MapReduce recovery and speculation checks on loopback."""

import argparse
from collections import Counter
from pathlib import Path
import os
import socket
import subprocess
import tempfile
import time


def address():
    """Ask the OS for a free loopback port for one lab process."""
    with socket.socket() as listener:
        listener.bind(("127.0.0.1", 0))
        return f"127.0.0.1:{listener.getsockname()[1]}"


def wait_for(path, text, timeout=25):
    """Wait for a log event and include all process logs on timeout."""
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        if text in path.read_text():
            return
        time.sleep(0.05)
    logs = {log.name: log.read_text() for log in path.parent.glob("*.log")}
    raise AssertionError(f"Missing {text!r}. Logs: {logs}")


def run(coordinator_binary, worker_binary, plugin, case):
    """Run one scenario with fresh state and verify the final word counts."""
    with tempfile.TemporaryDirectory(prefix="mradv-") as directory:
        root = Path(directory)
        input_file = root / "input.txt"
        # Alphabetic keys match the bundled word-count plugin's token rules.
        words = [
            "key" + chr(97 + n // 676) + chr(97 + n // 26 % 26) + chr(97 + n % 26)
            for n in range(2000)
        ]
        input_file.write_text(" ".join(words + words[:40]))
        coordinator_address = address()
        job = root / "job"
        processes = []

        def start(name, binary, *args, **settings):
            log_path = root / f"{name}.log"
            with log_path.open("ab") as log:
                env = {**os.environ, **settings}
                process = subprocess.Popen([binary, *args], stdout=log, stderr=log, env=env)
            processes.append(process)
            return process, log_path

        def coordinator(*inputs):
            if case == "healthy":
                return start(
                    "coordinator", coordinator_binary, "--listen", coordinator_address, *inputs,
                    MR_BIND_ADDRESS="invalid", MR_JOB_DIR=str(job),
                    MR_REDUCE_TASK_COUNT="8",
                )
            return start(
                "coordinator", coordinator_binary, *inputs,
                MR_BIND_ADDRESS=coordinator_address, MR_JOB_DIR=str(job), MR_REDUCE_TASK_COUNT="8",
            )

        def worker(name, delay="0s"):
            listen = address()
            if case == "healthy":
                return start(
                    name, worker_binary, "--coordinator", coordinator_address,
                    "--advertise", listen, "--listen", listen, plugin,
                    MR_BIND_ADDRESS="invalid", MR_COORDINATOR_ADDRESS="invalid",
                    MR_WORKER_ADVERTISED_ADDRESS="invalid",
                    MR_REDUCE_GROUP_DELAY=delay, MR_WORKER_DIR=str(root / name),
                )
            return start(
                name, worker_binary, plugin,
                MR_BIND_ADDRESS="" if case == "restart" else listen,
                MR_WORKER_ADVERTISED_ADDRESS=listen, MR_COORDINATOR_ADDRESS=coordinator_address,
                MR_REDUCE_GROUP_DELAY=delay, MR_WORKER_DIR=str(root / name),
            )

        try:
            begin = time.monotonic()
            master, log = coordinator(input_file)
            slow_delay = "2ms" if case == "healthy" else "26ms"
            first, worker_log = worker("one", slow_delay)
            wait_for(log, "map 1/1")
            if case == "lost-map":
                # The checkpoint names this mapper, but its HTTP server is gone.
                first.kill()
                first.wait()
            elif case == "restart":
                # Leave the worker and checkpoint in place while replacing the coordinator.
                time.sleep(0.4)
                master.kill()
                master.wait()
                wait_for(worker_log, "unreachable")
                master, log = coordinator()
                wait_for(log, "resumed job")
                wait_for(worker_log, "reconnected")
            else:
                time.sleep(0.2)
            second, _ = worker("two", "2ms" if case == "healthy" else "0s")
            wait_for(log, "reduce 8/8")
            elapsed = time.monotonic() - begin

            if case == "lost-map":
                wait_for(log, "scheduling recovery")
            elif case == "speculation":
                wait_for(log, "assigned speculative copy")
            elif case == "healthy":
                events = log.read_text()
                assert "assigned speculative copy" not in events
                assert "reassigned" not in events
            workers = [second] if case == "lost-map" else [first, second]
            for process in workers:
                assert process.wait(timeout=15) == 0

            lines = [
                line.split()
                for path in job.glob("mr-out-*")
                for line in path.read_text().splitlines()
            ]
            assert len(lines) == len(words)
            assert {word: int(count) for word, count in lines} == Counter(words + words[:40])
            print(f"{case}: {elapsed:.2f}s, output verified", flush=True)
        finally:
            # Stop any processes still running before removing the temporary directory.
            for process in processes:
                if process.poll() is None:
                    process.kill()
                process.wait()


def main():
    cases = ("lost-map", "restart", "healthy", "speculation")
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("coordinator", type=Path)
    parser.add_argument("worker", type=Path)
    parser.add_argument("plugin", type=Path)
    parser.add_argument("--case", choices=cases, action="append",
                        help="run a specific scenario (repeat for several, omit for all)")
    args = parser.parse_args()
    for case in args.case or cases:
        run(
            args.coordinator.resolve(), args.worker.resolve(), args.plugin.resolve(), case,
        )


if __name__ == "__main__":
    main()
