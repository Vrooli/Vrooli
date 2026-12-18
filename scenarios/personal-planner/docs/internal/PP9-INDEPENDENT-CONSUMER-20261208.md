# PP9 independent Portfolio reader — 2026-12-08

## Result

Recorded at 2026-12-08 05:43 UTC.

The Portfolio owner CLI emitted its `portfolio.schedule-projection` v1 for
authorized line O10. A standalone Python standard-library JSON consumer read
the command output twice and checked the contract envelope, date semantics,
completeness, item identities, repeat revision and a useful aggregate. The
two reads had the same revision (`sha256:0e87ba650a9a4e5f25e8779f11cd126d68fb6834f9e81723e90dec8e8d9f266c`)
and five items. The consumer computed one blocked and four later items, four
dependency edges, and confirmed the projection was fresh. Item titles and
other content were not emitted or stored in this receipt.

The consumer was a separate process with no Planner client or Planner import:

```python
cmd = ["python3", "~/.vrooli/portfolio/steward/bin/steward.py",
       "portfolio-projection", "--line", "O10"]
projection = json.loads(subprocess.run(cmd, check=True, capture_output=True,
                                       text=True).stdout)
assert projection["contract"] == "portfolio.schedule-projection"
assert projection["version"] == 1
assert projection["dateSemantics"] == "date-only"
assert projection["completeness"] == "complete"
```

The full read-only producer invocation is independently callable as:

```sh
python3 ~/.vrooli/portfolio/steward/bin/steward.py \
  portfolio-projection --line O10
```

## What this proves

- A second, standalone consumer can parse and use the versioned projection.
- The producer CLI can be invoked directly without using Planner's refresh
  handler or the Planner transport.
- Repeated reads preserve the same source revision and facts in this run.

## What remains open

- The stricter producer gate requires evidence that Portfolio schedules and
  publishes while Planner and its transport are down. This bounded run did not
  stop or inspect those services, so it does not pass that gate.
- O10's current projection has no target dates on any of its five items. It
  therefore cannot support a real dated scheduling decision. The source
  remains useful for dependencies and status, but a date-based plan needs a
  different authorized source fact or a producer-owned dated projection.
- This consumer run does not prove a human scheduling improvement, and it does
  not mutate Portfolio or Planner state.
