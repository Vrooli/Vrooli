"""Check one speaker's post-trim clip placements before adding stems."""
import argparse
import json
import math
from pathlib import Path


def check_joins(clips):
    if not clips:
        raise ValueError("Supply at least one voice clip")
    joins = []
    end = 0
    previous = None
    for clip in clips:
        start, duration = clip["at"], clip["duration"]
        if not (math.isfinite(start) and math.isfinite(duration)
                and start >= 0 and duration > 0):
            raise ValueError(f"Invalid placement {clip}")
        if previous is not None:
            gap = round(start - end, 6)
            joins.append(dict(before=previous, after=clip["id"], gap_s=gap))
        previous = clip["id"]
        end = start + duration
    return joins


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("placements", type=Path)
    joins = check_joins(json.loads(parser.parse_args().placements.read_text()))
    print(json.dumps(joins, indent=2))
    raise SystemExit(int(any(join["gap_s"] < 0 for join in joins)))
