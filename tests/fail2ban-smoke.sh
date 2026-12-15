#!/bin/sh
# Run only in a disposable Ubuntu container.
set -eu

package=${1:?Pizduk Debian package is required}
export DEBIAN_FRONTEND=noninteractive
dpkg -i "$package"

mkdir -p /etc/ssh/sshd_config.d /etc/fail2ban/action.d /etc/fail2ban/jail.d
printf 'Port 2222\n' > /etc/ssh/sshd_config.d/90-pizduk-test.conf
cat > /etc/fail2ban/action.d/pizduk-smoke.conf <<'ACTION'
[Definition]
actionstart = /bin/true
actionstop = /bin/true
actioncheck = /bin/true
actionban = /bin/true
actionunban = /bin/true
ACTION
cat > /etc/fail2ban/jail.d/50-pizduk-smoke.local <<'JAIL'
[sshd]
action = pizduk-smoke
JAIL

# The container has no systemd as PID 1. Forward the unit operations to the
# real Fail2ban daemon and use a marker to track the requested boot policy.
cat > /usr/local/bin/systemctl <<'SYSTEMCTL'
#!/bin/sh
set -eu
enabled=/run/pizduk-smoke-fail2ban-enabled
active() { command -v fail2ban-client >/dev/null && fail2ban-client ping >/dev/null 2>&1; }
case "$1" in
  show)
    boot=disabled
    service=inactive
    if [ -f "$enabled" ]; then boot=enabled; fi
    if active; then service=active; fi
    printf 'LoadState=loaded\nActiveState=%s\nUnitFileState=%s\n' "$service" "$boot"
    ;;
  is-active) active ;;
  start) fail2ban-client start ;;
  stop) if active; then fail2ban-client stop; fi ;;
  enable) : > "$enabled" ;;
  disable)
    test "$2" = --now
    if active; then fail2ban-client stop; fi
    rm -f "$enabled"
    ;;
  *) exit 1 ;;
esac
SYSTEMCTL
chmod 0755 /usr/local/bin/systemctl

pk fw fail2ban status | grep -Fx 'Fail2ban is not installed'
pk fw fail2ban on
profile=/etc/fail2ban/jail.d/90-pizduk-sshd.local
grep -Fx 'port = 2222' "$profile"
grep -Fx 'findtime = 10m' "$profile"
grep -Fx 'maxretry = 5' "$profile"
grep -Fx 'bantime = 1h' "$profile"

fail2ban-client set sshd banip 192.0.2.20 2001:db8::1
pk fw fail2ban reload
pk fw fail2ban banlist | grep -F '192.0.2.20'
pk fw fail2ban bans sshd | grep -F '2001:db8::1'
pk fw fail2ban unban 2001:db8::1 | grep -Fx 'IP unbanned from the selected jail'
pk fw fail2ban unban 2001:db8::1 | grep -Fx 'IP was not banned in the selected jail'
pk fw fail2ban banlist | grep -F '192.0.2.20'
pk fw fail2ban unban 192.0.2.20 sshd | grep -Fx 'IP unbanned from the selected jail'

python3 - <<'PY'
import json
import subprocess


def run(action, approval=None):
    request = {"protocol_version": "1", "action": f"firewall.fail2ban.{action}"}
    if approval:
        request["approval"] = approval
    result = subprocess.run(["pk", "machine"], input=json.dumps(request), text=True, capture_output=True)
    return json.loads(result.stdout)


unchanged = run("on")
assert unchanged["status"] == "success" and not unchanged["changed"], unchanged
status = run("status")
assert status["data"]["sshd_active"] and status["data"]["unit_file_state"] == "enabled", status

pending = run("off")
assert pending["status"] == "approval_required", pending
assert run("status")["data"]["sshd_active"]
stopped = run("off", {"approval_id": pending["approval_id"], "plan_hash": pending["plan_hash"]})
assert stopped["status"] == "success" and stopped["changed"], stopped
status = run("status")
assert status["data"]["service_state"] == "inactive" and status["data"]["unit_file_state"] == "disabled", status
PY

test -s "$profile"
printf 'Fail2ban qualified on %s with %s.\n' "$(. /etc/os-release; printf '%s' "$PRETTY_NAME")" "$(fail2ban-client --version)"
