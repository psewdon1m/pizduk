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
lock handoff, preserved history and recovery state, JSON, update and repair.
The Go suite also exercises the Xray name handoff and rollback with simulated
systemd, account and nftables adapters.

