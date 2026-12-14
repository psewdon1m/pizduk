#!/usr/bin/env sh
set -eu

ACTION="${1:-install}"
DEFAULT_MANIFEST_URL="https://github.com/psewdon1m/sindri/releases/download/pizduk-current/pizduk-release-manifest.json"
RENAMED_MANIFEST_URL="https://github.com/psewdon1m/pizduk/releases/download/pizduk-current/pizduk-release-manifest.json"
LEGACY_MANIFEST_URL="https://github.com/psewdon1m/sindri/releases/download/sindri-current/sindri-release-manifest.json"

# The release builder seals these values in the installer attached to a versioned tag.
RELEASE_PACKAGE_VERSION=''
RELEASE_PACKAGE_URL=''
RELEASE_PACKAGE_SHA256=''

require_root() {
  [ "$(id -u)" -eq 0 ] || { echo "Pizduk installation must run as root." >&2; exit 4; }
}

validate_ubuntu() {
  [ -r /etc/os-release ] || { echo "Cannot identify operating system." >&2; exit 3; }
  # shellcheck disable=SC1091
  . /etc/os-release
  [ "${ID:-}" = "ubuntu" ] || { echo "Unsupported operating system: ${PRETTY_NAME:-unknown}" >&2; exit 3; }
  case "${VERSION_ID:-}" in 22.04|24.04|26.04) ;; *) echo "Unsupported Ubuntu version: ${VERSION_ID:-unknown}" >&2; exit 3 ;; esac
  [ "$(uname -m)" = "x86_64" ] || { echo "Pizduk currently supports amd64 only." >&2; exit 3; }
}

fetch_manifest() {
  case "$1" in
    https://*|http://localhost:*|http://127.0.0.1:*|http://\[::1\]:*) ;;
    *) echo "Release manifest URLs must use HTTPS." >&2; return 1 ;;
  esac
  curl -sSL --proto '=https,http' --proto-redir '=https' --retry 3 --connect-timeout 10 \
    --write-out '%{http_code}' -o "$2" "$1"
}

discover_package() {
  manifest=$1
  manifest_override=${PIZDUK_MANIFEST_URL:-${SINDRI_MANIFEST_URL:-}}
  if [ -n "$manifest_override" ]; then
    http_status=$(fetch_manifest "$manifest_override" "$manifest")
  else
    http_status=$(fetch_manifest "$DEFAULT_MANIFEST_URL" "$manifest")
    if [ "$http_status" = 404 ]; then
      http_status=$(fetch_manifest "$RENAMED_MANIFEST_URL" "$manifest")
    fi
    if [ "$http_status" = 404 ]; then
      http_status=$(fetch_manifest "$LEGACY_MANIFEST_URL" "$manifest")
    fi
  fi
  [ "$http_status" = 200 ] || { echo "Release manifest returned HTTP $http_status." >&2; return 1; }

  fields=$(python3 - "$manifest" <<'PY'
import json
import re
import sys
from urllib.parse import urlparse

with open(sys.argv[1], encoding="utf-8") as handle:
    manifest = json.load(handle)
package = manifest.get("package") or {}
version = str(manifest.get("version") or "")
url = str(package.get("url") or "")
checksum = str(package.get("sha256") or "").removeprefix("sha256:").lower()
if manifest.get("schema_version") != 1 or manifest.get("product") not in ("pizduk", "sindri"):
    raise SystemExit("Downloaded release manifest is invalid.")
if not re.fullmatch(r"\d+\.\d+\.\d+", version):
    raise SystemExit("Downloaded release version is invalid.")
parsed = urlparse(url)
if parsed.scheme != "https" or parsed.netloc != "github.com" or any(character.isspace() for character in url):
    raise SystemExit("The package must be downloaded from GitHub over HTTPS.")
if not re.fullmatch(r"[a-f0-9]{64}", checksum):
    raise SystemExit("Downloaded package checksum is invalid.")
print(version, url, checksum, sep="\n")
PY
)
  package_version=$(printf '%s\n' "$fields" | sed -n '1p')
  package_url=$(printf '%s\n' "$fields" | sed -n '2p')
  package_sha=$(printf '%s\n' "$fields" | sed -n '3p')
}

download_package() {
  if [ -n "$RELEASE_PACKAGE_VERSION" ]; then
    package_version=$RELEASE_PACKAGE_VERSION
    package_url=$RELEASE_PACKAGE_URL
    package_sha=$RELEASE_PACKAGE_SHA256
  else
    discover_package "$temporary/manifest.json"
  fi
  package_path="$temporary/sindri.deb"
  curl -fsSL --proto '=https' --proto-redir '=https' --retry 3 --connect-timeout 10 "$package_url" -o "$package_path"
  printf '%s  %s\n' "$package_sha" "$package_path" | sha256sum -c - >/dev/null
  if [ "$(dpkg-deb --field "$package_path" Package)" != sindri ] ||
     [ "$(dpkg-deb --field "$package_path" Version)" != "$package_version" ] ||
     [ "$(dpkg-deb --field "$package_path" Architecture)" != amd64 ]; then
    echo "The downloaded package does not match the transition release." >&2
    return 1
  fi
}

install_pizduk() {
  require_root
  validate_ubuntu
  if [ "$(dpkg-query -W -f='${db:Status-Status}' pizduk 2>/dev/null || true)" = installed ]; then
    echo "The Pizduk package is already installed. Use pizduk update for its release channel." >&2
    exit 3
  fi

  if ! command -v curl >/dev/null 2>&1 || ! command -v python3 >/dev/null 2>&1 ||
     [ ! -s /etc/ssl/certs/ca-certificates.crt ]; then
    apt-get update
    DEBIAN_FRONTEND=noninteractive apt-get install -y ca-certificates curl python3
  fi
  temporary=$(mktemp -d)
  trap 'rm -rf "$temporary"' EXIT
  trap 'exit 1' INT TERM
  download_package

  installed_version=$(dpkg-query -W -f='${Version}' sindri 2>/dev/null || true)
  if [ -n "$installed_version" ] && dpkg --compare-versions "$installed_version" gt "$package_version"; then
    echo "Refusing to downgrade the installed package from $installed_version to $package_version." >&2
    exit 3
  fi
  if [ "$ACTION" = repair ] || { [ "$installed_version" = "$package_version" ] && [ ! -x /usr/bin/pizduk ] && [ -n "$RELEASE_PACKAGE_VERSION" ]; }; then
    set -- --reinstall
  else
    set --
  fi
  DEBIAN_FRONTEND=noninteractive apt-get install -y "$@" "$package_path"

  binary=/usr/bin/pizduk
  if [ ! -x "$binary" ] && [ -z "$RELEASE_PACKAGE_VERSION" ]; then
    binary=/usr/bin/sindri
  fi
  if [ "${PIZDUK_MANAGED_INSTALL:-${SINDRI_MANAGED_INSTALL:-0}}" != 1 ]; then
    "$binary" init
  fi
  "$binary" version
}

case "$ACTION" in
  install|update|repair) install_pizduk ;;
  status)
    if command -v pizduk >/dev/null 2>&1; then
      pizduk version
    elif command -v sindri >/dev/null 2>&1; then
      sindri version
    else
      echo "Pizduk is not installed"
      exit 1
    fi
    ;;
  help|--help|-h) echo "Usage: install.sh install|update|repair|status" ;;
  *) echo "Unknown Pizduk installer action: $ACTION" >&2; exit 2 ;;
esac
