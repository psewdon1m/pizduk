#!/usr/bin/env python3
"""Exercise the installed pk TUI inside a disposable Linux container."""

import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile

from pty_terminal import DOWN, ENTER, ESC, UP, Terminal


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

    with Terminal(pk, ["tui"], dict(terminal_env, COLORTERM="truecolor")) as ui:
        frame = ui.expect("Inspect, issue, copy and delete TLS certificates.")
        for rgb in (b"97;175;239", b"255;255;255"):
            assert rgb in frame or rgb.replace(b";", b":") in frame, frame
        ui.key(ESC)
        print("TUI white text and blue selection verified in a color terminal.")

    with Terminal(pk, ["tui"], env) as ui:
        ui.expect("Pizduk / Command groups")
        ui.expect("Inspect, issue, copy and delete TLS certificates.")
        ui.key(DOWN)
        ui.expect("Set up or restore the Micro editor and the Kali-style Bash prompt.")
        ui.key(UP)
        ui.key(DOWN, 6)
        ui.key(ENTER)
        ui.expect("version")
        ui.key(DOWN, 5)
        ui.expect("Show Pizduk version")
        ui.key(ENTER)
        ui.expect("Protocol version: 1")
        print("TUI Service → Version verified.")

        ui.key(ESC, 2)
        ui.key(UP, 4)
        ui.key(ENTER)
        ui.expect("logs")
        ui.key(DOWN, 4)
        ui.key(ENTER)
        ui.expect("Run docker", "Elapsed")
        ui.expect("fixture docker info")
        print("TUI execution stage and result verified.")

        ui.key(ESC, 2)
        ui.key(DOWN, 3)
        ui.key(ENTER)
        ui.expect("Lists regular files in /etc/nginx/sites-available")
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
        ui.key(DOWN)
        ui.expect("Reboot the server")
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
