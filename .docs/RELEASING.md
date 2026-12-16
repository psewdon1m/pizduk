# Pizduk releases

The official repository is `psewdon1m/pizduk`. Pushing a tag in the form
`pizduk-vMAJOR.MINOR.PATCH` starts the release workflow.
[GitHub Actions workflow](../.github/workflows/release.yml)

## Prepare and qualify

1. Update the version in `cmd/pizduk/main.go`, the root `pizduk` launcher,
   `Makefile`, `packaging/debian/control` and `pizduk-release-manifest.json`.
   Add a matching release heading and notes. [Changelog](CHANGELOG.md)
2. Set `VERSION` to the candidate version and run the build on Linux.

   ```bash
   go test ./...
   go vet ./...
   GITHUB_REPOSITORY=psewdon1m/pizduk bash scripts/build-release.sh "$VERSION"
   ```

3. Qualify the package in disposable Ubuntu 22.04, 24.04 and 26.04 containers.
   The release workflow tests installation and migration, grouped commands
   and `pk`, Micro and Bash customization, and Fail2ban. Ubuntu 24.04 also
   runs the TUI in a pseudoterminal and tests Micro with Universe removed from
   the configured sources. Set the upgrade baseline in the public smoke test
   to the preceding published package and its SHA-256.
   [Package tests](../tests/README.md) · [Public smoke test](../tests/public-release-smoke.sh)
4. Review the release commit on `main`. Push that commit and its annotated
   tag together.

   ```bash
   git tag -a "pizduk-v$VERSION" -m "Pizduk $VERSION"
   git push --atomic origin HEAD:refs/heads/main "refs/tags/pizduk-v$VERSION"
   ```

## Verify publication

1. After qualification, CI attests and publishes the versioned release as
   Latest. It attaches the release's changelog notes and verifies the uploaded
   assets against the build.
2. CI publishes the same manifest at
   `pizduk-current/pizduk-release-manifest.json`, the discovery address used
   by the installer and updater.
3. Wait for the public smoke tests. They check a fresh installation and an
   upgrade from the pinned previous package with preserved history, then
   exercise the installed `pk` executable and command help. Confirm the
   intended version is Latest. [GitHub Releases](https://github.com/psewdon1m/pizduk/releases/latest)

Each version publishes the following assets.

| Asset | Purpose |
| --- | --- |
| `pizduk_<version>_amd64.deb` | Installable Ubuntu package. |
| `pizduk_<version>_amd64.deb.sha256` | Standalone package checksum. |
| `install.sh` | Installer pinned to the versioned package URL, version and SHA-256. |
| `pizduk-release-manifest.json` | Versioned metadata with the package and installer SHA-256 values. |

Historical tags and versioned assets retain their original names.
`sindri-current` serves version 1.4.0 for upgrades from 1.3.3.
