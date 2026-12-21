#!/usr/bin/env python3
"""Verify SSH access management against a dedicated OpenSSH daemon in Docker."""

import json
import os
from pathlib import Path
import pwd
import select
import shutil
import signal
import socket
import stat
import subprocess
import tempfile
import time

from pty_terminal import DOWN, ENTER, ESC, Terminal


def run(*args, **kwargs):
    return subprocess.run(args, check=True, text=True, timeout=15, **kwargs)


def wait_for_ssh():
    for _ in range(50):
        try:
            with socket.create_connection(("127.0.0.1", 49220), timeout=0.2) as connection:
                if connection.recv(80).startswith(b"SSH-"):
                    return
        except OSError:
            time.sleep(0.1)
    raise AssertionError("The test sshd did not start")


def put_authorized(path, contents):
    account = pwd.getpwnam(path.parts[2])
    path.parent.mkdir(exist_ok=True, mode=0o700)
    os.chown(path.parent, account.pw_uid, account.pw_gid)
    path.write_text(contents)
    path.chmod(0o600)
    os.chown(path, account.pw_uid, account.pw_gid)


def system_menu(ui):
    ui.expect("Command groups")
    ui.key(DOWN, 7)
    ui.key(ENTER)
    ui.expect("ssh password off")
    ui.key(DOWN, 2)
    ui.key(ENTER)
    ui.expect("Type yes to continue")


