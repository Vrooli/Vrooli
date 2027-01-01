"""Check the Atlas fixture or a path export with the repository's pinned Lean runner."""
import argparse
import hashlib
import json
import re
import subprocess
import sys
from functools import lru_cache
from pathlib import Path

HERE = Path(__file__).resolve().parent
UI = HERE.parent / "ui/src/atlas"
TOOLS = HERE.parents[2] / "tools"
sys.path.insert(0, str(TOOLS / "lean-runner"))
import lean_runner as runner

KERNEL = TOOLS / "plan-kernel/Kernel.lean"
RULES = HERE / "Compass.lean"
BOUND = HERE / "Bound.lean"
NEGATIVES = {
    "Triple credit for a shared budget": "units budget selected ids = 6600000",
    "Missing receipts treated as a zero": "paid budget posted (fun _ => true) ids = some 10000",
    "Starting after the earliest prerequisite": "ready [some 9, some 12] = some 9",
    "Omitted prerequisite": "valid [broker, queue, desk] = true",
    "Two jobs on one crew at once": "serial 52 0 [broker, broker] = true",
    "Adding overlapping sales": "gains 0 [149065, 262276, 278708] = 690049",
    "Missing receipt permits transfer": "simulate true true = .passed",
    "A successful normal run suffices": "classify target 5 (some (rehearse target 7 false)) = .validatedMock",
    "A revised draft keeps the old verdict": "classify {target with draftRevision := 3} 7 (some evidence) = .validatedMock",
    "Expired evidence still qualifies": "classify target 8 (some evidence) = .validatedMock",
}


def check(condition, note):
    if not condition:
        raise ValueError(note)


def digest(data):
    return hashlib.sha256(data).hexdigest()


def natural(n):
    check(type(n) is int and n >= 0, "Expected a nonnegative integer")
    return str(n)


def array(parts):
    return "[" + ",".join(parts) + "]"


def verify_guards(data):
    seat, maintenance, calibration = data["views"]
    check(seat == dict(markets=["Seat access"], paid=0.25, time=19, tam=1600000, revenue=4000),
          "Seat handoff market or rollup changed")
    check(maintenance["paid"] == 0 and calibration["paid"] is None, "Unknown and zero conflated")
    cases = set()
    tests = []
    for row in data["runs"]:
        guard, missing = json.dumps(row["guard"]), json.dumps(row["missing"])
        check({guard, missing} <= {"true", "false"}, "Invalid simulation switches")
        cases.add((row["mode"], guard, missing))
        label = {"Held": "held", "Passed": "passed", "Counterexample": "counterexample"}[row["result"]]
        check(row["writes"] == int(label != "held"), "Unexpected mock write")
        tests.append(f"simulate {guard} {missing} = .{label}")
    check(len(cases) == len(tests) == 8, "Incomplete mock matrix")
    return "theorem mockParity : " + " ∧ ".join(tests) + " := by decide"


def route_claim(label, route):
    """Translate closed data only. Never interpolate user-authored text into Lean."""
    options = route["options"]
    items = route["items"]
    index = {row["id"]: i for i, row in enumerate(items)}
    check(len(index) == len(items) <= 12, "Invalid shortlist")
    names = {row["id"]: row["name"] for row in items}
    jobs, costs, cells = [], [], {}
    clock = options["delay"]
    for step in route["steps"]:
        i = index[step["id"]]
        row = items[i]
        rates = route["rates"][i]
        deps = array(json.dumps(natural(index[k])) for k in row["deps"])
        jobs.append(f'⟨"{natural(i)}", {deps}, {natural(step["begin"])}, {natural(row["weeks"])}⟩')
        costs.append(natural(row["cost"]))
        check(clock == step["begin"], "Non-serial route")
        clock += row["weeks"]
        check(clock == step["finish"] <= options["horizon"] == len(rates), "Finish date drift")
        for week in range(clock, len(rates)):
            cells.setdefault((week, row["pool"]), []).append(natural(rates[week]))
    check(label in {"seat", "auto", "lowFixed", "lowReplan", "exported"}, "Unknown case")
    sequence = array(jobs)
    h, delay = natural(options["horizon"]), natural(options["delay"])
    cost, cap = natural(route["cost"]), natural(options["budget"])
    debit = cost if options["goal"] == "net" else "0"
    score = route["score"]
    check(type(score) is int, "Fractional cents")
    values = array(array(c) for c in cells.values())
    claim = f"""
theorem {label}Schedule : valid {sequence} = true ∧ serial {h} {delay} {sequence} = true ∧
    ({array(costs)} : List Nat).sum = {cost} ∧ {cost} ≤ {cap} := by decide
set_option maxRecDepth 8192 in
theorem {label}Score : net {values} {debit} = ({score} : Int) := by decide
"""
    record = dict(path=[names[k] for k in route["ids"]], scoreCents=score, costUSD=route["cost"],
                  finishWeek=route["finish"], occupiedMarketWeeks=len(cells))
    return claim, record


