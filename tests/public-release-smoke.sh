#!/bin/sh
# Run only in a disposable Ubuntu container after publishing the release.
set -eu

version=${1:?published Pizduk version is required}
action=${2:?choose install or update}
downloads=https://github.com/psewdon1m/pizduk/releases/download
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
unset PIZDUK_MANIFEST_URL
export DEBIAN_FRONTEND=noninteractive

apt-get -qq update
apt-get -qq install -y --no-install-recommends curl ca-certificates python3

manifest_url="$downloads/pizduk-current/pizduk-release-manifest.json"
attempt=1
until curl -fsSL --connect-timeout 5 --max-time 15 "$manifest_url" -o "$work/manifest.json" &&
  python3 -c 'import json, sys; data=json.load(open(sys.argv[1])); sys.exit(data["product"] != "pizduk" or data["version"] != sys.argv[2])' "$work/manifest.json" "$version"; do
  if [ "$attempt" -ge 12 ]; then
    echo "The public release channel did not reach Pizduk $version." >&2
    exit 1
  fi
  attempt=$((attempt + 1))
  sleep 5
done

case "$action" in
  update)
    curl -fsSL --retry 3 "$downloads/pizduk-v1.8.4/pizduk_1.8.4_amd64.deb" -o "$work/previous.deb"
    printf '%s  %s\n' fe79278003ba6c1fc5b764cc43b55689f1e9227edefc2022e4083a94743974e5 "$work/previous.deb" | sha256sum -c -
    dpkg -i "$work/previous.deb"
    pk serv version | grep -Fx 'Pizduk 1.8.4'
    printf '%s\n' '{"request_id":"public-release-update","action":"meta.version","status":"success"}' >> /var/lib/pizduk/history.jsonl
    pk serv update
    grep -F '"request_id":"public-release-update"' /var/lib/pizduk/history.jsonl
    ;;
  install)
    curl -fsSL --retry 3 https://raw.githubusercontent.com/psewdon1m/pizduk/main/install.sh -o "$work/bootstrap.sh"
    sh "$work/bootstrap.sh" install
    ;;
  *) exit 2 ;;
esac

test "$(dpkg-query -W -f='${Version}' pizduk)" = "$version"
pk serv version | grep -Fx "Pizduk $version"
pk serv help | grep -E '^  Commands +Risk +Description$'
pk serv help | grep -Fx '  pizduk tui [--test]'
pk serv help cust editor | grep -F 'Usage: pizduk customization editor micro'
pk serv help cust prompt | grep -F 'Usage: pizduk customization prompt kali'
pk serv help fw fail2ban banlist | grep -Fx 'Usage: pizduk firewall fail2ban banlist [jail]'
pk serv help usr add ssh | grep -Fx 'Usage: pizduk users add ssh [username] [public-key]'
pk serv help sys ssh password off | grep -Fx 'Usage: pizduk system ssh password off'
pk usr status | grep -E '^User +UID +Root +Sudo +SSH$'
pk fw fail2ban status | grep -Fx 'Fail2ban is not installed'
if pk tui </dev/null >"$work/tui.log" 2>&1; then
  exit 1
else
  test "$?" -eq 5
fi
grep -Fx 'Pizduk TUI requires an interactive terminal.' "$work/tui.log"
printf 'Public Pizduk %s %s verified.\n' "$version" "$action"
