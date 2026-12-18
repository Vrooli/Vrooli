---
name: "compute-manager"
description: "Rent, track and retire remote compute: request a remote server or GPU instance, see what it costs and how much of the compute ceiling is used, check release receipts, and reconcile instances against the provider so nothing leaks."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  status: "active"
  modes: ["tools"]
  tags: ["compute-manager", "remote-compute", "gpu", "server", "rent", "cloud-instance", "cost", "metering", "reconcile"]
  requires:
    scenarios: ["compute-manager"]
    commands: ["compute-manager instance request"]
  origin:
    kind: "authored"
---

## compute-manager

Instances are provisioned through intents and metered; the provider's list is reconciled against the ledger.

| You want | Command |
|---|---|
| Request an instance | `compute-manager instance request` |
| What is running | `compute-manager instance list`, `compute-manager instance get` |
| What it costs | `compute-manager meter usage`, `compute-manager meter reservations`, `compute-manager meter ceiling` |
| Check a release | `compute-manager instance get <id>` returns the latest receipt, including expiry. Use `compute-manager instance release-receipt <key>` for an exact operation. |
| Adopt a host you already own | `compute-manager instance adopt` |
| Find orphaned or leaked instances | `compute-manager reconcile run`, `compute-manager reconcile list` |

Run `compute-manager <group> <command> --help` for flags.

Provider setup, reconciliation and quarantine require a verified local operator. Ask that operator to review a provider-only finding. Quarantine records the review state. The resource stays in place and charges may continue.

For a confirmed owner release, preserve the original request key and check its receipt. An ambiguous result requires investigation. Never issue another deletion with a fresh key. Releasing an adopted VPS only disconnects its Bridge attachment. The external provider keeps billing.
