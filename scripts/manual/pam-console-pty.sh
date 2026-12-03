#!/bin/sh
# Run from the repository root on Linux with Go and Python 3.
# Uses a fresh pseudoterminal per trial and synthetic responses only.
set -eu
probe_dir=$(mktemp -d)
trap 'rm -rf "$probe_dir"' EXIT HUP INT TERM
go build -tags nopam -o "$probe_dir/probe" ./auth/testdata/terminalprobe
python3 - "$probe_dir/probe" <<'PY'
import os
import pty
import select
import signal
import subprocess
import sys
import termios
import time

for mode in ("success", "escape", "interrupt", "eof", "signal"):
    master, slave = pty.openpty()
    initial = termios.tcgetattr(slave)
    child = subprocess.Popen([sys.argv[1]], stdin=slave, stdout=slave, stderr=slave,
                             cwd=os.path.dirname(sys.argv[1]))
    output = bytearray()

    def wait_for(marker):
        deadline = time.monotonic() + 5
        while marker not in output:
            remaining = deadline - time.monotonic()
            if remaining <= 0 or not select.select([master], [], [], remaining)[0]:
                raise AssertionError(f"{mode}: timed out waiting for {marker!r}")
            output.extend(os.read(master, 4096))

    try:
        wait_for(b"Account: ")
        os.write(master, b"fixture-user\r")
        wait_for(b"Challenge: ")
        assert b"fixture-user" in output, "visible response was not echoed"
        assert not termios.tcgetattr(slave)[3] & termios.ECHO, "echo enabled at hidden prompt"
        os.write(master, b"fixture-secret")
        if mode == "signal":
            child.send_signal(signal.SIGTERM)
        else:
            os.write(master, {"success": b"\r", "escape": b"\x1b",
                              "interrupt": b"\x03", "eof": b"\x04"}[mode])
        wait_for(b"ACCEPTED" if mode == "success" else b"CANCELLED")
        assert child.wait(timeout=5) == 0, f"{mode}: probe failed"
        assert b"fixture-secret" not in output, f"{mode}: hidden response echoed"
        assert termios.tcgetattr(slave) == initial, f"{mode}: terminal state changed"
        print(f"isolated console {mode}: passed")
    finally:
        if child.poll() is None:
            child.kill()
            child.wait()
        os.close(master)
        os.close(slave)
PY
