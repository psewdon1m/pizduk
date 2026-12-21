# JSON Protocol

Start machine mode with `pk machine` or `pizduk machine`.

The process reads one JSON request from stdin and writes one JSON response to
stdout. CLI aliases resolve to the same action IDs.

## Request

```json
{
  "protocol_version": "1",
  "request_id": "req-8472",
  "action": "firewall.open",
  "test": true,
  "inputs": {
    "port": 80,
    "protocol": "tcp"
  }
}
```

Only registered `action` values are accepted. Arbitrary shell commands are not part of the protocol.

CLI grouping and aliases preserve existing action IDs. Send `meta.help` to
discover each action's canonical `cli_path` and `cli_aliases`. Send
`meta.status` for local Pizduk status and the release-channel check.

The CLI help labels `low`, `mid` and `high` correspond to `read`, `change`
and `dangerous` in machine metadata.

Fail2ban registers `firewall.fail2ban.status`, `firewall.fail2ban.on`,
`firewall.fail2ban.off`, `firewall.fail2ban.banlist`,
`firewall.fail2ban.reload` and `firewall.fail2ban.unban`. The `banlist`
and `unban` actions accept an optional `jail`, which defaults to `sshd`.
`unban` also requires `ip`, a single IPv4 or IPv6 address.
[Fail2ban command reference](commands.md#fail2ban)

`user.status` returns `data.users` with `username`, `uid`, `root`,
`sudo` and `ssh` per local account and `data.ssh_service` for the service
state. Run with administrative privileges to check protected access settings.
`user.ssh_key_add` takes `username` and `public_key`. Omitted values are
returned as `input_required`, beginning with available users. Successful
requests report the key's fingerprint.
`system.ssh_password_off` takes no inputs and uses the high-risk approval
flow. [SSH access checks](commands.md#ssh-password-authentication)

## Successful test plan

A successful dry run of a change returns `status: "success"` with process
exit code `12`. The response for the example request includes these fields.

```json
{
  "protocol_version": "1",
  "request_id": "req-8472",
  "status": "success",
  "action": "firewall.open",
  "changed": false,
  "message": "Port 80/tcp would be opened"
}
```

## Missing input

```json
{
  "protocol_version": "1",
  "request_id": "req-1",
  "status": "input_required",
  "action": "firewall.open",
  "fields": [
    {
      "name": "port",
      "type": "integer",
      "minimum": 1,
      "maximum": 65535,
      "required": true,
      "prompt": "Which port should be opened?"
    }
  ]
}
```

## Approval required

Dangerous non-test actions first return `approval_required` with a short-lived
one-time approval ID and a plan hash. Re-submit the same action and inputs with
both values to execute the approved plan. Approval IDs are persisted with a
five-minute lifetime, are bound to the action and exact plan, and cannot be
reused. A caller cannot manufacture an approval ID.

Machine mode accepts exactly one JSON object, rejects unknown fields and input
names, and does not coerce fractional numbers into integers. Human prompts and
progress rendering are intentionally available only in regular CLI mode.
