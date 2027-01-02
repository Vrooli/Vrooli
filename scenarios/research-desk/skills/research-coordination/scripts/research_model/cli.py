"""The command line: the verb registry, one line per command module, under one parser."""

import argparse
import importlib
import json
import sys
from pathlib import Path
from typing import Callable, NamedTuple

from .topic import modelled_topics, research_home, UsageError

# Command modules, each exposing VERBS; a module that adds verbs adds its line here.
MODULES = (
    "status",  # check, status
    "explain",  # explain
    "gaps",  # gaps (actionable worklist)
    "plan",  # plan
    "record",  # move, reading, collect
    "assess",  # assess
    "operator",  # operator (L6)
    "certificate",  # certify
    "proof",  # prove (Closure, L7)
)


class Verb(NamedTuple):
    name: str
    arguments: Callable  # (parser) -> None
    run: Callable  # (home, args) -> (exit code, result)
    show: Callable = lambda result: print(json.dumps(result.get("appended", result), ensure_ascii=False))


def topic_choice(parser) -> None:
    group = parser.add_mutually_exclusive_group()
    group.add_argument("--topic")
    group.add_argument("--all", action="store_true", help="every topic with a model/ folder (the default)")


def one_topic(parser) -> None:
    parser.add_argument("--topic", required=True)


def topics_arg(home: Path, args) -> list[str]:
    if getattr(args, "topic", None):
        return [args.topic]
    names = modelled_topics(home)
    if not names:
        raise UsageError(f"no topic under {home / 'topics'} has a model/MODEL.json")
    return names


def verbs() -> dict:
    table = {}
    for name in MODULES:
        for verb in importlib.import_module(f".{name}", __package__).VERBS:
            if verb.name in table:
                raise RuntimeError(f"verb {verb.name} is registered twice")
            table[verb.name] = verb
    return table


def main(argv: list[str] | None = None, description: str | None = None) -> int:
    ap = argparse.ArgumentParser(description=description, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = ap.add_subparsers(dest="cmd", required=True)
    table = verbs()
    for name, verb in table.items():
        p = sub.add_parser(name)
        p.add_argument("--home", type=Path, help="research home (default $VROOLI_RESEARCH_HOME or ~/.vrooli/research)")
        p.add_argument("--json", action="store_true")
        verb.arguments(p)
    args = ap.parse_args(argv)
    home = research_home(args.home)
    try:
        code, result = table[args.cmd].run(home, args)
    except UsageError as exc:
        print(json.dumps({"error": str(exc)}) if args.json else str(exc), file=sys.stdout if args.json else sys.stderr)
        return 1 if str(exc).startswith("refused") else 2
    except ValueError as exc:
        print(f"bad value: {exc}", file=sys.stderr)
        return 2
    if args.json:
        print(json.dumps(result, indent=2, ensure_ascii=False, default=str))
    else:
        table[args.cmd].show(result)
    return code
