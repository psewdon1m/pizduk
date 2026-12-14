# Installation

Pizduk runs locally and independently of Kernel and Agent Node.

## Upgrade from Sindri 1.3.3

```bash
sudo sindri update
pizduk version
sindri version
```

The transition package updates the existing Debian package named `sindri`.
Both commands run one binary. The existing configuration in `/etc/sindri`,
state in `/var/lib/sindri`, logs in `/var/log/sindri` and non-root `.sindri`
directories remain in use, including ownership records and recovery bundles.

## Install on a fresh host

```bash
curl -fsSL https://raw.githubusercontent.com/psewdon1m/sindri/main/install.sh | sudo sh -s -- install
pizduk version
```

The installer supports Ubuntu 22.04, 24.04 and 26.04 on amd64. It checks the
package SHA-256 and installs through APT. Installations use the prebuilt package.

Use `sudo pizduk update` after the transition. For a broken installed CLI,
the installer accepts `repair` to reinstall the current package.

## Release channels and overrides

`pizduk-current/pizduk-release-manifest.json` is the primary discovery endpoint.
The `sindri-current/sindri-release-manifest.json` endpoint keeps the product
identifier that Sindri 1.3.3 expects. Both manifests describe the same 1.4.0
package and versioned installer. The versioned installer pins the package and
continues using that exact package if a mutable discovery endpoint changes.

The application reads variables from the process environment. A nonempty
`PIZDUK_*` setting takes precedence over the corresponding `SINDRI_*` setting.

| Setting | Purpose |
| --- | --- |
| `PIZDUK_MANIFEST_URL` | Override the discovery manifest for an emergency mirror. |
| `PIZDUK_CONFIG_DIR` | Override the runtime configuration directory. |
| `PIZDUK_DATA_DIR` | Override the runtime state, history and backup directory. |
| `PIZDUK_LOG_DIR` | Override the run log directory. |
| `PIZDUK_HOST_ROOT` | Resolve host filesystem paths under an alternate root, primarily for tests. |
