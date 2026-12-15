# Pizduk releases

The repository is `psewdon1m/pizduk`. Versioned release tags use
`pizduk-vMAJOR.MINOR.PATCH`. CI publishes a `pizduk_<version>_amd64.deb`,
its checksum, a sealed `install.sh` and `pizduk-release-manifest.json`.

1. Update the version in the Go entry point, bootstrap launcher, Makefile,
   Debian metadata, manifest template and [changelog](CHANGELOG.md).
2. Run `go test ./...`, `go vet ./...` and
   `GITHUB_REPOSITORY=psewdon1m/pizduk bash scripts/build-release.sh VERSION`.
3. Qualify the built package with `tests/final-migration-smoke.sh`,
   `tests/terminal-workspace-smoke.sh` and `tests/fail2ban-smoke.sh`. The release
   workflow runs all three on Ubuntu 22.04, 24.04 and 26.04.
4. Push the versioned tag. CI attests the artifacts and verifies that the
   public versioned assets match its build.
5. CI updates `pizduk-current/pizduk-release-manifest.json` after validating
   the versioned assets.
6. Verify a clean install and a public update from the previous release. Check the
   installed package name, version and preserved state.

The historical tags and versioned assets retain their original names. The
legacy discovery endpoint is frozen on 1.4.0 to preserve the upgrade path
from 1.3.3. The installer attached to each version pins the package URL,
version and digest before the installer digest is calculated.