def graph_claim(data):
    """Rebuild all feasible transitions from supplied weekly rates without using the UI search."""
    items, rates, opt = data["items"], data["rates"], data["options"]
    check(all(len(row) == opt["horizon"] and all(type(v) is int and v >= 0 for v in row) for row in rates),
          "Invalid rate table")
    graph = {}

    @lru_cache(None)
    def revenue(done, week):
        by_pool = {}
        for item, row in zip(items, rates, strict=True):
            if item["id"] in done:
                pool = item["pool"]
                by_pool[pool] = max(by_pool.get(pool, 0), row[week])
        return sum(by_pool.values())

    def stop(done):
        return bool((not opt["require"] or opt["require"] in done) and (not opt["first"] or done))

    @lru_cache(None)
    def upper(done):
        spent = sum(row["cost"] for row in items if row["id"] in done)
        clock = opt["delay"] + sum(row["weeks"] for row in items if row["id"] in done)
        # A dead end with an unmet requirement can never give a legal score.
        # This sentinel is below the largest possible signed loss in the model.
        best = 0 if stop(done) else -(10**19)
        graph[done] = {}
        for item in items:
            key = item["id"]
            end = clock + item["weeks"]
            if (key in done or not done.issuperset(item["deps"]) or spent + item["cost"] > opt["budget"]
                    or end > opt["horizon"] or (not done and opt["first"] and opt["first"] != key)):
                continue
            following = done | {key}
            gain = sum(revenue(following, w) - revenue(done, w) for w in range(end, opt["horizon"]))
            if opt["goal"] == "net":
                gain -= item["cost"] * 100
            graph[done][key] = following, gain
            best = max(best, gain + upper(following))
        return best

    def vertex(done):
        mask = sum(1 << i for i, row in enumerate(items) if row["id"] in done)
        return f"⟨{mask},{upper(done)},{json.dumps(stop(done))}⟩"

    def edge(done, key):
        following, reward = graph[done][key]
        return f"({vertex(done)},{vertex(following)},{reward})"

    start = frozenset()
    score = upper(start)
    check(data["score"] == score and len(graph) == data["states"]
          and sum(map(len, graph.values())) == data["edges"], "Independent graph disagrees")
    path, at = [], start
    for key in data["ids"]:
        path.append(edge(at, key))
        at = graph[at][key][0]
    edges = array(edge(done, key) for done in graph for key in graph[done])
    source = f"""
open Bound
set_option maxRecDepth 16384
set_option maxHeartbeats 10000000
def arcs : List Edge := {edges}
def chosen : List Edge := {array(path)}
theorem optimalPath :
  follow arcs {vertex(start)} chosen = some ({score} : Int) ∧
  ∀ (p : List Edge) (v : Int), follow arcs {vertex(start)} p = some v → v ≤ {score} := by
  exact optimal arcs (by decide +kernel) {vertex(start)} (by decide +kernel) chosen (by decide +kernel)
"""
    # Catch a verifier that accepts a strict underestimate of an attainable path.
    bad = source.split("theorem optimalPath")[0].replace(vertex(start), f"⟨0,{score-1},true⟩")
    bad += "example : arcs.all Bound.check = true := by decide +kernel\n"
    receipt = dict(states=len(graph), transitions=data["edges"], optimumCents=score,
                   path=data["ids"], scope="Reachable release graph from supplied weekly rates")
    return source, bad, receipt


