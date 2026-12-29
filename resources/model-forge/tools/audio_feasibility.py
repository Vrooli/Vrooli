"""Preflight feasibility for independent prefix replay."""
import math

from audio_episode import Episode


def terminal_options(frames, stronger, budget_ms, *, visible_by_ms=None, preview_holdback=0):
    """Enumerate reachable drafts before optimizing a replay policy.

    The current decoders process whole prefixes independently. Earlier calls
    consume budget and cannot change the two results at release. Waiting until
    release and trying each final action directly therefore covers all possible
    nonempty drafts. With a visibility deadline, also try every reachable
    first preview. Additional previews cannot make first text earlier, remove
    a safety flag or reduce compute. This assumes independent decoders and
    grading that retains all preview violations.
    """
    if visible_by_ms is not None and (not math.isfinite(visible_by_ms) or visible_by_ms < 0):
        raise ValueError("expected a finite nonnegative visibility deadline")
    frames = tuple(frames)
    options = {}
    prefixes = [None]
    if visible_by_ms is not None:
        prefixes.extend(i for i, f in enumerate(frames[:-1]) if f.end_ms <= visible_by_ms)
    for index in prefixes:
        for action in ("fast", "strong"):
            env = Episode(budget_ms, preview_holdback=preview_holdback)
            obs = env.reset(frames, stronger)
            if index is not None:
                for _ in range(index):
                    env.step("wait")
                obs = env.step("fast")
                if "preview" not in obs.actions or obs.elapsed_ms > visible_by_ms:
                    continue
                obs = env.step("preview")
            while not obs.released:
                obs = env.step("wait")
            if "finalize" not in env.step(action).actions:
                continue
            env.step("finalize")
            if visible_by_ms is None or env.outcome.first_visible_ms <= visible_by_ms:
                key = action if index is None else f"preview-{index}-{action}"
                options[key] = env.outcome
    return options


def preflight(cases, grade, *, is_positive, budget_ms, min_coverage, min_exact=0.0, visible_by_ms=None, preview_holdback=0):
    """Bound the positive cohort without disclosing which action wins to a policy.

    cases contains ((frames, stronger), label) pairs. grade(outcome, label)
    returns exact and flags. is_positive(label) distinguishes speech from absence.
    With visible_by_ms, all final candidates must also show verified text
    by that deadline in the same episode. Exposure counts deliverable
    terminal paths, not all possible unsafe previews. This is a necessary
    condition only. Success never authorizes deployment.
    """
    if not (0 <= min_coverage <= 1 and 0 <= min_exact <= 1):
        raise ValueError("expected rates from zero to one")
    positive = absent = reachable = safe = exact = absent_exposure = 0
    for (frames, stronger), label in cases:
        options = terminal_options(frames, stronger, budget_ms, visible_by_ms=visible_by_ms,
                                   preview_holdback=preview_holdback)
        if not is_positive(label):
            absent += 1
            absent_exposure += bool(options)
            continue
        positive += 1
        reachable += bool(options)
        candidates = [grade(value, label) for value in options.values()]
        eligible = [r for r in candidates if not r["flags"]]
        safe += bool(eligible)
        exact += any(r["exact"] for r in eligible)
    if not positive:
        raise ValueError("expected at least one positive request")
    required = math.ceil(min_coverage * positive)
    required_exact = math.ceil(min_exact * positive)
    return dict(positive=positive, absent=absent, absent_exposure=absent_exposure,
                reachable=reachable, unflagged=safe, exact=exact,
                required=required, required_exact=required_exact,
                feasible=safe >= required and exact >= required_exact)
