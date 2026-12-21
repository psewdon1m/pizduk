#!/usr/bin/env sh
# Run in a disposable Ubuntu container.
set -eu

assets=${1:?release artifacts directory is required}
version=${2:?release version is required}
bootstrap=${3:?source installer is required}
old_repo=${4:-psewdon1m/pizduk}
package="$assets/pizduk_${version}_amd64.deb"
old_url="https://github.com/$old_repo/releases/download/pizduk-v1.4.0/sindri_1.4.0_amd64.deb"
old_sha="b941800f48b218843a0d6b53c92f739b127efe8d588fbe576860447e8a3e1765"
base=http://127.0.0.1:18884

work=$(mktemp -d)
server_pid=
cleanup() {
  if [ -n "$server_pid" ]; then
    kill "$server_pid" 2>/dev/null || true
  fi
  rm -rf "$work"
}
trap cleanup EXIT
trap 'exit 1' INT TERM

export DEBIAN_FRONTEND=noninteractive
apt-get -qq update
apt-get -qq install -y curl python3 ca-certificates > "$work/dependencies.log" 2>&1 || {
  cat "$work/dependencies.log" >&2
  exit 1
}
real_curl=$(command -v curl)
"$real_curl" -fsSL --retry 3 --connect-timeout 10 "$old_url" -o "$work/old.deb"
printf '%s  %s\n' "$old_sha" "$work/old.deb" | sha256sum -c -

mkdir "$work/http" "$work/bin"
cp "$assets/install.sh" "$work/http/install.sh"
package_url=$(python3 - "$assets" "$work/http" "$base" "$version" <<'PY'
import hashlib
import json
import sys
from pathlib import Path

assets, root = map(Path, sys.argv[1:3])
base, version = sys.argv[3:]
manifest = json.loads((assets / "pizduk-release-manifest.json").read_text())
assert manifest["product"] == "pizduk" and manifest["schema_version"] == 1
assert manifest["version"] == version
for field in ("installer", "package"):
    asset = manifest[field]
    path = assets / asset["url"].rsplit("/", 1)[-1]
    assert hashlib.sha256(path.read_bytes()).hexdigest() == asset["sha256"], field
manifest["installer"]["url"] = f"{base}/install.sh"
(root / "pizduk-release-manifest.json").write_text(json.dumps(manifest))
print(manifest["package"]["url"])
PY
)

# Serve the not-yet-published package bytes for its exact release URL only.
cat > "$work/bin/curl" <<'SH'
#!/usr/bin/env sh
set -eu
output=
candidate=false
read_output=false
for argument do
  if [ "$read_output" = true ]; then
    output=$argument
    read_output=false
    continue
  fi
  case "$argument" in
    -o) read_output=true ;;
    "$TEST_PACKAGE_URL") candidate=true ;;
  esac
done
if [ "$candidate" = false ]; then
  exec /usr/bin/curl "$@"
fi
if [ "${TEST_CORRUPT_PACKAGE:-0}" = 1 ]; then
  printf 'corrupt' > "$output"
else
  cp "$TEST_PACKAGE" "$output"
fi
SH
chmod +x "$work/bin/curl"
python3 -m http.server 18884 --bind 127.0.0.1 --directory "$work/http" > "$work/http.log" 2>&1 &
server_pid=$!
"$real_curl" --retry 4 --retry-connrefused --retry-delay 1 -fsS "$base/pizduk-release-manifest.json" > /dev/null
export PATH="$work/bin:$PATH" TEST_PACKAGE="$package" TEST_PACKAGE_URL="$package_url"
export PIZDUK_MANIFEST_URL="$base/pizduk-release-manifest.json"