def reject_false_claims(examples, bad):
    """Insist on a disproval at each planted line. Compiler failure cannot count."""
    false_lines = [f"example : {claim} := by decide" for claim in NEGATIVES.values()]
    prefix = examples.replace("import Compass", "import Compass\nimport Bound") + "\nopen LearningSystems\n"
    first = prefix.count("\n") + 1
    source = prefix + "\n".join(false_lines) + "\n" + bad
    expected = set(range(first, first + len(false_lines))) | {source.count("\n")}
    caught = set()

    def inspect(output):
        for diagnostic in output.split("Snapshot.lean:")[1:]:
            m = re.match(r"(\d+):\d+: error: Tactic `decide` proved that the proposition", diagnostic)
            if m and "\nis false" in diagnostic:
                caught.add(int(m.group(1)))
        return []

    try:
        runner.run(source.encode(), 0, imports=[KERNEL, RULES, BOUND], refused="Canary batch", failing=inspect)
    except runner.VerificationUnavailable:
        raise
    except runner.VerificationError as error:
        if caught != expected:
            raise RuntimeError(f"Indeterminate rejection. Expected {expected}, saw {caught}") from error
    else:
        raise RuntimeError("False claims were accepted")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--snapshot", type=Path, help="JSON from Compare paths → Audit calculation")
    args = parser.parse_args()
    command = ["node", str(HERE / "observe.mjs")]
    # Bind the exact observed bytes, even if the user replaces a download
    # at the same location while Lean checks its graph.
    payload = args.snapshot.read_bytes() if args.snapshot else None
    if payload is not None:
        command.append("-")
    result = subprocess.run(command, input=payload, capture_output=True, timeout=30)
    if result.returncode:
        # Expose the rejecting assertion without echoing private payloads or stack frames.
        reason = re.search(rb"AssertionError(?: \[ERR_ASSERTION\])?: ([^\n]+)", result.stderr)
        raise SystemExit("Invalid export: " + (reason.group(1).decode() if reason else "unreadable or infeasible comparison"))
    output = result.stdout
    data = json.loads(output)
    examples = (HERE / "Examples.lean").read_text()
    claims = []
    records = {}
    if not args.snapshot:
        claims.append(verify_guards(data))
    for label, path in data["paths"].items():
        claim, records[label] = route_claim(label, path)
        claims.append(claim)
    graph, bad, bound = graph_claim(data["paths"]["exported" if args.snapshot else "auto"])
    names = ["Compass." + name for name in re.findall(r"^theorem (\w+)", RULES.read_text(), re.M)]
    rules = names.copy()
    prefix = "import Compass\nimport Bound\nopen Compass\n"
    if not args.snapshot:
        prefix = examples.replace("import Compass", "import Compass\nimport Bound")
        names += ["LearningSystems." + name for name in re.findall(r"^theorem (\w+)", examples, re.M)]
    names += ["Bound.upper", "Bound.optimal"]
    witness = "\n".join(claims) + "\n" + graph
    names += re.findall(r"^theorem (\w+)", witness, re.M)
    audits = "\n".join("#print axioms " + name for name in names)
    proof = (prefix + "\n" + witness + "\n" + audits + "\n").encode()
    result = runner.run(proof, len(names), imports=[KERNEL, RULES, BOUND],
                        refused="Atlas comparison rejected", timeout=90)
    version, audit = result
    check(len(set(names)) == len(names) and all(f"'{name}'" in line for name, line in zip(names, audit, strict=True)),
          "Missing or unexpected declaration")
    negative = []
    files = [HERE / "verify.py", HERE / "observe.mjs", UI / "strategy/model.ts", UI / "strategy/solver.ts"]
    if not args.snapshot:
        reject_false_claims(examples, bad)
        negative = [*NEGATIVES, "Upper bound one cent below the winning path"]
        files.extend([HERE / "Examples.lean", UI / "systems/simulation.ts", HERE.parent / "api/internal/atlas/learning.json",
                      HERE.parent / "api/internal/atlas/portfolio.json"])
    hashes = {**result.imports, **{f.name: digest(f.read_bytes()) for f in files},
              "lean_runner.py": digest(Path(runner.__file__).read_bytes()), "proof": digest(proof),
              "observations": digest(output)}
    if payload is not None:
        hashes["export"] = digest(payload)
    receipt = dict(version=version, rules=rules, audited=len(audit), audit=audit, negativeChecks=negative,
                   observed=records, mockCases=len(data.get("runs", [])), bound=bound, sha256=hashes)
    print(json.dumps(receipt, indent=2))


if __name__ == "__main__":
    main()
