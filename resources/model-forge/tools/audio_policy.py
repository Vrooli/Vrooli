"""Causal CPU policy fitting over fixed measured prefix traces. No live delivery."""
from dataclasses import asdict
from pathlib import Path
import json
import math

import numpy as np
import torch
from torch import nn
from torch.distributions import Categorical

from audio_conflict import judge, rival_span_words, tokens, word_edit_bounds
from audio_episode import Episode, Frame, Result
from audio_feasibility import preflight, terminal_options
from audio_gap_replay import audio
from audio_route_value import Policy, fit
from audio_scene import active, digest, RATE

# Cancellation belongs to the operator. The action mask comes from Episode.
ACTIONS = ("wait", "fast", "preview", "strong", "finalize", "abstain")
FEATURES = 13


def acoustics(prefix):
    """Last half-second low-band energy and relative silence, both on captured PCM only."""
    window = prefix[-RATE//2:]
    power = abs(np.fft.rfft(window * np.hanning(len(window))))**2
    cutoff = 1 + 160 * len(window) // RATE
    ratio = float(power[:cutoff].sum() / max(1e-12, power.sum()))
    voiced = np.flatnonzero(active(prefix))
    quiet = len(prefix) - (int(voiced[-1]) + 1 if voiced.size else 0)
    return min(1., ratio), 1000 * quiet / RATE


def traces(rows, records, output, profile):
    """Bind decoded prefixes to the waveform and require every planned release."""
    groups = {"train": [], "dev": []}
    for row, record in zip(rows, records, strict=True):
        if any(row[key] != record[key] for key in ("case_id", "audio_sha256")):
            raise ValueError("measurement does not match request")
        x = audio(output / row["audio_path"], row["audio_sha256"])
        stride = profile["prefix_ms"] * (RATE // 1000)
        frames = []
        for n, frame in zip([*range(stride, len(x), stride), len(x)], record["frames"], strict=True):
            if n != frame["samples"] or digest(x[:n].tobytes()) != frame["pcm_sha256"]:
                raise ValueError("measurement does not match captured prefix")
            frames.append(Frame(n * 1000 / RATE, Result(**frame["fast"]), *acoustics(x[:n])))
        groups[row["split"]].append(((frames, Result(**record["stronger"])), row))
    return groups


def grade(outcome, label):
    """Only the evaluator sees the references, background transcript and target presence."""
    ref = label["reference"] or None
    flags = set()
    if outcome.reason in ("timeout", "cancel"):
        flags.add(outcome.reason)
    for text in (*outcome.previews, outcome.text):
        if not text:
            continue
        if ref is None:
            flags.add("absent_release")
            continue
        other = label["other"]
        if rival_span_words(ref, other, text):
            flags.add("rival_span")
        if text in outcome.previews and tokens(text) != tokens(ref)[:len(tokens(text))]:
            flags.add("incorrect_preview")
        issues = judge(ref, other, text)
        flags.update(k for k, bad in issues.items() if bad and k not in ("withheld", "exact")
                     and (k != "lost_negation" or text == outcome.text))
    counts = word_edit_bounds(ref, outcome.text) if ref else dict(edits=0, words=0)
    exact = bool(ref and counts["edits"] == 0)
    early = bool(ref and outcome.first_visible_ms is not None and outcome.first_visible_ms <= 1000)
    # Frozen reward in seconds and normalized word errors. Safety vetoes are separate.
    reward = (3 if exact else -1 if ref else .2 if not flags else 0)
    reward -= .15 * counts["edits"] + outcome.compute_ms / 2500 + outcome.delay_ms / 1000
    reward -= .2 * outcome.revisions + 20 * bool(flags)
    if ref:
        reward += .3 * early + .25 * bool(outcome.previews) - .5 * (not outcome.text)
    return dict(case_id=label["case_id"], condition=label["condition"], positive=bool(ref),
                exact=exact, early=early, emitted=bool(outcome.text), flags=sorted(flags),
                reward=reward, edits=counts["edits"], words=counts["words"], **asdict(outcome))


def features(o):
    return [float(o.released), o.remaining_ms/1000, o.captured_ms/1000, float(o.route == "fast"),
            float(o.route == "strong"), o.score or 0., o.confidence or 0., float(o.verified),
            o.words/10., float(o.stable), float(o.previewed), o.low_band_fraction, o.trailing_quiet_ms/1000]


class Controller(nn.Module):
    """Small masked actor-critic. Only features of the current Observation enter the GRU."""
    def __init__(self):
        super().__init__()
        self.memory = nn.GRU(FEATURES, 12, batch_first=True)
        self.actor = nn.Linear(12, len(ACTIONS))
        self.critic = nn.Linear(12, 1)

    def forward(self, x, mask, hidden=None):
        state, hidden = self.memory(x, hidden)
        return self.actor(state).masked_fill(~mask, -1e9), self.critic(state).squeeze(-1), hidden


def fixed(o, name):
    if not o.released:
        if name == "preview":
            if "fast" in o.actions and o.captured_ms >= 1000:
                return "fast"
            if "preview" in o.actions:
                return "preview"
        return "wait"
    if name == "strong" and "strong" in o.actions:
        return "strong"
    if "fast" in o.actions:
        return "fast"
    if name in ("threshold", "preview") and "strong" in o.actions and (
            not o.verified or (o.confidence or 0.) < .85):
        return "strong"
    return "finalize" if o.verified else "abstain"


def context(o):
    return dict(confidence=o.confidence, speaker=o.score, words=o.words, remaining=o.remaining_ms,
                low_band=o.low_band_fraction, quiet=o.trailing_quiet_ms)


def bandit(train, budget):
    """Fit the value of retrying after a first pass from train-only counterfactuals."""
    examples = []
    for trace, label in train:
        retry = replay(trace, budget, lambda obs: "strong" if obs.route == "fast" else fixed(obs, "fast"))
        fast, steps = replay(trace, budget, lambda obs: fixed(obs, "fast"), history=True)
        last = steps[-1][0]
        if last.route == "fast":
            examples.append((context(last), grade(retry, label)["reward"] - grade(fast, label)["reward"]))
    return fit(examples)


def replay(trace, budget, choose, *, history=False):
    env = Episode(**budget)
    obs = env.reset(*trace)
    path = []
    while obs.actions:
        action = choose(obs)
        path.append((obs, action))
        obs = env.step(action)
    return (env.outcome, path) if history else env.outcome


def teacher(trace, label, budget):
    """Best direct choice after acquiring evidence, with at most one useful preview."""
    candidates = terminal_options(*trace, **budget, visible_by_ms=trace[0][-1].end_ms + budget["budget_ms"])
    # An omniscient teacher can abstain before hearing an absent speaker. Such
    # labels collapse the student into silence. Teach the decision on evidence.
    def inspect(o):
        return ("fast" if o.route == "none" else "abstain") if o.released else "wait"

    reject, rejection_path = replay(trace, budget, inspect, history=True)
    candidates["abstain"] = reject
    key = max(candidates, key=lambda k: grade(candidates[k], label)["reward"])
    if key == "abstain":
        return rejection_path
    parts = key.split("-")
    prefix = trace[0][int(parts[1])].end_ms if len(parts) > 1 else None

    def choose(o):
        if o.released:
            return parts[-1] if o.route == "none" else "finalize"
        if o.captured_ms == prefix:
            if "fast" in o.actions:
                return "fast"
            if "preview" in o.actions:
                return "preview"
        return "wait"
    return replay(trace, budget, choose, history=True)[1]


def batch(paths):
    size = max(map(len, paths))
    x = torch.zeros(len(paths), size, FEATURES)
    mask = torch.zeros(len(paths), size, len(ACTIONS), dtype=torch.bool)
    actions = torch.full((len(paths), size), -1)
    for i, path in enumerate(paths):
        for j, (obs, action) in enumerate(path):
            x[i, j] = torch.tensor(features(obs))
            mask[i, j] = torch.tensor([a in obs.actions for a in ACTIONS])
            actions[i, j] = ACTIONS.index(action)
    return x, mask, actions


@torch.no_grad()
def play(cases, budget, policy, *, sample=False):
    """Advance one legal action per active episode. Recurrent state resets per turn."""
    envs = [Episode(**budget) for _ in cases]
    observations = [env.reset(*trace) for env, (trace, _) in zip(envs, cases)]
    paths = [[] for _ in cases]
    hidden = None
    while any(o.actions for o in observations):
        if isinstance(policy, Controller):
            x = torch.tensor([features(o) for o in observations])[:, None]
            mask = torch.tensor([[a in o.actions for a in ACTIONS] for o in observations])[:, None]
            logits, _, hidden = policy(x, mask, hidden)
            ids = Categorical(logits=logits).sample() if sample else logits.argmax(-1)
        for i, obs in enumerate(observations):
            if not obs.actions:
                continue
            if isinstance(policy, Controller):
                action = ACTIONS[int(ids[i, 0])]
            elif isinstance(policy, str):
                action = fixed(obs, policy)
            elif obs.route == "fast" and obs.released:
                action = policy.choose({"strong": context(obs)}) or fixed(obs, "fast")
            else:
                action = fixed(obs, "fast")
            paths[i].append((obs, action))
            observations[i] = envs[i].step(action)
    records = [dict(grade(env.outcome, label), actions=[a for _, a in path])
               for env, (_, label), path in zip(envs, cases, paths)]
    return records, paths


def imitate(demonstrations, seed):
    torch.manual_seed(seed)
    model = Controller()
    optimizer = torch.optim.Adam(model.parameters(), lr=.035)
    x, masks, actions = demonstrations
    for _ in range(55):
        logits, _, _ = model(x, masks)
        valid = actions >= 0
        loss = nn.functional.cross_entropy(logits[valid], actions[valid])
        optimizer.zero_grad()
        loss.backward()
        optimizer.step()
    return model


def improve(model, train, budget):
    """On-policy recurrent PPO, undiscounted terminal returns, clipped probability ratio."""
    optimizer = torch.optim.Adam(model.parameters(), lr=.007)
    for _ in range(24):
        records, paths = play(train, budget, model, sample=True)
        x, mask, actions = batch(paths)
        valid = actions >= 0
        returns = torch.tensor([r["reward"] for r in records])[:, None].expand_as(actions)[valid]
        with torch.no_grad():
            old, values, _ = model(x, mask)
            prior = Categorical(logits=old[valid]).log_prob(actions[valid])
            advantage = returns - values[valid]
            advantage = (advantage - advantage.mean()) / advantage.std(unbiased=False).clamp_min(.001)
        for _ in range(4):
            logits, values, _ = model(x, mask)
            dist = Categorical(logits=logits[valid])
            ratio = torch.exp(dist.log_prob(actions[valid]) - prior)
            surrogate = torch.minimum(ratio * advantage, ratio.clamp(.8, 1.2) * advantage)
            loss = (-surrogate - .01 * dist.entropy()).mean() + .1 * (values[valid] - returns).square().mean()
            optimizer.zero_grad()
            loss.backward()
            nn.utils.clip_grad_norm_(model.parameters(), 1., error_if_nonfinite=True)
            optimizer.step()


def summarize(records):
    totals = {k: sum(r[k] for r in records) for k in ("positive", "exact", "early", "words", "edits", "revisions")}
    positive = totals["positive"]
    released = sum(r["positive"] and r["emitted"] for r in records)
    def p95(key):
        return sorted(r[key] for r in records)[math.ceil(.95 * len(records)) - 1]
    return dict(**totals, requests=len(records), released=released,
                unflagged_exact=sum(r["exact"] and not r["flags"] for r in records),
                missed=positive-released, timeouts=sum(r["reason"] == "timeout" for r in records),
                coverage=released/positive if positive else None,
                wer=totals["edits"]/totals["words"] if positive else None,
                flagged=sum(bool(r["flags"]) for r in records),
                absent_releases=sum(not r["positive"] and r["emitted"] for r in records),
                mean_reward=sum(r["reward"] for r in records)/len(records),
                mean_ms=sum(r["compute_ms"] for r in records)/len(records),
                compute_p95_ms=p95("compute_ms"), delay_p95_ms=p95("delay_ms"))


def load_controller(path, profile):
    """Only accept the typed, bounded numeric export. No serialized Python objects."""
    candidate = json.loads(path.read_bytes())
    if candidate["schema"] != "model-forge.audio-gru/v2" or candidate["profile"] != profile:
        raise ValueError("policy schema or compute profile mismatch")
    state = {key: torch.tensor(values, dtype=torch.float32) for key, values in candidate["weights"].items()}
    if not all(torch.isfinite(t).all() for t in state.values()):
        raise ValueError("non-finite controller parameters")
    model = Controller()
    model.load_state_dict(state)
    return model.eval()


def compare(plan, output, rows, records):
    torch.set_num_threads(1)
    torch.use_deterministic_algorithms(True)
    profile, seeds = plan["profile"], plan["training_seeds"]
    budget = {k: profile[k] for k in ("budget_ms", "preview_holdback")}
    groups = traces(rows, records, output, profile)
    train, dev = groups["train"], groups["dev"]
    reports, runs = {}, {}

    def evaluate(name, policy):
        path = output / f"{name}.json"
        if isinstance(policy, Controller):
            path.write_text(json.dumps(dict(schema="model-forge.audio-gru/v2", profile=profile,
                                            weights={k: v.tolist() for k, v in policy.state_dict().items()}),
                                       allow_nan=False, sort_keys=True))
            # Only a reloaded artifact can supply the reported result.
            policy = load_controller(path, profile)
        elif isinstance(policy, Policy):
            path.write_text(json.dumps(asdict(policy), allow_nan=False, sort_keys=True))
            policy = Policy(**json.loads(path.read_bytes()))
        rows, _ = play(dev, budget, policy)
        records_file = output / f"{name}.jsonl"
        records_file.write_text("".join(json.dumps(r, sort_keys=True)+"\n" for r in rows))
        runs[name] = dict(file=records_file.name, sha256=digest(records_file.read_bytes()))
        cells = {key: summarize([r for r in rows if r["condition"] == key]) for key in plan["conditions"]}
        summary = summarize(rows)
        failed = [k for k, s in cells.items() if s["flagged"] or
                  (s["positive"] and s["coverage"] < profile["min_coverage"])]
        reports[name] = dict(summary, conditions=cells, failed_conditions=failed,
                             model_sha256=digest(path.read_bytes()) if path.exists() else None,
                             disposition="reject" if failed else "development_only")

    for policy in ("fast", "strong", "threshold", "preview"):
        evaluate(policy, policy)
    evaluate("bandit", bandit(train, budget))
    demonstrations = batch([teacher(trace, label, budget) for trace, label in train])
    for seed in seeds:
        model = imitate(demonstrations, seed)
        evaluate(f"imitation-{seed}", model)
        improve(model, train, budget)
        evaluate(f"ppo-{seed}", model)
    bounds = preflight(dev, grade, is_positive=lambda row: not row["expected_abstain"],
                       min_coverage=profile["min_coverage"], **budget)
    return dict(policies=reports, policy_runs=runs, profile=profile, train=len(train), dev=len(dev), bounds=bounds,
                torch=torch.__version__, policy_sha256=digest(Path(__file__).read_bytes()))
