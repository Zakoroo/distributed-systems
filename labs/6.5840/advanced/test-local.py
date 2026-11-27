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
    with socket.socket() as listener:
        listener.bind(("127.0.0.1", 0))
        return f"127.0.0.1:{listener.getsockname()[1]}"


def wait_for(path, text, timeout=25):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        if text in path.read_text():
            return
        time.sleep(0.05)
    logs = {log.name: log.read_text() for log in path.parent.glob("*.log")}
    raise AssertionError(f"Missing {text!r}. Logs: {logs}")


def run(coordinator_binary, worker_binary, plugin, case, speculate=False):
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
                env = {**os.environ, "MR_MODE": "distributed", **settings}
                process = subprocess.Popen([binary, *args], stdout=log, stderr=log, env=env)
            processes.append(process)
            return process, log_path

        def coordinator():
            return start(
                "coordinator", coordinator_binary, input_file,
                MR_LISTEN=coordinator_address, MR_JOB_DIR=str(job), MR_REDUCE="8",
                MR_SPECULATE=str(speculate).lower(),
            )

        def worker(name, delay="0s"):
            listen = address()
            return start(
                name, worker_binary, plugin,
                MR_LISTEN=listen, MR_ADVERTISE=listen, MR_COORDINATOR=coordinator_address,
                MR_REDUCE_GROUP_DELAY=delay, MR_WORKER_DIR=str(root / name),
            )

        try:
            begin = time.monotonic()
            master, log = coordinator()
            slow_delay = "2ms" if case == "healthy" else "26ms"
            first, worker_log = worker("one", slow_delay)
            wait_for(log, "map 1/1")
            if case == "lost-map":
                first.kill()
                first.wait()
            elif case == "restart":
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
            for process in processes:
                if process.poll() is None:
                    process.kill()
                process.wait()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("coordinator", type=Path)
    parser.add_argument("worker", type=Path)
    parser.add_argument("plugin", type=Path)
    args = parser.parse_args()
    for case in ("lost-map", "restart", "healthy", "timeout-only", "speculation"):
        run(
            args.coordinator.resolve(), args.worker.resolve(), args.plugin.resolve(), case,
            speculate=case in ("healthy", "speculation"),
        )


if __name__ == "__main__":
    main()
