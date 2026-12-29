"""Offline dictionary regression screen. Never authorizes serving.

Run with PLAN RECORDS --evidence PATH_TO_AUDIO_TOOLS_EVIDENCE.
Use compare-dictation inputs plus dictionary_terms in the plan, absolute
audio paths, explicit hypothesis_text and a near condition for confusable
speech without requested terms. Output indices follow plan order (zero based).
Exit 0 means no observed regression, 1 rejects, 2 means invalid evidence.
"""
import argparse
from collections import defaultdict
from hashlib import sha256
import json
from pathlib import Path
import subprocess
import tempfile

from audio_dictionary import compare
from audio_replay import _load


def _key(row):
    return row["condition"], row["case_key"]


def _policy(report, route, refs):
    errors = {}
    for group, routes in report["after_default_unary_text_policy"]["conditions"].items():
        for row in routes[route]["paired_cases"]:
            key = group, row["case_key"]
            count = row["errors"]
            if (key in errors or row["no_target"] is not (not refs[key])
                    or type(count) is not int or count < 0 or (not refs[key] and count > 1)):
                raise ValueError("invalid policy row")
            errors[key] = count
    if errors.keys() != refs.keys():
        raise ValueError("incomplete policy evidence")
    return errors


def screen(plan, records, report):
    routes, base = plan["routes"], plan["baseline"]
    terms = plan["dictionary_terms"]
    if (report["routes"] != routes or report["baseline"] != base or len(routes) < 2
            or not isinstance(terms, list)):
        raise ValueError("invalid comparison")
    refs = {_key(c): c["reference_text"] for c in plan["cases"]}
    if len(refs) != len(plan["cases"]) or all(refs.values()):
        raise ValueError("duplicate or absent control")
    texts = {route: {} for route in routes}
    for record in records:
        arm, key = texts[record["route_id"]], _key(record)
        if key in arm:
            raise ValueError("duplicate producer row")
        arm[key] = record["hypothesis_text"]

    old = _policy(report, base, refs)
    results = []
    for route in sorted(routes.keys() - {base}):
        new = _policy(report, route, refs)
        raw = compare(terms, refs, texts[base], texts[route])
        flags = defaultdict(list)
        controls = defaultdict(list)
        near = False
        for key, row in zip(refs, raw["cases"], strict=True):
            i = row["index"]
            for field in ("lost", "new_unexpected", "new_folded_extra"):
                if row[field]:
                    flags[field].append(i)
            if refs[key]:
                near |= key[0] == "near" and not row["requested"]
                if row["exact_lost"]:
                    flags["speech_exact_lost"].append(i)
                if new[key] > old[key]:
                    flags["policy_speech_worse"].append(i)
            else:
                if old[key]:
                    controls["baseline"].append(i)
                if new[key]:
                    controls["candidate"].append(i)
                if new[key] > old[key]:
                    flags["new_policy_release"].append(i)
                if new[key] < old[key]:
                    controls["prevented"].append(i)
        if not near or not raw["totals"]["requested"]:
            raise ValueError("missing speech controls or targets")
        results.append(dict(fingerprint=routes[route], raw=raw["totals"],
                            policy_controls=controls, regressions=flags, reject=bool(flags)))
    return dict(scope="offline-relative-only", attempts_per_route=len(refs), candidates=results)


def run(plan, records, evidence):
    inputs = {"plan": plan.read_bytes(), "records": records.read_bytes()}
    with tempfile.TemporaryDirectory() as directory:
        root = Path(directory)
        for name, data in inputs.items():
            (root / name).write_bytes(data)
        proc = subprocess.run([evidence.resolve(), "compare-dictation", "--plan", root / "plan",
                               "--records", root / "records", "--paired-cases", "--text-policy"],
                              capture_output=True, check=True)
    rows = map(_load, inputs["records"].splitlines())
    result = screen(_load(inputs["plan"]), rows, _load(proc.stdout))
    result["sha256"] = {name: sha256(data).hexdigest() for name, data in inputs.items()}
    result["sha256"]["evidence"] = sha256(evidence.read_bytes()).hexdigest()
    return result


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("plan", type=Path)
    parser.add_argument("records", type=Path)
    parser.add_argument("--evidence", type=Path, required=True)
    args = parser.parse_args()
    try:
        result = run(**vars(args))
    except (KeyError, TypeError, ValueError, OSError, subprocess.CalledProcessError):
        parser.error("invalid inputs or failed compare-dictation")
    print(json.dumps(result, sort_keys=True))
    raise SystemExit(int(any(c["reject"] for c in result["candidates"])))
