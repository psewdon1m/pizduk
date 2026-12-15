# Pizduk

Pizduk is a local system CLI assistant for Ubuntu Server. It is designed as the future server-side operator for Perimetr: a small native command-line tool with both a human CLI and a machine JSON interface over the same scenario registry.

The product UI is English-only by requirement.

## Current implementation

Implemented in this repository:

- Go project structure for a self-contained Linux `amd64` binary.
- Bootstrap launcher: `./pizduk init`, `./pizduk version`, `./pizduk help`.
- Shared scenario registry for CLI and machine JSON mode.
- Interactive CLI prompts, a fixed terminal progress line and a separate strict
  JSON machine interface.
- Input validation, one-time approvals, test mode, stale-lock recovery, bounded
  redacted run logs and concurrency-safe history.
- Read commands: `version`, `help`, `info`, `doctor`, `history`, `ip status`,
  `xray status`, `firewall status`, `docker info` and bounded `docker logs`.
- Production system operations: base Ubuntu preparation with a managed
  Fail2ban SSH jail, reboot, reversible network lockdown/recovery and
  managed-scope exterminatus.
- Production firewall operations: enable, disable, open and close.
- Production Docker operations: install, uninstall, up, down, clean and logs.
- Verified Xray geodata updates for the `node` container, with backup, restart
  and automatic rollback.
- Managed Xray installation, multi-profile VLESS/REALITY configuration and
  persistent fail-closed transparent proxying for host and Docker TCP/UDP/DNS.
- Shared host Nginx operations: install, status, validated start, zero-downtime
  configuration reload, stop and full uninstall, including trusted Cloudflare
  proxy ranges and restoration of the original visitor IP.
- Production local-user operations: add, delete and password change.
- Production certificate operations: status, issue, copy and delete.
- DNS and Let's Encrypt connectivity preflight with resolver retries before
  certificate issuance.
- Self-update from a checksummed HTTPS release manifest.
- One-command setup and rollback for the Micro editor and a two-line Bash prompt.
- Validation, dry-run plans, operation locks, approval gates, recovery bundles
  and isolated adapter tests for destructive scenarios.
- Versioned `.deb` packaging and installer/update workflow.

Release creation and publication are documented in
[RELEASING.md](.docs/RELEASING.md).

Agent Node installation and lifecycle commands are deliberately not part of
Pizduk's registry, and Pizduk never reads Kernel. The `geo get` maintenance
command updates Xray geodata in an operator-selected container; the separate
host Xray commands manage only Pizduk's transparent outbound proxy.

## Production installation

To upgrade an existing installation, run `sudo pizduk update` and then
`sudo pizduk version`. For servers upgrading from the 1.4.0 transition
release, the version check also waits for any remaining state migration.

For a fresh installation, download the prebuilt package with the installer.

```bash
curl -fsSL https://raw.githubusercontent.com/psewdon1m/pizduk/main/install.sh | sudo sh -s -- install
```

The installer validates Ubuntu/amd64, downloads the `.deb` over HTTPS, checks
its SHA-256 and initializes Pizduk. Go is not required on the target VPS.

The Debian package and executable are named `pizduk`. See the
[installation guide](docs/installation.md) for runtime paths and migration checks.

## Build

```bash
make test
make build
make deb VERSION=1.6.0
```

The local development machine must have Go installed. The target runtime does not need Go when installed from the built package.

## CLI examples

```bash
pizduk version
pizduk doctor
pizduk mir --test
pizduk firewall status
pizduk fw status
pizduk firewall open 80 tcp --test
pizduk geo get
pizduk geo get node
pizduk geo get node --test
pizduk xray install --test
pizduk xray config
pizduk xray on
pizduk ip status
pizduk xray status
pizduk nginx install --test
pizduk nginx conf
pizduk nginx status
pizduk cert new example.com
```

See the [terminal workspace commands](docs/commands.md#terminal-workspace) to
set up or restore Micro and the Kali-style Bash prompt.

When a required CLI argument is omitted, Pizduk asks for it in the terminal.
Mutating commands stream their command output above one fixed bottom progress
line, then print the final result after that line is cleared. Dangerous commands
ask for an explicit confirmation. JSON responses are emitted only by
`pizduk machine`. Human CLI responses are framed with separators and use
TTY-only true-color status highlighting; `NO_COLOR` disables ANSI colors.

## Machine mode

```bash
printf '%s\n' '{"protocol_version":"1","request_id":"req-1","action":"firewall.open","test":true,"inputs":{"port":80,"protocol":"tcp"}}' | pizduk machine
```
