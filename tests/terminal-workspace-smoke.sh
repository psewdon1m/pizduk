#!/bin/sh
# Run only inside a disposable Ubuntu container.
set -eu

package=${1:?Pizduk Debian package is required}
export DEBIAN_FRONTEND=noninteractive
export TERM=xterm-256color
# Start headless before adding the explicit graphical clipboard test cases.
unset DISPLAY WAYLAND_DISPLAY XDG_SESSION_TYPE
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

if [ "${2:-}" = --without-universe ]; then
    sources=/etc/apt/sources.list.d/ubuntu.sources
    sed -i '/^Components:/s/ universe//g' "$sources"
    cp "$sources" "$work/sources-before"
    apt-get -qq update
    if apt-cache policy micro | grep 'Candidate:' | grep -v '(none)'; then
        echo 'Micro already has an APT candidate in the configured archives' >&2
        exit 1
    fi
    dpkg -i "$package"
    pk cust editor micro --root
    test "$(readlink -f /usr/bin/editor)" = /usr/bin/micro
    pk cust editor reset --root
    test "$(readlink -f /usr/bin/editor)" = /usr/bin/nano
    cmp "$work/sources-before" "$sources"
    echo 'Verified signed Universe installation with unchanged system APT sources.'
    exit 0
fi

apt-get -qq update
apt-get -qq install -y --no-install-recommends nano sudo python3 >"$work/apt.log" 2>&1 || {
    cat "$work/apt.log" >&2
    exit 1
}
dpkg -i "$package"

account=pizduk-terminal-test
useradd -m -s /bin/bash "$account"
home="/home/$account"
printf '%s\n' "$account ALL=(root) NOPASSWD: ALL" > /etc/sudoers.d/pizduk-terminal-test
chmod 0440 /etc/sudoers.d/pizduk-terminal-test

as_account() {
    runuser -u "$account" -- sudo -n -- "$@"
}

printf '%s\n' "PS1='user-original'" 'export TEST_KEEP_USER=yes' 'export EDITOR=previous VISUAL=previous' > "$home/.bashrc"
printf '%s\n' '[ -z "${BASH_VERSION:-}" ] || . "$HOME/.bashrc"' > "$home/.profile"
chown "$account:$account" "$home/.bashrc" "$home/.profile"
printf '%s\n' "PS1='root-original'" 'export TEST_KEEP_ROOT=yes' > /root/.bashrc
printf '%s\n' '[ -z "${BASH_VERSION:-}" ] || . "$HOME/.bashrc"' > /root/.profile
cp "$home/.bashrc" "$work/user-original"
cp "$home/.profile" "$work/user-login-original"
cp /root/.bashrc "$work/root-original"
cp /root/.profile "$work/root-login-original"

echo 'Checking dry runs and per-account prompt configuration.'
if as_account pk cust prompt kali --test > "$work/plan"; then
    echo 'Expected a dry-run exit code' >&2
    exit 1
else
    test "$?" -eq 12
fi
grep -F '[planned]' "$work/plan"
cmp "$work/user-original" "$home/.bashrc"
cmp "$work/root-original" /root/.bashrc
as_account pk cust prompt kali --root
cmp "$work/user-original" "$home/.bashrc"
grep -F '# >>> pizduk prompt' /root/.bashrc
as_account pk cust prompt reset --root
cmp "$work/root-original" /root/.bashrc

printf '%s\n' 'if syntax_error' >> /root/.bashrc
if as_account pk cust prompt kali > "$work/syntax-error" 2>&1; then
    echo 'Invalid Bash startup file was accepted' >&2
    exit 1
fi
grep -F 'Bash syntax validation failed' "$work/syntax-error"
cmp "$work/user-original" "$home/.bashrc"
cp "$work/root-original" /root/.bashrc

as_account pk cust prompt kali
as_account pk cust prompt kali | grep -F 'already matches'
test "$(stat -c %U "$home/.bashrc")" = "$account"
test "$(grep -c '^# >>> pizduk prompt' "$home/.bashrc")" -eq 1
test "$(grep -c '^# >>> pizduk prompt' /root/.bashrc)" -eq 1
runuser -u "$account" -- bash -lic 'printf "%s\n" "${PS1@P}"' > "$work/user-prompt" 2>/dev/null
bash -lic 'printf "%s\n" "${PS1@P}"' > "$work/root-prompt" 2>/dev/null
python3 - "$work/user-prompt" "$work/root-prompt" "$account" <<'PY'
import re
import sys
from pathlib import Path

