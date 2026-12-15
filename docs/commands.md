# Commands

## Release management

```text
pizduk update
```

Pizduk manages only its own release lifecycle. Agent Node installation,
updates, repair and removal are handled by Agent Node's installer.

CLI commands prompt for omitted required values. Mutating commands stream child
command output above a single fixed bottom progress line. The progress line is
cleared before the final framed result is printed at the bottom. Dangerous
commands require an explicit interactive confirmation. Scripts and agents
should use `pizduk machine` for JSON requests and responses.

Human CLI responses are enclosed by separators. Interactive terminals use
true-color status highlighting: `#62FF8C` for successful states, `#F83D3D` for
failures, and white for neutral output. ANSI colors are omitted when output is
redirected, when `TERM=dumb`, or when the `NO_COLOR` environment variable is
present. Machine-mode JSON never contains terminal formatting.

## Meta

- `pizduk help`
- `pizduk help [command]`
- `pizduk version`
- `pizduk history`

## Terminal workspace

```bash
sudo pizduk editor micro
sudo pizduk editor reset
sudo pizduk prompt kali
sudo pizduk prompt reset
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

## System

- `pizduk doctor`
- `pizduk info`
- `pizduk make_it_ready [--test]`
- `pizduk mir [--test]` (alias for `make_it_ready`)
- `pizduk reboot [--test]`
- `pizduk shutdown [--test]`
- `pizduk recovery [--test]`
- `pizduk exterminatus [--test]`

`make_it_ready` and `mir` also install Fail2ban, configure an SSH jail for the
ports declared by OpenSSH, validate the configuration, and enable the service.
They also install the editor package for interactive configuration. After
`pizduk editor micro`, system preparation uses Micro.
APT commands run by this full-system preparation workflow have a two-hour
per-command limit so large distribution upgrades are not interrupted by the
short timeout used for ordinary package operations.
Pizduk writes its override to
`/etc/fail2ban/jail.d/90-pizduk-sshd.local` with the `systemd` backend, a
10-minute observation window, five retries, and a one-hour ban.

## Firewall

Every `pizduk firewall ...` command also accepts the `pizduk fw ...` alias.

- `pizduk firewall on [--test]`
- `pizduk firewall off [--test]`
- `pizduk firewall status`
- `pizduk firewall open [port] [protocol] [--test]`
- `pizduk firewall close [port] [protocol] [--test]`

## Docker

- `pizduk docker install [--test]`
- `pizduk docker uninstall [--test]`
- `pizduk docker info`
- `pizduk docker logs [lines]`
- `pizduk docker clean [--test]`
- `pizduk docker up [path] [--test]`
- `pizduk docker down [path] [--test]`

## Proxy IP

- `pizduk ip status`

`ip status` queries `https://ipinfo.io/json` strictly through the local HTTP
proxy at `http://127.0.0.1:18080`. Environment proxy and no-proxy settings are
ignored. The command prints the public IP, country, region, city and network
organization, and fails clearly when Xray is stopped or unhealthy. It does not
require `curl` or `jq`.

## Xray transparent proxy

- `pizduk xray install [--test]`
- `pizduk xray status`
- `pizduk xray config [--test]`
- `pizduk xray on [profile] [--test]`
- `pizduk xray off [--test]`
- `pizduk xray uninstall [--test]`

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
`pizduk xray status` or `pizduk ip status` to inspect the failure. `xray off` is
an explicit fail-open transition: it disables both services, removes only the
Pizduk nftables table and restores direct connectivity. While traffic is being
blocked after an Xray failure, `xray status` itself returns an error rather than
reporting a healthy state. `xray uninstall` first turns routing off, then deletes
the Xray binary, geodata, systemd units, profiles, generated config, state and
dedicated user. Shared Ubuntu networking packages are preserved.

## Xray geodata

- `pizduk geo get [container] [--test]`

When the container argument is omitted, the interactive CLI asks for its name.
For scripts, pass it directly, for example `pizduk geo get node`. The command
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

## Shared host Nginx

- `pizduk nginx install [--test]`
- `pizduk nginx status`
- `pizduk nginx conf [config]`
- `pizduk nginx start [--test]`
- `pizduk nginx reload [--test]`
- `pizduk nginx stop [--test]`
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

## Users

- `pizduk user add [username] [--test]`
- `pizduk user delete [username] [--test]`
- `pizduk password_change [username] [--test]`

## Certificates

- `pizduk cert status`
- `pizduk cert new [domain] [--test]`
- `pizduk cert cp [certificate-name] [destination] [--test]`
- `pizduk cert delete [certificate-name] [--test]`

`cert status` lists certificate directories from `/etc/letsencrypt/live`. For
each certificate it prints the name, X.509 issuance date and time, and the
absolute paths to `fullchain.pem` and `privkey.pem`.

`cert new` is idempotent: when both certificate and private-key files already
exist for the requested name, it returns success without contacting Let's
Encrypt. Otherwise it installs Certbot automatically when absent. Certificate
issuance uses standalone HTTP-01 and therefore requires port 80 to be free;
stop Nginx before issuing the certificate. Before changing packages or calling
Certbot, Pizduk retries DNS resolution for the requested domain and Let's
Encrypt, then validates the ACME HTTPS directory. Certbot is called with an
explicit certificate name and keep-until-expiring behavior. Certbot and APT
receive `RES_OPTIONS="attempts:5 timeout:2"` automatically.
