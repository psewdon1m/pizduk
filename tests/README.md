# Tests

Go tests live next to the packages they validate.

Expected command:

```bash
go test ./...
```

Integration and e2e tests should be added with Ubuntu 22.04, 24.04 and 26.04 runners or containers.

The release workflow runs `final-migration-smoke.sh` in disposable Ubuntu
22.04, 24.04 and 26.04 containers against the exact built artifacts. The smoke
test checks fresh installation, the package replacement from published 1.4.0,
an ordinary upgrade from published 1.5.0, lock handoff, preserved history and
recovery state, JSON, update and repair.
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

After publication, `public-release-smoke.sh` verifies a clean installation and
an update from the public 1.5.0 package through the published discovery channel.

