"""The checklist intervention selector over condition buckets."""

import json
from pathlib import Path

from .cli import Verb
from .interventions import assess
from .topic import UsageError


def arguments(parser):
    parser.add_argument("--input", required=True, type=Path, help="JSON object with a scopes array of condition buckets")


def run(home, args):
    try:
        source = json.loads(args.input.read_text(encoding="utf-8"))
        scopes = source["scopes"]
        return 0, {"matches": assess(scopes)}
    except (OSError, json.JSONDecodeError, KeyError, TypeError, ValueError) as exc:
        raise UsageError(f"refused intervention buckets: {exc}") from exc


VERBS = (Verb("assess", arguments, run),)
