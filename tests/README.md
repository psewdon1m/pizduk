# Tests

Go tests live next to the packages they validate.

Expected command:

```bash
go test ./...
```

Integration and e2e tests should be added with Ubuntu 22.04, 24.04 and 26.04 runners or containers.

The release workflow uses [Ubuntu test images](release-ubuntu.Dockerfile)
configured for the official APT archives over HTTPS. The runner provides the
CA bundle for the first APT operation in each minimal image. The Ubuntu 24.04
image prefers the previous UTC day's signed archive snapshot for package
versions. Official live mirrors can serve the selected version if the
snapshot download fails. [Ubuntu Snapshot Service](https://snapshot.ubuntu.com/)

The release workflow runs `final-migration-smoke.sh` in disposable Ubuntu
22.04, 24.04 and 26.04 containers against the exact built artifacts. The smoke
test checks fresh installation, the package replacement from published 1.4.0,
ordinary upgrades from published 1.5.0, 1.6.0, 1.7.0, 1.8.2 and 1.8.4, lock handoff,
preserved history and recovery state, JSON, update and repair. It exercises
the installed `pk` command, grouped help and the release-channel check against
a local manifest.
The Go suite also exercises the Xray name handoff and rollback with simulated
systemd, account and nftables adapters.

The release workflow runs `terminal-workspace-smoke.sh` against the exact
package on each supported Ubuntu version. The script takes the path to a built
Pizduk Debian package and runs as root in a disposable container. It exercises real APT,
`sudo`, editor alternatives, Bash startup and clipboard mode selection, and
restores both the root and ordinary test accounts.
On Ubuntu 24.04 or later, pass `--without-universe` after the package path to
exercise the temporary signed archive on an image with no configured Micro
candidate.

Before publication, `fail2ban-smoke.sh` exercises the installed `pk` command
against the real Fail2ban daemon on each supported Ubuntu version. It checks
the SSH profile, IPv4 and IPv6 ban handling, reload and approval for stopping
the service. The container uses a no-op ban action and a systemctl adapter.

Before publication, `tui-smoke.py` exercises the installed package through a
pseudoterminal on Ubuntu 24.04. It verifies the top bar, selection colors,
descriptions, navigation, execution stages, editor handoff, high-risk
cancellation and dry runs.

`ssh-access-smoke.py` runs the installed package against a separate OpenSSH
daemon on loopback. It checks user status, key enrollment through CLI and TUI,
the administrator guard, approval, rollback, a retained connection, and fresh
key and password login attempts after the change.

After publication, `public-release-smoke.sh` verifies a clean installation and
an update from the public 1.8.4 package through the published discovery channel.

