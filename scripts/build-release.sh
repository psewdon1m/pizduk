#!/usr/bin/env bash
set -euo pipefail

version="${1:?version is required}"
output="${2:-release-artifacts}"
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
repository="${GITHUB_REPOSITORY:?GITHUB_REPOSITORY is required}"

[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]
[[ "$repository" =~ ^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$ ]]
[[ "$output" = /* ]] || output="$root/$output"
mkdir -p "$output"

make -C "$root" deb VERSION="$version" BUILD_ID="${GITHUB_SHA:-local}"
package="sindri_${version}_amd64.deb"
cp "$root/dist/$package" "$output/"
(
  cd "$output"
  sha256sum "$package" > "$package.sha256"
)

python3 - "$root" "$output" "$repository" "$version" "$package" <<'PY'
import hashlib
import json
import sys
from pathlib import Path

root, output = map(Path, sys.argv[1:3])
repository, version, package = sys.argv[3:]
ref = f"pizduk-v{version}"
repository_url = f"https://github.com/{repository}"
assets = f"{repository_url}/releases/download/{ref}"
package_url = f"{assets}/{package}"
package_sha = hashlib.sha256((output / package).read_bytes()).hexdigest()

installer = (root / "install.sh").read_text(encoding="utf-8")
for key, value in {
    "RELEASE_PACKAGE_VERSION": version,
    "RELEASE_PACKAGE_URL": package_url,
    "RELEASE_PACKAGE_SHA256": package_sha,
}.items():
    placeholder = f"{key}=''"
    if installer.count(placeholder) != 1:
        raise SystemExit(f"Expected one installer placeholder for {key}")
    installer = installer.replace(placeholder, f"{key}='{value}'")
installer_bytes = installer.encode("utf-8")
(output / "install.sh").write_bytes(installer_bytes)
(output / "install.sh").chmod(0o755)

manifest = json.loads((root / "pizduk-release-manifest.json").read_text(encoding="utf-8"))
manifest.update(
    version=version,
    repository={"url": repository_url, "ref": ref, "path": "."},
    installer={"url": f"{assets}/install.sh", "sha256": hashlib.sha256(installer_bytes).hexdigest()},
    package={"url": package_url, "sha256": package_sha},
)
for product in ("pizduk", "sindri"):
    manifest["product"] = product
    (output / f"{product}-release-manifest.json").write_text(
        json.dumps(manifest, indent=2) + "\n", encoding="utf-8"
    )
PY
