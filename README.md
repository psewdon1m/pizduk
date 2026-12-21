# Pizduk

Pizduk is a local administration CLI for Ubuntu Server and a server-side
operator for Perimetr. The interactive CLI and the JSON interface use the same
operations for host setup, firewall and Fail2ban, Docker, Xray, Nginx,
certificates, users, and recovery.

The Debian package supports Ubuntu 22.04, 24.04 and 26.04 on AMD64. It installs
`pizduk` and the short command `pk`. [Latest release](https://github.com/psewdon1m/pizduk/releases/latest) · [Project documentation](.docs/README.md)

## Install

```bash
curl -fsSL https://raw.githubusercontent.com/psewdon1m/pizduk/main/install.sh | sudo sh -s -- install
pk serv version
```

The installer selects a release, verifies the Debian package's SHA-256 and
installs it through APT.

## Upgrade

| Installed version | Update command |
| --- | --- |
| Pizduk 1.4.0 through 1.6.0 | `sudo pizduk update` |
| Pizduk 1.7.0 and later | `sudo pk serv update` |

After updating, run `pk serv version` to verify the installed build or
`sudo pk serv status` to check the host runtime and available releases. The
installation guide covers the upgrade path from Sindri and the runtime
directories. [Installation and migration](docs/installation.md)

## Use the CLI

Open the terminal menu with `pk tui` or `pizduk tui`.

```bash
pk tui
```

The menu uses the same command groups as the CLI. The top bar shows the
current section, version and hostname. Use ↑ and ↓ to move the blue selection
and read its description at the bottom. Enter selects and Esc goes back.
Run `pk tui --test` to preview supported changes. [Terminal menu](docs/commands.md#terminal-menu)

```bash
pk serv help
pk serv help fw fail2ban
pk sys mir --test
```

`--test` previews a change in supported commands. The help table displays
`low`, `mid` and `high` risk levels. Running a `high` command outside test
mode requires explicit confirmation. Set `NO_COLOR=1` to disable terminal colors.

| Group | Short form | Example |
| --- | --- | --- |
| `service` | `serv` | `sudo pk serv status` |
| `system` | `sys` | `pk sys status` |
| `certification` | `cert` | `pk cert new example.com --test` |
| `firewall` | `fw` | `sudo pk fw fail2ban status` |
| `docker` | `dck` | `pk dck status` |
| `customization` | `cust` | `pk cust prompt kali --test` |
| `emergency` | `emrg` | `pk emrg audit` |
| `xray` | `xray` | `pk xray ip status` |
| `users` | `usr` | `sudo pk usr status` |
| `nginx` | `ngnx`, `ngnix` | `pk ngnx status` |

Use `sudo pk fw fail2ban on` to enable Fail2ban with the SSH profile also used
by `pk sys mir`. The group includes `off`, `status`, `banlist` (alias `bans`),
`reload`, and `unban`. The customization group applies and restores Micro
settings and the two-line Kali-style Bash prompt.
[Fail2ban commands](docs/commands.md#fail2ban) · [Terminal customization](docs/commands.md#customization-cust) · [Full command reference](docs/commands.md)

Use `sudo pk usr status` to review local accounts and their access, and
`sudo pk usr add ssh` to install a public key. `sudo pk sys ssh password off`
disables SSH password-based access after checking for an administrator's key.
[Users](docs/commands.md#users-usr) · [SSH password authentication](docs/commands.md#ssh-password-authentication)

## Machine mode

`pk machine` accepts one JSON request on stdin and returns one JSON response
on stdout. Existing JSON action IDs and legacy CLI spellings remain supported.

```bash
printf '%s\n' '{"protocol_version":"1","request_id":"req-1","action":"firewall.open","test":true,"inputs":{"port":80,"protocol":"tcp"}}' | pk machine
```

Use `meta.help` to discover action IDs, canonical CLI paths and aliases.
[JSON protocol](docs/json-protocol.md)

## Build and test

Build and test on Linux with Go 1.24.2 or newer. The `make deb` target uses
`dpkg-deb`.

```bash
make test
go vet ./...
make build
make deb
```

The source checkout also provides `./pizduk service init`,
`./pizduk service version` and `./pizduk service help`.
[Release procedure](.docs/RELEASING.md) · [Changelog](.docs/CHANGELOG.md)
