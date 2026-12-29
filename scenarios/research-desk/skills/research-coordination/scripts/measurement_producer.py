#!/usr/bin/env python3
"""Produce a provenance-bearing value for EO1's computed-measures dimension."""
from __future__ import annotations

import argparse
import hashlib
import json
from pathlib import Path
import sys
from datetime import datetime, timezone


def audit(home: Path) -> dict:
    root = home / "topics"
    sources = []
    topic_count = dimension_count = measured = 0
    for model_path in sorted(root.glob("*/model/MODEL.json")):
        if model_path.parent.parent.is_symlink():
            continue
        data = model_path.read_bytes()
        model = json.loads(data)
        dimensions = [d for d in model.get("dimensions", [])
                      if isinstance(d, dict) and isinstance(d.get("id"), str)]
        topic_count += 1
        dimension_count += len({d["id"] for d in dimensions})
        measured += sum(any("command" in key.lower() for key in d) for d in dimensions)
        sources.append({"path": model_path.relative_to(home).as_posix(),
                        "sha256": hashlib.sha256(data).hexdigest()})
    if not sources:
        raise ValueError(f"no real topic MODEL.json sources under {root}")
    canonical = json.dumps(sources, sort_keys=True, separators=(",", ":")).encode()
    return {"topic_count": topic_count, "dimension_count": dimension_count,
            "dimensions_with_measuring_command": measured, "sources": sources,
            "source_sha256": hashlib.sha256(canonical).hexdigest()}


def produce(home: Path) -> dict:
    facts = audit(home.resolve())
    if facts["dimension_count"] <= 0:
        raise ValueError("dimension count must be positive")
    return {
        "contract": "research-measurement/v1",
        "topic_id": "experiment-operations",
        "workstream_ids": ["EO1"],
        "dimension_id": "computed-measures",
        "unit": "dimensions",
        "value": facts["dimensions_with_measuring_command"],
        "target": {"op": ">=", "value": facts["dimension_count"]},
        "observed_at": datetime.now(timezone.utc).isoformat().replace("+00:00", "Z"),
        "producer": {"id": "research-desk.measurement-producer", "revision": "v1"},
        "source": {"kind": "topic-model-audit", "locator": str(home.resolve() / "topics"),
                   "sha256": facts["source_sha256"], "topic_count": facts["topic_count"],
                   "dimension_count": facts["dimension_count"]},
        "idempotency_key": f"computed-measures:{facts['source_sha256']}:{facts['dimensions_with_measuring_command']}",
    }


def validate_event(home: Path, event: dict) -> None:
    """Reject a producer event unless its declared facts match current source bytes."""
    facts = audit(home.resolve())
    expected = {
        "contract": "research-measurement/v1",
        "topic_id": "experiment-operations",
        "workstream_ids": ["EO1"],
        "dimension_id": "computed-measures",
        "unit": "dimensions",
        "value": facts["dimensions_with_measuring_command"],
        "target": {"op": ">=", "value": facts["dimension_count"]},
        "producer": {"id": "research-desk.measurement-producer", "revision": "v1"},
        "source": {"kind": "topic-model-audit", "locator": str(home.resolve() / "topics"),
                   "sha256": facts["source_sha256"], "topic_count": facts["topic_count"],
                   "dimension_count": facts["dimension_count"]},
    }
    if any(event.get(key) != value for key, value in expected.items()):
        raise ValueError("measurement event does not match the current topic MODEL sources")


def main() -> int:
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--home", type=Path, required=True)
    p.add_argument("--effort-ref", help="Emit an Agent Manager signal request for this enrolled effort")
    p.add_argument("--run-id", help="Required run attribution for --effort-ref")
    args = p.parse_args()
    try:
        event = produce(args.home)
        validate_event(args.home, event)
        if args.effort_ref:
            if not args.run_id:
                raise ValueError("--run-id is required with --effort-ref")
            request = {
                "effortRef": args.effort_ref,
                "kind": "measurement",
                "runId": args.run_id,
                "measurement": {
                    "topicId": event["topic_id"], "workstreamIds": event["workstream_ids"],
                    "dimensionId": event["dimension_id"], "value": event["value"],
                    "unit": event["unit"], "targetOp": event["target"]["op"],
                    "targetValue": event["target"]["value"], "observedAt": event["observed_at"],
                    "producerId": event["producer"]["id"], "producerRevision": event["producer"]["revision"],
                    "sourceLocator": event["source"]["locator"], "sourceSha256": event["source"]["sha256"],
                    "idempotencyKey": event["idempotency_key"],
                },
            }
            print(json.dumps(request, sort_keys=True))
        else:
            print(json.dumps(event, sort_keys=True))
    except (OSError, ValueError, json.JSONDecodeError) as exc:
        print(f"measurement producer: {exc}", file=sys.stderr)
        return 2
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
