# design-proposal — the tooling behind the spine

The one owner-facing command that turns a work folder into a grounded, checked, registered, assessed
proposal. Read [`docs/design/design-proposal.md`](../../docs/design/design-proposal.md) for the loop and
[`templates/design/proposal/README.md`](../../templates/design/proposal/README.md) for the config.

```sh
python3 tools/design-proposal/propose.py run --folder <work-folder> --label v1
#   --entry index.html (default)   --allow-ungrounded   --json
```

It does four things and adds no fifth:

1. **Ground** — reads `proposal.json`; refuses a proposal whose `grounding.artifacts` are missing
   (`--allow-ungrounded` overrides, and the output says so).
2. **Check** — runs the declared `validators.mechanical.checks` over the entry through
   `tools/assessment/checks.py`; a check that cannot read the artifact abstains.
3. **Register** — pins the exact version in `tools/deliverable-records` (the folder is its own owner
   home: records live under `<folder>/.deliverables`).
4. **Assess** — records each check as a reading and reports the number and whether it may close
   (`tools/assessment`). A check-only number steers the next attempt; it never closes work.

It stores nothing of its own: the ledger is `deliverable-records`, the rules are `sensors.json`, the
number is `assessment`, the config is `templates/design/proposal`. RCL and device-control are the
config's knobs, not requirements.

## Tests

```sh
python3 tools/design-proposal/test_propose.py
```

Covers a grounded proposal registering with passing checks, and the capture-first refusal of an
ungrounded one.