assert Path("/.dockerenv").exists(), "Run this test in the release test container"
pk = shutil.which("pk")
assert pk, "Install the Pizduk package first"
with tempfile.TemporaryDirectory(prefix="pizduk-ssh-") as tmp:
    root = Path(tmp)
    env = dict(os.environ, NO_COLOR="1", TERM="xterm-256color", PATH=f"{root}:{os.environ['PATH']}")
    for name in ("config_dir", "data_dir", "log_dir"):
        env["PIZDUK_" + name.upper()] = str(root / name)

    admin, ordinary, limited = "pizduk-admin", "pizduk-user", "pizduk-limited"
    for user in (admin, ordinary, limited):
        run("useradd", "-m", "-s", "/bin/bash", user)
        run("chpasswd", input=f"{user}:fixture-passphrase-123\n")
    run("usermod", "-aG", "sudo", admin)
    sudoers = Path("/etc/sudoers.d/99-pizduk-smoke")
    sudoers.write_text(f"{limited} ALL=(root) NOPASSWD: /usr/bin/id\n")
    sudoers.chmod(0o440)

    config = Path("/etc/ssh/sshd_config")
    included = Path("/etc/ssh/sshd_config.d/99-pizduk-smoke.conf")
    include_original = "PasswordAuthentication yes\n"
    included.write_text(include_original)
    original = (
        f"Include {included}\nPort 49220\nListenAddress 127.0.0.1\n"
        "PasswordAuthentication yes\nKbdInteractiveAuthentication yes\nUsePAM yes\n"
        "PubkeyAuthentication yes\nPermitRootLogin no\n"
        "AuthorizedKeysFile .ssh/authorized_keys .ssh/existing_keys\n"
        f"AllowUsers {admin} {ordinary} {limited}\n"
    )
    config.write_text(original)
    Path("/run/sshd").mkdir(exist_ok=True)
    run("ssh-keygen", "-A")
    for key in ("admin", "added", "ordinary"):
        run("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", str(root / key))
    admin_key = (root / "admin.pub").read_text()
    added_key = (root / "added.pub").read_text()
    ordinary_key = (root / "ordinary.pub").read_text()

    with (root / "sshd.log").open("w+") as log:
        daemon = subprocess.Popen(["/usr/sbin/sshd", "-D"], stderr=log)
        try:
            wait_for_ssh()
            controller = root / "systemctl"
            controller.write_text(
                "#!/bin/sh\nset -eu\n"
                f"case \"$1\" in\n"
                f"show) printf '%s\\n' 'MainPID={daemon.pid}' "
                "'ExecStart={ path=/usr/sbin/sshd ; argv[]=/usr/sbin/sshd -D $SSHD_OPTS ; }' ;;\n"
                f"is-active) kill -0 {daemon.pid} ;;\n"
                f"reload) if [ -e '{root}/fail-reload' ]; then rm '{root}/fail-reload'; exit 1; fi; "
                f"kill -HUP {daemon.pid} ;;\n"
                "*) exit 1 ;;\nesac\n"
            )
            controller.chmod(0o755)

            with Terminal(pk, ["usr", "add", "ssh"], env) as ui:
                ui.expect("Choose a local user:")
                ui.expect("Choose an option")
                ui.key((ordinary + "\n").encode())
                ui.expect("Paste one OpenSSH public key:")
                ui.key(ordinary_key.encode())
                ui.expect("SSH authorized_keys updated")
            ordinary_file = Path(f"/home/{ordinary}/.ssh/authorized_keys")
            assert ordinary_file.read_text() == ordinary_key
            assert ordinary_file.stat().st_uid == pwd.getpwnam(ordinary).pw_uid
            assert stat.S_IMODE(ordinary_file.stat().st_mode) == 0o600
            assert stat.S_IMODE(ordinary_file.parent.stat().st_mode) == 0o700
            assert "already authorized" in run(
                pk, "users", "add", "ssh", ordinary, ordinary_key.replace("\n", " another comment"),
                env=env, capture_output=True,
            ).stdout
            invalid = subprocess.run(
                [pk, "usr", "add", "ssh", ordinary, "broken-key"], env=env, capture_output=True, text=True,
            )
            assert invalid.returncode != 0 and "SSH_PUBLIC_KEY_INVALID" in invalid.stdout
            assert ordinary_file.read_text() == ordinary_key
            previous = ordinary_file.with_name("saved")
            ordinary_file.rename(previous)
            ordinary_file.symlink_to(previous)
            unsafe = subprocess.run(
                [pk, "usr", "add", "ssh", ordinary, added_key], env=env, capture_output=True, text=True,
            )
            assert unsafe.returncode != 0 and "SSH_KEY_WRITE_FAILED" in unsafe.stdout
            assert previous.read_text() == ordinary_key
            previous.replace(ordinary_file)
            with Terminal(pk, ["sys", "ssh", "password", "off"], env, exit_code=5) as ui:
                ui.expect("Continue? Type yes:")
                ui.key(b"yes\n")
                ui.expect("SSH_ADMIN_KEY_REQUIRED")
            assert config.read_text() == original
            print("CLI SSH key selection, duplicate validation and non-admin lockout guard verified.")

            with Terminal(pk, ["tui"], env) as ui:
                ui.expect("Command groups")
                ui.key(DOWN, 8)
                ui.key(ENTER)
                ui.expect("add ssh")
                ui.key(DOWN)
                ui.key(ENTER)
                ui.expect("Choose a local user:")
                ui.expect(admin)
                ui.key(ENTER)
                ui.expect("Paste one OpenSSH public key:")
                ui.key(added_key.strip().encode())
                ui.key(ENTER)
                ui.expect("SSH authorized_keys updated")
                ui.key(ESC)
                ui.key(DOWN, 3)
                ui.key(ENTER)
                ui.expect("Local user access", "Sudo", admin)
                ui.key(ESC, 3)
            added_file = Path(f"/home/{admin}/.ssh/authorized_keys")
            assert added_file.read_text() == added_key
            added_file.unlink()
            put_authorized(added_file.with_name("existing_keys"), admin_key)
            existing = added_file.with_name("existing_keys")
            os.chown(existing, 0, 0)
            with Terminal(pk, ["sys", "ssh", "password", "off"], env, exit_code=5) as ui:
                ui.expect("Continue? Type yes:")
                ui.key(b"yes\n")
                ui.expect("SSH_ADMIN_KEY_REQUIRED")
            assert config.read_text() == original
            put_authorized(existing, admin_key)
            info = json.loads(run(pk, "machine", input='{"action":"user.status"}', env=env, capture_output=True).stdout)
            users = {row["username"]: row for row in info["data"]["users"]}
            assert users["root"]["root"] and users["root"]["ssh"] == "blocked", users["root"]
            assert users[admin]["sudo"] == "admin" and "key" in users[admin]["ssh"], users[admin]
            assert users[limited]["sudo"] == "limited", users[limited]
            assert users[ordinary]["sudo"] == "none" and "key" in users[ordinary]["ssh"], users[ordinary]
            assert admin in run(pk, "users", "status", env=env, capture_output=True).stdout
            print("TUI add key and CLI, TUI and JSON user status verified.")

            included.write_text(include_original + f"Match User {admin}\n    PasswordAuthentication yes\n")
            with Terminal(pk, ["sys", "ssh", "password", "off"], env, exit_code=5) as ui:
                ui.expect("Continue? Type yes:")
                ui.key(b"yes\n")
                ui.expect("SSH_CONFIG_UNSUPPORTED")
            assert config.read_text() == original
            included.write_text(include_original)
            with Terminal(pk, ["sys", "ssh", "password", "off"], env, exit_code=6) as ui:
                ui.expect("Continue? Type yes:")
                ui.key(b"no\n")
                ui.expect("Operation cancelled.")
            assert config.read_text() == original
            (root / "fail-reload").touch()
            with Terminal(pk, ["sys", "ssh", "password", "off"], env, exit_code=14) as ui:
                ui.expect("Continue? Type yes:")
                ui.key(b"yes\n")
                ui.expect("Previous configuration restored.")
            assert config.read_text() == original
            print("CLI SSH password change cancellation and rollback verified.")

            settings = ("ssh", "-F", "/dev/null", "-o", "ConnectTimeout=5", "-o", "StrictHostKeyChecking=no",
                        "-o", "UserKnownHostsFile=/dev/null", "-p", "49220")
            key_login = (*settings, "-o", "BatchMode=yes", "-o", "IdentitiesOnly=yes", "-i", str(root / "admin"), f"{admin}@127.0.0.1")
            askpass = root / "askpass"
            askpass.write_text("#!/bin/sh\nprintf '%s\\n' 'fixture-passphrase-123'\n")
            askpass.chmod(0o700)
            password_env = dict(env, SSH_ASKPASS=str(askpass), SSH_ASKPASS_REQUIRE="force")
            password_login = (*settings, "-o", "PreferredAuthentications=password", "-o", "NumberOfPasswordPrompts=1",
                              f"{admin}@127.0.0.1", "true")
            wait_for_ssh()
            run(*password_login, env=password_env, capture_output=True)

            with subprocess.Popen([*key_login, "cat"], stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=log) as session:
                try:
                    for marker in (b"before\n", b"after\n"):
                        if marker == b"after\n":
                            with Terminal(pk, ["tui"], env) as ui:
                                system_menu(ui)
                                ui.key(b"yes")
                                ui.key(ENTER)
                                ui.expect("SSH password and keyboard-interactive authentication disabled")
                                ui.key(ESC, 3)
                        session.stdin.write(marker)
                        session.stdin.flush()
                        assert select.select([session.stdout], [], [], 5)[0] and session.stdout.readline() == marker
                finally:
                    session.stdin.close()
            wait_for_ssh()
            current = run("/usr/sbin/sshd", "-T", capture_output=True).stdout.splitlines()
            assert "passwordauthentication no" in current and "kbdinteractiveauthentication no" in current
            assert included.read_text() == include_original
            assert subprocess.run(password_login, env=password_env, capture_output=True, timeout=10).returncode == 255
            run(*key_login, "true", capture_output=True)
            with Terminal(pk, ["sys", "ssh", "password", "off"], env) as ui:
                ui.expect("Continue? Type yes:")
                ui.key(b"yes\n")
                ui.expect("already disabled")
            print("TUI SSH password shutdown, retained session, new key login and rejected password login verified.")
        finally:
            if daemon.poll() is None:
                daemon.send_signal(signal.SIGTERM)
                daemon.wait(timeout=5)
