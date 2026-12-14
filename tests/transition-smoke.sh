#!/usr/bin/env sh
# Run only in a disposable Ubuntu container.
set -eu

assets=${1:?release artifacts directory is required}
version=${2:?release version is required}
bootstrap=${3:?source installer is required}
package="$assets/sindri_${version}_amd64.deb"
old_url="https://github.com/psewdon1m/sindri/releases/download/sindri-v1.3.3/sindri_1.3.3_amd64.deb"
old_sha="13d1336e0ad7bfff282291eac852c87be64a9ed6c933a1efee26f6e78b81c9e6"
old_version=1.3.3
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
if ! command -v curl >/dev/null 2>&1 || ! command -v python3 >/dev/null 2>&1 ||
   [ ! -s /etc/ssl/certs/ca-certificates.crt ]; then
  apt-get -qq update
  apt-get -qq install -y curl python3 ca-certificates
fi
real_curl=$(command -v curl)
"$real_curl" -fsSL --retry 3 --connect-timeout 10 "$old_url" -o "$work/old.deb"
printf '%s  %s\n' "$old_sha" "$work/old.deb" | sha256sum -c -

mkdir "$work/http" "$work/bin"
cp "$assets/install.sh" "$work/http/install.sh"
package_url=$(python3 - "$assets" "$work/http" "$base" <<'PY'
import hashlib
import json
import sys
from pathlib import Path

assets, root = map(Path, sys.argv[1:3])
base = sys.argv[3]
manifests = {}
for product in ("sindri", "pizduk"):
    name = f"{product}-release-manifest.json"
    manifest = json.loads((assets / name).read_text())
    assert manifest["product"] == product, manifest
    assert manifest["schema_version"] == 1
    for field in ("installer", "package"):
        asset = manifest[field]
        path = assets / asset["url"].rsplit("/", 1)[-1]
        assert hashlib.sha256(path.read_bytes()).hexdigest() == asset["sha256"], field
    manifest["installer"]["url"] = f"{base}/install.sh"
    (root / name).write_text(json.dumps(manifest))
    manifests[product] = {key: value for key, value in manifest.items() if key != "product"}
assert manifests["sindri"] == manifests["pizduk"]
print(manifests["pizduk"]["package"]["url"])
PY
)

# Only the unpublished package URL is intercepted. The legacy Go updater uses
# normal HTTP to read the mirror fixture and verify the real sealed installer.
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
manifest_url="$base/pizduk-release-manifest.json"

query_version() {
  dpkg-query -W -f='${Version}' sindri
}

assert_cli() {
  test "$(query_version)" = "$version"
  test "$(readlink /usr/bin/sindri)" = pizduk
  test -x /usr/lib/sindri/install.sh
  pizduk version | grep -Fx "Pizduk $version"
  sindri version | grep -Fx "Sindri $version"
  pizduk help fw | grep -F 'pizduk firewall'
  for cli in pizduk sindri; do
    printf '%s\n' '{"protocol_version":"1","request_id":"transition-test","action":"meta.version"}' |
      "$cli" machine |
      python3 -c 'import json, sys; out=json.load(sys.stdin); assert out["protocol_version"] == "1" and out["data"]["version"] == sys.argv[1], out' "$version"
  done
}

echo "Testing a fresh installation through the new manifest."
PIZDUK_MANIFEST_URL="$manifest_url" SINDRI_MANIFEST_URL=http://127.0.0.1:18884/unavailable sh "$bootstrap" install
assert_cli
sh "$bootstrap" status | grep -Fx "Pizduk $version"

echo "Testing updates from the released Sindri $old_version package."
apt-get -qq remove -y sindri
dpkg -i "$work/old.deb"
test "$(query_version)" = "$old_version"
printf '%s\n' '{"request_id":"original-history","action":"meta.version","status":"success"}' >> /var/lib/sindri/history.jsonl
printf '%s\n' '{"users":["transition-test-user"]}' > /var/lib/sindri/managed-resources.json
printf '%s\n' 'legacy recovery fixture' > /var/lib/sindri/recovery/transition-fixture

legacy_manifest="$base/sindri-release-manifest.json"
if TEST_CORRUPT_PACKAGE=1 SINDRI_MANIFEST_URL="$legacy_manifest" sindri update > "$work/bad-update.log" 2>&1; then
  echo "Release installer accepted a corrupt package." >&2
  exit 1
fi
grep -F 'sha256sum:' "$work/bad-update.log"
test "$(query_version)" = "$old_version"
SINDRI_MANIFEST_URL="$legacy_manifest" sindri update
assert_cli
grep -F '"request_id":"original-history"' /var/lib/sindri/history.jsonl
grep -F 'transition-test-user' /var/lib/sindri/managed-resources.json
grep -Fx 'legacy recovery fixture' /var/lib/sindri/recovery/transition-fixture

echo "Testing repeated updates, preserved machine identity and repair."
for cli in pizduk sindri; do
  printf '%s\n' '{"protocol_version":"1","action":"meta.update"}' |
    PIZDUK_MANIFEST_URL="$manifest_url" "$cli" machine |
    python3 -c 'import json, sys; out=json.load(sys.stdin); assert out["status"] == "success" and out["data"]["product"] == sys.argv[1], out' "$cli"
done
rm /usr/bin/sindri
PIZDUK_MANIFEST_URL="$manifest_url" sh "$bootstrap" repair
assert_cli
echo "Transition release qualified on $(. /etc/os-release; printf '%s' "$PRETTY_NAME")."
