"""Foreground lab reservation, setup and teardown for gates.sh."""

import errno
import hashlib
import os
from pathlib import Path
import re
import signal
import socket
import subprocess
import sys
import tempfile
import time
import uuid


def reserve(name):
    # Linux abstract Unix sockets are shared across worktrees. Binding takes
    # the lock atomically, without a listener, a file or stale PID cleanup.
    lock = socket.socket(socket.AF_UNIX)
    try:
        lock.bind("\0fvpn-netlab-" + name)
        return lock
    except OSError as exc:
        lock.close()
        if exc.errno != errno.EADDRINUSE:
            raise
        return None


def acquire_slot():
    wait = int(os.getenv("FVPN_LAB_SLOT_WAIT_SECONDS", "300"))
    if not 0 <= wait <= 300:
        raise SystemExit("lab slot wait must be between 0 and 300 seconds")
    deadline = time.monotonic() + wait
    while True:
        for index in range(2):
            slot = reserve(f"slot-{index}")
            if slot is not None:
                return slot
        remaining = deadline - time.monotonic()
        if remaining <= 0:
            raise SystemExit("timed out waiting for one of two lab slots")
        time.sleep(min(1, remaining))


def run(*args):
    subprocess.run(args, check=True)


def docker_id(value):
    if not re.fullmatch("[0-9a-f]{64}", value):
        raise SystemExit("Docker did not return a full object ID")
    return value


def campaign(prefix, mode, scratch):
    os.environ.update(TMPDIR=str(scratch), GOTMPDIR=str(scratch))
    tag = uuid.uuid4().hex
    lab = f"{prefix}:lab-{tag}"
    real = f"{prefix}:real-{tag}"
    cidfile = scratch / "container.id"
    cid = None
    network = None
    images = []
    try:
        if mode == "lab":
            binary = scratch / "fvpn-netlab"
            run("make", "-f", "mk/netlab.mk", "netlab-build", f"NETLAB_BIN={binary}")
        else:
            binary = scratch / "agent.test"
            run("go", "test", "-c", "-o", binary, "./node/agent")
        run("docker", "build", "-t", lab, "tests/netlab")
        images.append(lab)
        if mode == "lab":
            network = docker_id(subprocess.check_output(
                ["docker", "network", "create", f"{prefix}-dns-{tag}"], text=True).strip())
            options = ["--network", network, "--cap-add", "NET_ADMIN", "--cap-add", "SYS_TIME", lab]
        else:
            run("docker", "build", "--build-arg", "LAB_IMAGE=" + lab,
                "-f", "tests/netlab/netbird.Dockerfile", "-t", real, "tests/netlab")
            images.append(real)
            options = ["--network", "none", "--hostname", prefix, real]

        # Both modes keep privileged scratch inside the container's disk overlay.
        # Acquire the ID exactly once, even if creation succeeds but starting
        # fails. A name conflict gives us no ID and no right to remove anything.
        try:
            run("docker", "run", "-d", "--name", prefix, "--cidfile", cidfile,
                "--privileged", "-v", f"{Path.cwd()}:/work:ro", *options)
        finally:
            if cidfile.is_file():
                cid = docker_id(cidfile.read_text().strip())
        if cid is None:
            raise SystemExit("Docker did not provide the container ID")
        if mode == "lab":
            run("docker", "cp", binary, cid + ":/usr/local/bin/fvpn-netlab")
            run("docker", "exec", cid, "bash", "/work/tests/netlab/scripts/topology.sh")
            run("make", "-f", "mk/netlab.mk", "netlab-run", "FVPN_LAB_PREFIX=" + cid)
        else:
            run("docker", "exec", cid, "python3", "/work/tests/netlab/scripts/real_netbird.py")
            run("docker", "cp", binary, cid + ":/agent.test")
            run("docker", "exec", "-e", "FVPN_REAL_NETBIRD=1", "-e", "TMPDIR=/scratch",
                "-e", "GOMAXPROCS=4", cid, "/agent.test", "-test.run",
                "^TestD096_RealNetBird$", "-test.v", "-test.timeout=4m")
    finally:
        if cid:
            subprocess.run(["docker", "rm", "-fv", cid])
        if network:
            subprocess.run(["docker", "network", "rm", network])
        if images:
            subprocess.run(["docker", "rmi", *reversed(images)])


def main(mode):
    task = os.getenv("FVPN_TASK_ID") or "w1-netlab"
    prefix = os.getenv("FVPN_LAB_PREFIX") or f"fvpn-{task}-real"
    if not re.fullmatch("[a-z0-9][a-z0-9-]*", task) or not re.fullmatch(
            f"fvpn-{task}-[a-z0-9][a-z0-9-]*", prefix):
        raise SystemExit("requires an isolated fvpn-<task-id>-<lab> prefix")
    owner = reserve("prefix-" + hashlib.sha256(prefix.encode()).hexdigest())
    if owner is None:
        raise SystemExit("lab prefix is already in use")
    with owner, acquire_slot():
        base = Path.cwd() / ".agent/tmp"
        base.mkdir(parents=True, exist_ok=True)
        with tempfile.TemporaryDirectory(dir=base, prefix="netlab-") as tmp:
            campaign(prefix, mode, Path(tmp))


def terminate(signum, _frame):
    raise SystemExit(128 + signum)


if __name__ == "__main__":
    # Run the same teardown on foreground cancellation as on command failure.
    signal.signal(signal.SIGTERM, terminate)
    signal.signal(signal.SIGHUP, terminate)
    try:
        main(sys.argv[1])
    except subprocess.CalledProcessError as error:
        sys.exit(error.returncode)
