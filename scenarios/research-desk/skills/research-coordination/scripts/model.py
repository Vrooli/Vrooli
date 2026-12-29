#!/usr/bin/env python3
"""Evaluate research topic models (docs/concepts/MODEL.md): validate them, write STATUS.json, say each next move.

Usage:
  model.py check   [--home H] [--topic T | --all] [--json]
  model.py status  [--home H] [--topic T | --all] [--out DIR] [--json]
  model.py explain [--home H] --topic T [--focused] [--json]
  model.py plan    [--home H] --topics A,B --hours N --owners N [--json]
  model.py move    [--home H] --topic T --ws ID --did MOVE [--reason TEXT] [--hours N] [--window W] [--by WHO]
  model.py reading [--home H] --topic T --ws ID --reading R --metric M --value V --unit U --source PATH [--field K=V]
  model.py collect [--home H] [--topic T | --all] [--json]
  model.py assess --input BUCKETS.json [--json]
  model.py certify [--home H] [--topic T | --all] (--stale | --shadow TREE [--jobs N] [--keep DIR]) [--json]

`status --out DIR` writes DIR/<topic>/STATUS.json and README.md and leaves the topic alone. `certify --stale` lists the
topics whose certificate is older than the installed checker, unverified or missing; `certify --shadow TREE` runs a
candidate tree over every topic and lists the claims that would change. Exit 0 when clean, 1 when a model has
problems or Lean refused, 2 on bad usage.
"""

import datetime as dt  # noqa: F401  (result_contract reads model.dt)
import hashlib  # noqa: F401  (mission_check reads model.hashlib)
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
# The names sibling scripts read as model.X.
from model_collectors import deliverables  # noqa: E402,F401
from research_model.cli import main as _main  # noqa: E402
from research_model.context import budget_stale  # noqa: E402,F401
from research_model.plan import plan, urgency  # noqa: E402,F401
from research_model.quantities import iso, parse_time  # noqa: E402,F401
from research_model.record import append_line, cmd_collect  # noqa: E402,F401
from research_model.rules import MOVE_LABEL, PUSH_LABEL  # noqa: E402,F401
from research_model.interventions import assess  # noqa: E402,F401
from research_model.status import README_END, README_START, blocking, cmd_status, compute, evaluate  # noqa: E402,F401
from research_model.topic import Topic, UsageError, model_dir, research_home  # noqa: E402,F401


def main(argv: list[str] | None = None) -> int:
    return _main(argv, description=__doc__)


if __name__ == "__main__":
    sys.exit(main())