assert_cli() {
  pizduk version | grep -Fx "Pizduk $version"
  pk serv version | grep -Fx "Pizduk $version"
  pk serv help xray ip status | grep -Fx 'Usage: pizduk xray ip status'
  pk serv status | grep -F "Latest version: $version"
  test "$(dpkg-query -W -f='${Version}' pizduk)" = "$version"
  test "$(dpkg-query -W -f='${db:Status-Status}' sindri 2>/dev/null || true)" != installed
  test ! -e /usr/bin/sindri
  test ! -e /usr/lib/sindri/install.sh
  test ! -e /etc/sindri
  test ! -e /var/lib/sindri
  test ! -e /var/log/sindri
  printf '%s\n' '{"protocol_version":"1","request_id":"release-check","action":"meta.version"}' |
    pizduk machine |
    python3 -c 'import json, sys; out=json.load(sys.stdin); assert out["protocol_version"] == "1" and out["request_id"] == "release-check" and out["data"]["version"] == sys.argv[1], out' "$version"
}

echo "Testing a fresh Pizduk installation."
sh "$bootstrap" install
assert_cli
sh "$bootstrap" status | grep -Fx "Pizduk $version"
local_home=$(mktemp -d)
mkdir -p "$local_home/.sindri/lib"
printf '%s\n' '{"request_id":"local-history","action":"meta.version","status":"success"}' > "$local_home/.sindri/lib/history.jsonl"
chown -R nobody "$local_home"
(
  cd "$local_home"
  runuser -u nobody -- pizduk version | grep -Fx "Pizduk $version"
)
test ! -e "$local_home/.sindri"
grep -F '"request_id":"local-history"' "$local_home/.pizduk/lib/history.jsonl"
rm -rf "$local_home"
apt-get -qq remove -y pizduk
rm -rf /etc/pizduk /var/lib/pizduk /var/log/pizduk

echo "Testing migration from the published 1.4.0 bridge."
dpkg -i "$work/old.deb"
pizduk version | grep -Fx 'Pizduk 1.4.0'
printf '%s\n' '{"request_id":"pre-migration-history","action":"meta.version","status":"success"}' >> /var/lib/sindri/history.jsonl
printf '%s\n' 'Original run log' > /var/log/sindri/runs/old-run.log
mkdir -p /etc/fail2ban/jail.d /etc/nginx/conf.d /etc/letsencrypt/renewal-hooks/pre
printf '%s\n' '[sshd]' 'enabled=true' > /etc/fail2ban/jail.d/90-sindri-sshd.local
printf '%s\n' '# Managed by Sindri. Do not edit manually.' > /etc/nginx/conf.d/sindri-cloudflare-real-ip.conf
printf '%s\n' '#!/bin/sh' 'marker=/run/sindri-nginx-certbot-was-running' > /etc/letsencrypt/renewal-hooks/pre/sindri-nginx
chmod 0755 /etc/letsencrypt/renewal-hooks/pre/sindri-nginx
printf '%s\n' '{"files":["/etc/fail2ban/jail.d/90-sindri-sshd.local"]}' > /var/lib/sindri/managed-resources.json
printf '%s' '{"schema":"sindri.shutdown-recovery.v1"}' > /var/lib/sindri/recovery/legacy-state.json
sum=$(sha256sum /var/lib/sindri/recovery/legacy-state.json | cut -d' ' -f1)
printf '{"bundle_path":"/var/lib/sindri/recovery/legacy-state.json","checksum":"sha256:%s","status":"active"}\n' "$sum" > /var/lib/sindri/recovery/active.json

if TEST_CORRUPT_PACKAGE=1 pizduk update > "$work/corrupt.log" 2>&1; then
  echo "A corrupt package was accepted." >&2
  exit 1
fi
grep -F 'sha256sum:' "$work/corrupt.log"
mkdir /var/lib/pizduk
printf '%s\n' 'canonical collision' > /var/lib/pizduk/history.jsonl
if pizduk update > "$work/collision.log" 2>&1; then
  echo "Conflicting state was accepted." >&2
  exit 1
