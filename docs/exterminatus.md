# Exterminatus

`pizduk emergency exterminatus` is a dangerous decommission cleanup scenario.

The command must work from an immutable plan built from:

- Docker resources;
- Certbot certificates;
- Pizduk-managed certificate copies;
- users created by Pizduk;
- registered project paths;
- packages installed by Pizduk;
- APT repositories and keys added by Pizduk;
- systemd units created by Pizduk;
- Pizduk backups, recovery bundles, logs and history.

Before execution, Pizduk shows the immutable plan and requires both the phrase
`EXTERMINATUS` and the current hostname. The command removes only resources in
the plan or resources explicitly recorded in managed inventory, reports
already-absent items as skipped, continues after individual failures and
returns a partial-success result when cleanup was incomplete.
