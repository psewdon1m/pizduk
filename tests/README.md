# Tests

Go tests live next to the packages they validate.

Expected command:

```bash
go test ./...
```

Integration and e2e tests should be added with Ubuntu 22.04, 24.04 and 26.04 runners or containers.

The release workflow runs `transition-smoke.sh` in disposable Ubuntu 22.04,
24.04 and 26.04 containers against the exact built artifacts. It checks fresh
installation, upgrade from the published 1.3.3 package, manifest and installer
integrity, preserved runtime state, both CLI names, JSON, update and repair.

