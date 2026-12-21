# Commands

The Debian package installs both `pizduk` and `pk`. Use either executable
with any group or alias, including under `sudo`. For example,
`pk serv status` runs `pizduk service status`. Existing command spellings
continue to work as compatibility aliases.

CLI commands prompt for omitted required values. Mutating commands stream child
command output above a single fixed bottom progress line. The progress line is
cleared before the final framed result is printed at the bottom. Only commands
labeled `high` require an explicit interactive confirmation. Scripts and agents
should use `pizduk machine` for JSON requests and responses.

Human CLI responses are enclosed by separators. In the help table, rainbow
colors identify command groups in the first column. The Risk column shows
`low` in green, `mid` in blue and `high` in red. Descriptions use neutral white.
Results use `#62FF8C` for success, `#F83D3D` for failure and white for neutral
output. ANSI colors are omitted when output is redirected, when `TERM=dumb`
or when `NO_COLOR` is set. Machine-mode JSON is plain text.

## Terminal menu

Open the menu with `pk tui` or `pizduk tui`. Choose a command group and then
a command. Use ↑ and ↓ to move or scroll, Enter to select, and Esc to go
back. Esc at the group menu exits.

The top bar shows the current section, version and hostname. The description
of the selected group or command appears above the navigation keys at the
bottom. The selection and separators are blue and ordinary text is white.
Risk labels use green for `low`, blue for `mid` and red for `high`.
Set `NO_COLOR=1` to use the menu without colors.

The menu prompts for command inputs and masks secrets. High-risk actions
use the same confirmation plan as the CLI. It shows the current execution
stage and elapsed time, followed by a scrollable result. Commands that edit
files open the configured editor and return to the menu when it closes.
Launch with `sudo pk tui` for operations that require root or with
`pk tui --test` to preview supported changes.

## Service (`serv`)

- `pizduk service status`
- `pizduk service help [group] [command]`
- `pizduk service history`
- `pizduk service version`
- `pizduk service update [--test]`
- `pizduk service init [--test]`

`service status` reports the installed version, protocol, build, platform and
runtime directories. It checks the same release manifest as `service update`
for a newer version without downloading the installer or applying changes.
If the channel is unavailable, the command prints local status and reports
the update status as unknown.

Pizduk manages its own release lifecycle. Agent Node installation, updates,
repair and removal are handled by Agent Node's installer.

Use `pk serv help` for the overview or `pk serv help dck status` for a specific
command. JSON requests use `pk machine` or `pizduk machine`.

## Customization (`cust`)

```bash
sudo pizduk customization editor micro
sudo pizduk customization editor reset
sudo pizduk customization prompt kali
sudo pizduk customization prompt reset
```

The editor commands install Micro as needed, configure `EDITOR` and `VISUAL`
for the selected account, and set the system `editor` alternative. Pizduk uses
that alternative for interactive Nginx and Xray edits. Reset restores the
previous alternative mode and selection, along with the previous Micro
clipboard setting. Micro and its clipboard utilities remain installed.
When an Ubuntu package is unavailable from the configured APT sources, Pizduk
can use the signed Ubuntu Universe archive for the installation transaction.

The prompt commands add or remove a managed Bash block for the invoking
account and root when run through `sudo`. A regular user can set their own
prompt without `sudo`. For each command, `--user <name>` selects one account
and `--root` selects root. When logged in directly as root, the default
target is root. Open a new interactive Bash session to see the prompt and
editor environment changes.

Micro uses `xclip` for X11 and `wl-clipboard` for Wayland. When a terminal is
recognized as supporting OSC 52, Micro uses terminal mode. Other SSH and TTY
sessions use the internal clipboard. Read and write permissions for OSC 52
are controlled by the local terminal.

Both features support `--test`. The JSON action IDs are `editor.micro`,
`editor.reset`, `prompt.kali`, and `prompt.reset`. Their optional account
inputs are `user` and `root_only`. Configuration backups are stored in
`~/.local/state/pizduk/terminal-backups` for each affected account.

## System (`sys`)

- `pizduk system status`
- `pizduk system make_it_ready [--test]`
- `pizduk system mir [--test]` (alias for `make_it_ready`)
- `pizduk system reboot [--test]`
- `pizduk system ssh password off [--test]`

### SSH password authentication

Run `sudo pk sys ssh password off`, or choose `system → ssh password off` in
`sudo pk tui`. Approve the high-risk action to disable password and
keyboard-interactive authentication on the system OpenSSH service. Use
`--test` to preview the plan.

The precheck looks for an existing direct public key in the configured
`AuthorizedKeysFile` paths. The account must be eligible for a shell login and
must be root or have sudo access to a root shell. Keys added before Pizduk
count. Pizduk checks shell and account state, the effective OpenSSH settings,
the key algorithm and file access.

The command uses the standard Ubuntu `ssh.service`. It stops when an enabling
password `Match` rule, a connection-specific access policy or custom daemon
options prevent a safe global change. Keep a working SSH session open and
verify a new key-based login from your client. This also checks possession of
the corresponding private key and any external login policy.

