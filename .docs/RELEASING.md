# Pizduk transition releases

The versioned release tag is `pizduk-vMAJOR.MINOR.PATCH`. Its artifacts include
the `sindri_<version>_amd64.deb` transition package, its checksum, a sealed
`install.sh` and two release manifests. Existing `sindri-v*` tags remain in the
release history with their original artifacts.

1. Update the version in the Go entry point, bootstrap launcher, Makefile,
   Debian metadata, manifest template and [changelog](CHANGELOG.md).
2. Run `go test ./...` and
   `GITHUB_REPOSITORY=psewdon1m/sindri bash scripts/build-release.sh VERSION`.
3. Qualify the built artifact with `tests/transition-smoke.sh` in a disposable
   Ubuntu container. The GitHub workflow runs this check on Ubuntu 22.04, 24.04
   and 26.04.
4. Push the versioned tag. CI publishes the attested artifacts and verifies
   that the release downloads match the files it built.
5. CI publishes the `pizduk-current/pizduk-release-manifest.json` discovery
   asset first, then refreshes the `sindri-current/sindri-release-manifest.json`
   bridge. The discovery manifests carry different product identifiers and
   the same package and installer URLs and digests.
6. Verify both public manifests and the legacy updater path with
   `sudo sindri update` from Sindri 1.3.3.

Use the versioned tag when fetching a specific artifact. The installer published
there embeds the package URL, version and digest before its own SHA-256 is
calculated. A previous Sindri updater therefore installs the transition package
it was offered even if a discovery manifest changes while the update is running.
