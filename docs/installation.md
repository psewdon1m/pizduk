# Installation

Pizduk runs locally and independently of Kernel and Agent Node. The prebuilt
Debian package supports Ubuntu 22.04, 24.04 and 26.04 on amd64.

## Fresh installation

```bash
curl -fsSL https://raw.githubusercontent.com/psewdon1m/pizduk/main/install.sh | sudo sh -s -- install
pk serv version
```

The installer selects the release over HTTPS, checks the package's SHA-256
and installs it through APT. The package installs both `pizduk` and `pk`.

## Upgrade an existing installation

| Installed version | Update command |
| --- | --- |
| Pizduk 1.4.0 through 1.6.0 | `sudo pizduk update` |
| Pizduk 1.7.0 and later | `sudo pk serv update` |

Use `pk serv status` to check for an available release. After updating, run
`pk serv version` to verify the installed build. For a server migrating from
the 1.4.0 bridge, run the version check with `sudo` so it can wait for
system-wide migration to complete.

### Upgrading from the 1.4.0 bridge

The installer replaces the legacy Debian package
with `pizduk`. The migration waits for the 1.4.0 updater to commit its run
history and release its operation lock. A normal Pizduk command waits for
the migration to complete.

The new defaults are `/etc/pizduk`, `/var/lib/pizduk`, `/var/log/pizduk`
and `.pizduk` for non-root commands. The migration preserves the stored
history, logs, backups, resource inventory and recovery archives. It also
moves the managed Fail2ban, journald, Nginx, Certbot and Xray resources.
The Xray account keeps its numeric UID and GID. An active proxy briefly
stops during the rename while the fail-closed routing remains in effect.

Before updating, carry any custom runtime setting over to the corresponding
`PIZDUK_*` variable. Remove explicit overrides to legacy default directories
so the new defaults can take effect. If a preflight reports a conflicting
destination, customized Xray unit or an active renewal, resolve the reported
condition and retry. The migration keeps a root-only rollback record in
`/var/lib/pizduk/backups/name-migration-1.5.0.json`. When completion is
deferred, the worker records errors in `/var/log/pizduk-name-migration.log`.
A subsequent Pizduk invocation retries an interrupted migration.

For hosts still on 1.3.3, use the preserved `sindri update` channel once to
reach 1.4.0, then run `sudo pizduk update`.

## Initialize or repair

In a source checkout, `./pizduk service init` runs the bootstrap installer.
After installation, `sudo pk serv init` creates or verifies the runtime
directories. The installer accepts `repair` to reinstall the current package.

To configure Micro or Bash after installation, use the terminal commands.
[Terminal customization](commands.md#customization-cust)

## Release channel and overrides

The updater reads `pizduk-current/pizduk-release-manifest.json` from
`psewdon1m/pizduk`. The application reads these settings from the process
environment. By default, root uses `/etc/pizduk`, `/var/lib/pizduk` and
`/var/log/pizduk`. An unprivileged invocation uses `.pizduk/etc`,
`.pizduk/lib` and `.pizduk/log` under its working directory.

| Setting | Purpose |
| --- | --- |
| `PIZDUK_MANIFEST_URL` | Override the discovery manifest for an emergency mirror. |
| `PIZDUK_CONFIG_DIR` | Override the runtime configuration directory. |
| `PIZDUK_DATA_DIR` | Override the runtime state, history and backups directory. |
| `PIZDUK_LOG_DIR` | Override the run log directory. |
| `PIZDUK_HOST_ROOT` | Resolve host filesystem paths under an alternate root for tests. |