fi
grep -F 'migration destination already exists' "$work/collision.log"
test "$(dpkg-query -W -f='${Version}' sindri)" = 1.4.0
rm /var/lib/pizduk/history.jsonl
rmdir /var/lib/pizduk

printf '%s\n' '{"protocol_version":"1","request_id":"last-bridge-update","action":"meta.update"}' |
  pizduk machine |
  python3 -c 'import json, sys; out=json.load(sys.stdin); assert out["status"] == "success" and out["data"]["version"] == sys.argv[1], out' "$version"
assert_cli
grep -F '"request_id":"last-bridge-update"' /var/lib/pizduk/history.jsonl
grep -F '"request_id":"pre-migration-history"' /var/lib/pizduk/history.jsonl
grep -Fx 'Original run log' /var/log/pizduk/runs/old-run.log
test -s /var/lib/pizduk/backups/name-migration-1.5.0.json
grep -F '/etc/fail2ban/jail.d/90-pizduk-sshd.local' /var/lib/pizduk/managed-resources.json
grep -F '/var/lib/pizduk/recovery/legacy-state.json' /var/lib/pizduk/recovery/active.json
printf '%s  %s\n' "$sum" /var/lib/pizduk/recovery/legacy-state.json | sha256sum -c -
test ! -e /etc/fail2ban/jail.d/90-sindri-sshd.local
test -f /etc/fail2ban/jail.d/90-pizduk-sshd.local
test ! -e /etc/nginx/conf.d/sindri-cloudflare-real-ip.conf
test -f /etc/nginx/conf.d/pizduk-cloudflare-real-ip.conf
test ! -e /etc/letsencrypt/renewal-hooks/pre/sindri-nginx
test -x /etc/letsencrypt/renewal-hooks/pre/pizduk-nginx
grep -F 'marker=/run/pizduk-nginx-certbot-was-running' /etc/letsencrypt/renewal-hooks/pre/pizduk-nginx

pk serv update
sh "$bootstrap" repair
assert_cli
for baseline in \
  '1.5.0:79a10c6d474f1a61adedefa6957e27ea0f78d3a6b2c4190a5c89b43eee1e4074' \
  '1.6.0:79c778c8dc4ab7f2c2ff8ef045b152c0a115284ddb7f57aaf11dcb8ef506ff03' \
  '1.7.0:bbd7185ef4263edeb63e286653b7400d1f4b9218705179e9eebc93104e7da451' \
  '1.8.2:7bbe98bc6774e9ed02e561e7b4a78b255926406a383ee7ac1343893300a81cb7' \
  '1.8.4:fe79278003ba6c1fc5b764cc43b55689f1e9227edefc2022e4083a94743974e5'; do
  baseline_version=${baseline%%:*}
  baseline_sha=${baseline#*:}
  if ! dpkg --compare-versions "$version" gt "$baseline_version"; then
    continue
  fi
  echo "Testing an update from the published Pizduk package $baseline_version."
  baseline_url="https://github.com/$old_repo/releases/download/pizduk-v$baseline_version/pizduk_${baseline_version}_amd64.deb"
  "$real_curl" -fsSL --retry 3 --connect-timeout 10 "$baseline_url" -o "$work/baseline.deb"
  printf '%s  %s\n' "$baseline_sha" "$work/baseline.deb" | sha256sum -c -
  apt-get -qq remove -y pizduk
  dpkg -i "$work/baseline.deb"
  pizduk version | grep -Fx "Pizduk $baseline_version"
  printf '{"request_id":"previous-pizduk-%s","action":"meta.version","status":"success"}\n' "$baseline_version" >> /var/lib/pizduk/history.jsonl
  pizduk update
  assert_cli
  grep -F "\"request_id\":\"previous-pizduk-$baseline_version\"" /var/lib/pizduk/history.jsonl
done
echo "Final Pizduk migration qualified on $(. /etc/os-release; printf '%s' "$PRETTY_NAME")."