for path, name, marker, frame, identity in (
    (sys.argv[1], sys.argv[3], "$", "32", "34"),
    (sys.argv[2], "root", "#", "34", "31"),
):
    raw = Path(path).read_text()
    assert f"\x1b[{frame}m" in raw and f"\x1b[1;{identity}m" in raw, raw
    text = re.sub(r"\x1b\[[0-9;]*m|[\x01\x02]", "", raw)
    assert f"┌──({name}㉿" in text and f"\n└─{marker} " in text, text
PY

as_account pk cust prompt reset --user "$account"
cmp "$work/user-original" "$home/.bashrc"
grep -F '# >>> pizduk prompt' /root/.bashrc
as_account pk cust prompt reset
as_account pk cust prompt reset | grep -F 'already matches'
cmp "$work/root-original" /root/.bashrc
cmp "$work/user-login-original" "$home/.profile"
cmp "$work/root-login-original" /root/.profile

echo 'Checking Micro installation, alternatives and exact rollback.'
mkdir -p "$home/custom-micro"
printf '{\n  "clipboard" : "terminal", "tabsize": 8\n}\n' > "$home/custom-micro/settings.json"
chown -R "$account:$account" "$home/custom-micro"
cp "$home/custom-micro/settings.json" "$work/settings-original"
update-alternatives --query editor > "$work/editor-original"
editor_before=$(readlink -f /usr/bin/editor)
editor_registration=$(sed -n 's/^Value: //p' "$work/editor-original")

as_account env MICRO_CONFIG_HOME="$home/custom-micro" pk cust editor micro
test "$(readlink -f /usr/bin/editor)" = /usr/bin/micro
test "$(stat -c %U "$home/custom-micro/settings.json")" = "$account"
micro -version | grep -F 'Version:'
runuser -u "$account" -- bash -lic 'test "$EDITOR" = micro && test "$VISUAL" = micro' 2>/dev/null
python3 - "$home/custom-micro/settings.json" <<'PY'
import json
import sys
from pathlib import Path
settings = json.loads(Path(sys.argv[1]).read_text())
assert settings == {"clipboard": "internal", "tabsize": 8}, settings
PY
as_account env MICRO_CONFIG_HOME="$home/custom-micro" pk cust editor micro | grep -F 'already matches'

# Reset from a session that no longer specifies the custom Micro directory.
as_account pk cust editor reset
test "$(readlink -f /usr/bin/editor)" = "$editor_before"
update-alternatives --query editor > "$work/editor-after"
cmp "$work/editor-original" "$work/editor-after"
cmp "$work/user-original" "$home/.bashrc"
cmp "$work/user-login-original" "$home/.profile"
cmp "$work/settings-original" "$home/custom-micro/settings.json"
as_account pk cust editor reset | grep -F 'already matches'

echo 'Checking automatic clipboard selection and independent prompt settings.'
update-alternatives --set editor "$editor_registration"
as_account env TERM=xterm-kitty pk cust editor micro
grep -F '"clipboard": "terminal"' "$home/.config/micro/settings.json"
as_account env XDG_SESSION_TYPE=x11 DISPLAY=:88 pk cust editor micro
command -v xclip
grep -F '"clipboard": "external"' "$home/.config/micro/settings.json"
as_account env XDG_SESSION_TYPE=wayland WAYLAND_DISPLAY=wayland-test pk cust editor micro
command -v wl-copy
grep -F '"clipboard": "external"' "$home/.config/micro/settings.json"
as_account pk cust prompt kali
as_account pk cust editor reset
update-alternatives --query editor | grep -Fx 'Status: manual'
grep -F '# >>> pizduk prompt' "$home/.bashrc"
test ! -e "$home/.config/micro/settings.json"
as_account pk cust prompt reset
cmp "$work/user-original" "$home/.bashrc"
cmp "$work/root-original" /root/.bashrc

printf '%s\n' '{"protocol_version":"1","request_id":"terminal-plan","action":"prompt.kali","test":true,"inputs":{"root_only":true}}' > "$work/machine-request"
if pizduk machine < "$work/machine-request" > "$work/machine-result"; then
    exit 1
else
    test "$?" -eq 12
fi
python3 - "$work/machine-result" <<'PY'
import json
import sys
from pathlib import Path
result = json.loads(Path(sys.argv[1]).read_text())
assert result["request_id"] == "terminal-plan" and not result["changed"], result
assert result["steps"] and all(step["status"] == "planned" for step in result["steps"]), result
PY
echo "Terminal workspace qualified on $(. /etc/os-release; printf '%s' "$PRETTY_NAME")."
