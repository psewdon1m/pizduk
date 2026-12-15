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
    curl -fsSL --retry 3 "$downloads/pizduk-v1.5.0/pizduk_1.5.0_amd64.deb" -o "$work/previous.deb"
    printf '%s  %s\n' 79a10c6d474f1a61adedefa6957e27ea0f78d3a6b2c4190a5c89b43eee1e4074 "$work/previous.deb" | sha256sum -c -
    dpkg -i "$work/previous.deb"
    pizduk version | grep -Fx 'Pizduk 1.5.0'
    printf '%s\n' '{"request_id":"public-release-update","action":"meta.version","status":"success"}' >> /var/lib/pizduk/history.jsonl
    pizduk update
    grep -F '"request_id":"public-release-update"' /var/lib/pizduk/history.jsonl
    ;;
  install)
    curl -fsSL --retry 3 https://raw.githubusercontent.com/psewdon1m/pizduk/main/install.sh -o "$work/bootstrap.sh"
    sh "$work/bootstrap.sh" install
    ;;
  *) exit 2 ;;
esac

test "$(dpkg-query -W -f='${Version}' pizduk)" = "$version"
pizduk version | grep -Fx "Pizduk $version"
pizduk help editor | grep -F 'pizduk editor micro'
pizduk help prompt | grep -F 'pizduk prompt kali'
printf 'Public Pizduk %s %s verified.\n' "$version" "$action"