Pizduk validates the staged configuration, saves a backup in the runtime
`backups` directory and reloads OpenSSH. It restores the previous
configuration if reload fails. [OpenSSH settings](https://man.openbsd.org/sshd_config)

`make_it_ready` and `mir` also install Fail2ban, configure an SSH jail for the
ports declared by OpenSSH, validate the configuration, and enable the service.
They also install the editor package for interactive configuration. After
`pizduk customization editor micro`, system preparation uses Micro.
APT commands run by this full-system preparation workflow have a two-hour
per-command limit so large distribution upgrades are not interrupted by the
short timeout used for ordinary package operations.
Pizduk writes its override to
`/etc/fail2ban/jail.d/90-pizduk-sshd.local` with the `systemd` backend, a
10-minute observation window, five retries, and a one-hour ban.

## Emergency (`emrg`)

- `pizduk emergency audit`
- `pizduk emergency shutdown [--test]`
- `pizduk emergency recovery [--test]`
- `pizduk emergency exterminatus [--test]`

## Firewall (`fw`)

Every `pizduk firewall ...` command also accepts the `pizduk fw ...` alias.

- `pizduk firewall on [--test]`
- `pizduk firewall off [--test]`
- `pizduk firewall status`
- `pizduk firewall open [port] [protocol] [--test]`
- `pizduk firewall close [port] [protocol] [--test]`

### Fail2ban

| Command | Risk | Behavior |
| --- | --- | --- |
| `pk fw fail2ban status` | low | Shows installation, service state, autostart, active jails and SSH jail statistics. |
| `pk fw fail2ban on [--test]` | mid | Installs Fail2ban if needed, applies the same SSH jail as `pk sys mir` and enables autostart. |
| `pk fw fail2ban off [--test]` | high | Stops the daemon and all active jails, disables autostart and retains configuration files. |
| `pk fw fail2ban banlist [jail]` | low | Lists currently banned IPs. `bans` is an alias. |
| `pk fw fail2ban reload [--test]` | mid | Validates the configuration and reloads the active daemon in place. |
| `pk fw fail2ban unban <ip> [jail] [--test]` | mid | Removes one IPv4 or IPv6 ban from the selected jail. |

The optional jail defaults to `sshd`. Use `sudo` for changes or when the
Fail2ban socket is restricted to root. Of these commands, only `off` requires
explicit confirmation.

## Docker (`dck`)

- `pizduk docker install [--test]`
- `pizduk docker uninstall [--test]`
- `pizduk docker status`
- `pizduk docker logs [lines]`
- `pizduk docker clean [--test]`
- `pizduk docker up [path] [--test]`
- `pizduk docker down [path] [--test]`

## Xray

- `pizduk xray install [--test]`
- `pizduk xray status`
- `pizduk xray config [--test]`
- `pizduk xray on [profile] [--test]`
- `pizduk xray off [--test]`
- `pizduk xray uninstall [--test]`
- `pizduk xray get_geo [container] [--test]`
- `pizduk xray ip status`

### Proxy IP

`xray ip status` queries `https://ipinfo.io/json` strictly through the local HTTP
proxy at `http://127.0.0.1:18080`. Environment proxy and no-proxy settings are
ignored. The command prints the public IP, country, region, city and network
organization, and fails clearly when Xray is stopped or unhealthy. It does not
require `curl` or `jq`.

### Transparent proxy

`xray install` downloads the current official Linux amd64 Xray archive and its
published digest, verifies SHA-256, and installs a dedicated `pizduk-xray`
system user, hardened systemd service, geodata and Pizduk-scoped routing
service. It also installs `nftables`, `iproute2` and the configured editor package. Installation leaves
the services disabled; `xray on` enables routing before starting and checking
Xray so a failed start or health check remains fail-closed.

`xray config` opens `/etc/pizduk/xray/profiles.vless` in the system editor. Store one VLESS
URL per line; blank lines and lines beginning with `#` are ignored. Profile
names are decoded from each URL fragment, for example
`🇳🇱 - Netherlands - Smart`. Profile names must be unique. The file is root-only
(`0600`), VLESS URLs are never included in Pizduk results or logs, and invalid
edits are rolled back. The currently supported profile family is VLESS over
TCP with REALITY and XTLS Vision, matching URLs with `security=reality`,
`type=tcp` and `flow=xtls-rprx-vision`.

`xray on` automatically chooses the only profile or displays a numbered list
when several profiles exist. A name or list number can also be supplied as the
argument. Pizduk validates the generated config with Xray, installs its own
`inet pizduk_xray` nftables table and policy routes, starts Xray, and verifies
the egress through `ipinfo.io`. Host and Docker TCP/UDP traffic, including DNS,
is transparently proxied for IPv4 and IPv6. Replies to inbound connections,
loopback, link-local and private-network traffic are excluded so SSH and local
services remain reachable.

The routing and Xray services are enabled across reboots. Routing starts first
and remains installed if Xray crashes, so internet traffic fails closed instead
of leaking directly; systemd continually attempts to restart Xray. Use
`pizduk xray status` or `pizduk xray ip status` to inspect the failure. `xray off` is
an explicit fail-open transition: it disables both services, removes only the
Pizduk nftables table and restores direct connectivity. While traffic is being
blocked after an Xray failure, `xray status` itself returns an error rather than
reporting a healthy state. `xray uninstall` first turns routing off, then deletes
the Xray binary, geodata, systemd units, profiles, generated config, state and
dedicated user. Shared Ubuntu networking packages are preserved.

### Geodata

When the container argument is omitted, the interactive CLI asks for its name.
For scripts, pass it directly, for example `pizduk xray get_geo node`. The command
updates `geosite.dat` and `geoip.dat` under `/usr/local/share/xray` in the
selected container. It downloads both files and their published SHA-256
checksums from the
[`runetfreedom/russia-v2ray-rules-dat`](https://github.com/runetfreedom/russia-v2ray-rules-dat)
release branch. If both installed hashes already match, the command exits
without restarting the container.

When an update is required, Pizduk writes a timestamped backup under
`/var/lib/pizduk/backups/geodata`, stops the selected container, replaces and
verifies both files, then starts and checks it. A failed replacement or restart
triggers an automatic rollback to the saved pair. Updating causes a brief
container interruption. Pizduk retains the three newest managed backups so an
operator can also restore them manually. If the files live only in the
container writable layer, recreating the container from its image will discard
the update; mount `/usr/local/share/xray` persistently when updates must survive
container recreation.

## Nginx (`ngnx`, `ngnix`)

- `pizduk nginx install [--test]`
- `pizduk nginx status`
- `pizduk nginx conf [config]`
- `pizduk nginx on [--test]`
- `pizduk nginx reload [--test]`
- `pizduk nginx off [--test]`
- `pizduk nginx uninstall [--test]`

`nginx install` installs only the Ubuntu Nginx package, keeps or creates
`/etc/nginx/sites-available/default`, enables it through
`/etc/nginx/sites-enabled/default`, installs bounded standalone-renewal hooks
and configures trusted Cloudflare proxy ranges in
`/etc/nginx/conf.d/pizduk-cloudflare-real-ip.conf`. A fresh service is left
stopped and an already active Nginx is never interrupted. Package and service
operations are non-interactive and bounded by timeouts.
See [nginx.md](nginx.md) for the complete deployment procedure.

`nginx conf` lists regular configuration files from
`/etc/nginx/sites-available`. If exactly one file exists, Pizduk opens it in
the system editor immediately. If several files exist, it displays a numbered list and
accepts either the number or exact filename. A filename can also be supplied
directly, for example `pizduk nginx conf default`. Temporary files, hidden
files, directories and symbolic links are not offered. The command only edits
the selected file; run `pizduk nginx reload` afterwards to validate and apply
the configuration.

`nginx uninstall` stops and disables Nginx, purges its Ubuntu packages and
removes `/etc/nginx`, `/var/log/nginx`, `/var/cache/nginx`, `/var/lib/nginx`
and the Pizduk Certbot renewal hooks. Let's Encrypt certificates under
`/etc/letsencrypt` are deliberately preserved.

## Users (`usr`)

- `pizduk users status`
- `pizduk users add [username] [--test]`
- `pizduk users add ssh [username] [public-key] [--test]`
- `pizduk users delete [username] [--test]`
- `pizduk users password_change [username] [--test]`

`sudo pk usr status` lists local accounts by name and UID. It marks root and
shows sudo as `admin` (root shell), `limited`, `none` or `unknown`. The SSH
column reports direct keys and configured authentication methods when they
can be checked. `unverified` and `unknown` indicate settings or credentials
requiring further verification. The SSH service state appears above the list.

Run `sudo pk usr add ssh`, choose an account and paste a single OpenSSH public
key. In `sudo pk tui`, select `users → add ssh`, choose the user with the
arrow keys and submit the key with Enter. Pizduk uses the account's home
directory and writes `~/.ssh/authorized_keys` with the account's ownership,
directory mode `0700` and file mode `0600`. Repeating a key preserves its
existing entry and options.

If you create an account literally named `ssh`, use the existing
`pk user add ssh` spelling for account creation.

## Certification (`cert`)

- `pizduk certification status`
- `pizduk certification new [domain] [--test]`
- `pizduk certification cp [certificate-name] [destination] [--test]`
- `pizduk certification delete [certificate-name] [--test]`

`certification status` lists certificate directories from `/etc/letsencrypt/live`. For
each certificate it prints the name, X.509 issuance date and time, and the
absolute paths to `fullchain.pem` and `privkey.pem`.

`certification new` returns success when both certificate and private-key files
already exist for the requested name, without contacting Let's
Encrypt. Otherwise it installs Certbot automatically when absent. Certificate
issuance uses standalone HTTP-01 and therefore requires port 80 to be free;
stop Nginx before issuing the certificate. Before changing packages or calling
Certbot, Pizduk retries DNS resolution for the requested domain and Let's
Encrypt, then validates the ACME HTTPS directory. Certbot is called with an
explicit certificate name and keep-until-expiring behavior. Certbot and APT
receive `RES_OPTIONS="attempts:5 timeout:2"` automatically.
