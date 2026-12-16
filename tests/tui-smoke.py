#!/usr/bin/env python3
"""Exercise the installed pk TUI inside a disposable Linux container."""

import fcntl
import json
import os
from pathlib import Path
import pty
import select
import shutil
import signal
import struct
import subprocess
import tempfile
import termios
import time

UP, DOWN, ENTER, ESC = b"\x1b[A", b"\x1b[B", b"\r", b"\x1b"


class Terminal:
    def __init__(self, binary, args, env):
        self.pid, self.fd = pty.fork()
        if self.pid == 0:
            fcntl.ioctl(0, termios.TIOCSWINSZ, struct.pack("HHHH", 26, 92, 0, 0))
            os.execve(binary, [binary, *args], env)
        self.output = b""

    def __enter__(self):
        return self

    def __exit__(self, exc_type, *_):
        try:
            deadline = time.monotonic() + 2
            while time.monotonic() < deadline:
                pid, status = os.waitpid(self.pid, os.WNOHANG)
                if pid:
                    if exc_type is None:
                        assert status == 0, status
                    return
                time.sleep(0.05)
            os.kill(self.pid, signal.SIGKILL)
            os.waitpid(self.pid, 0)
            if exc_type is None:
                raise AssertionError("TUI did not exit")
        finally:
            os.close(self.fd)

    def expect(self, text):
        target = text.encode()
        deadline = time.monotonic() + 10
        while target not in self.output:
            if time.monotonic() >= deadline:
                raise AssertionError(f"Missing {text!r} in {self.output[-4000:]!r}")
            if select.select([self.fd], [], [], 0.15)[0]:
                self.output += os.read(self.fd, 8192)
        end = self.output.index(target) + len(target)
        seen, self.output = self.output[:end], self.output[end:]
        return seen

    def key(self, keys, count=1):
        for _ in range(count):
            os.write(self.fd, keys)
            time.sleep(0.14)


with tempfile.TemporaryDirectory(prefix="pizduk-tui-smoke-") as directory:
    root = Path(directory)
    configs = root / "etc/nginx/sites-available"
    configs.mkdir(parents=True)
    for name in ("alpha.conf", "beta.conf"):
        (configs / name).write_text("original\n")
    for name, body in {
        "docker": "sleep 1.5\nprintf 'fixture docker info\\n'\n",
        "editor": (
            'printf "Fixture editor %s\\n" "${1##*/}"\n'
            'IFS= read -r answer\ntest "$answer" = done\nprintf "edited\\n" >> "$1"\n'
        ),
        "systemctl": 'printf "%s\\n" "$*" >> "$PIZDUK_HOST_ROOT/systemctl-calls"\nexit 1\n',
    }.items():
        path = root / name
        path.write_text("#!/bin/sh\nset -eu\n" + body)
        path.chmod(0o755)

    pk = shutil.which("pk")
    assert pk, "Package did not install pk"
    env = dict(
        os.environ, TERM="xterm-256color", NO_COLOR="1", PATH=f"{root}:{os.environ['PATH']}",
        PIZDUK_HOST_ROOT=str(root), PIZDUK_DATA_DIR=str(root / "data"),
        PIZDUK_CONFIG_DIR=str(root / "config"), PIZDUK_LOG_DIR=str(root / "logs"),
    )
    nonterminal = subprocess.run([pk, "tui"], input="", capture_output=True, text=True, env=env)
    assert nonterminal.returncode == 5 and "interactive terminal" in nonterminal.stderr, nonterminal
    terminal_env = env.copy()
    terminal_env.pop("NO_COLOR")
    with Terminal(pk, ["--version"], terminal_env) as ui:
        assert ui.expect("Pizduk ") == b"Pizduk ", "Plain CLI emitted terminal setup bytes"
    machine = subprocess.run(
        [pk, "machine"], input='{"action":"meta.version"}', text=True,
        capture_output=True, check=True, env=terminal_env,
    )
    assert not machine.stderr and json.loads(machine.stdout)["status"] == "success", machine
    print("Plain CLI and machine output verified.")

    with Terminal(pk, ["tui"], env) as ui:
        ui.expect("Command groups")
        ui.key(DOWN)
        ui.key(UP)
        ui.key(DOWN, 6)
        ui.key(ENTER)
        ui.expect("version")
        ui.key(DOWN, 5)
        ui.key(ENTER)
        ui.expect("Protocol version: 1")
        print("TUI Service → Version verified.")

        ui.key(ESC, 2)
        ui.key(UP, 4)
        ui.key(ENTER)
        ui.expect("logs")
        ui.key(DOWN, 4)
        ui.key(ENTER)
        ui.expect("Run docker")
        ui.expect("Elapsed")
        ui.expect("fixture docker info")
        print("TUI execution stage and result verified.")

        ui.key(ESC, 2)
        ui.key(DOWN, 3)
        ui.key(ENTER)
        ui.expect("Edit an Nginx site configuration")
        ui.key(ENTER)
        ui.expect("Config")
        ui.key(ENTER)
        ui.expect("beta.conf")
        ui.key(DOWN)
        ui.key(ENTER)
        ui.expect("Fixture editor beta.conf")
        ui.key(b"done\n")
        ui.expect("Nginx configuration updated")
        assert (configs / "beta.conf").read_text() == "original\nedited\n"
        assert (configs / "alpha.conf").read_text() == "original\n"
        print("TUI dynamic selection and editor handoff verified.")

        ui.key(ESC, 2)
        ui.key(DOWN, 2)
        ui.key(ENTER)
        ui.expect("Reboot the server")
        ui.key(DOWN)
        ui.key(ENTER)
        ui.expect("Type yes to continue")
        ui.key(ESC, 3)
        assert not (root / "systemctl-calls").exists()
        print("TUI high-risk cancellation verified.")

    with Terminal(pk, ["tui", "--test"], env) as ui:
        ui.expect("Test mode")
        ui.key(DOWN, 7)
        ui.key(ENTER)
        ui.expect("make_it_ready")
        ui.key(ENTER)
        ui.expect("[planned]")
        ui.key(ESC, 3)
        print("TUI dry-run mode verified.")
