"""Causal, offline replay of measured speech prefixes and a stronger final pass.

Policy code receives only Observation. Evaluation holds labels outside the
environment. No action invokes a provider, changes enrollment or writes text.
"""
from dataclasses import dataclass
from math import isfinite


@dataclass(frozen=True)
class Result:
    text: str
    cost_ms: float
    score: float
    verified: bool
    confidence: float | None = None

    def __post_init__(self):
        if not isinstance(self.verified, bool) or not isinstance(self.text, str):
            raise ValueError("expected transcript text and boolean verification")
        if not isfinite(self.cost_ms) or self.cost_ms < 0 or not 0 <= self.score <= 1:
            raise ValueError("invalid measured result")
        if self.confidence is not None and not 0 <= self.confidence <= 1:
            raise ValueError("invalid decoder confidence")


@dataclass(frozen=True)
class Frame:
    end_ms: float
    fast: Result
    low_band_fraction: float = 0.
    trailing_quiet_ms: float = 0.

    def __post_init__(self):
        if not 0 <= self.low_band_fraction <= 1 or not 0 <= self.trailing_quiet_ms <= self.end_ms:
            raise ValueError("invalid causal acoustic measurement")


@dataclass(frozen=True)
class Observation:
    elapsed_ms: float
    captured_ms: float
    remaining_ms: float
    released: bool
    route: str
    score: float | None
    verified: bool
    words: int
    stable: bool
    previewed: bool
    actions: tuple[str, ...]
    confidence: float | None = None
    low_band_fraction: float = 0.
    trailing_quiet_ms: float = 0.


@dataclass(frozen=True)
class Outcome:
    reason: str
    text: str
    compute_ms: float
    delay_ms: float
    first_visible_ms: float | None
    revisions: int
    previews: tuple[str, ...]


class Episode:
    """Replay one fixed scene/profile trace. The recorded costs are deterministic."""

    def __init__(self, budget_ms=1000, *, preview_holdback=0):
        if not isfinite(budget_ms) or budget_ms <= 0:
            raise ValueError("invalid compute budget")
        if type(preview_holdback) is not int or preview_holdback < 0:
            raise ValueError("expected a nonnegative preview word count")
        self.preview_holdback = preview_holdback
        self.budget = budget_ms

    def reset(self, frames, stronger):
        frames = tuple(frames)
        if not frames or any(not isfinite(f.end_ms) or f.end_ms <= 0 for f in frames):
            raise ValueError("missing or invalid capture clock")
        if any(a.end_ms >= b.end_ms for a, b in zip(frames, frames[1:])):
            raise ValueError("capture clock must advance")
        self.frames = frames
        self.stronger = stronger
        self.index = 0
        self.clock = frames[0].end_ms
        self.cost = 0
        self.result = self.outcome = self.visible = None
        self.route = "none"
        self.previews = []
        self.previous = ""
        self.revisions = 0
        return self.observe()

    def _preview_text(self):
        """Hide unfinished trailing words without changing recognition or final delivery."""
        text = self.result.text
        if not self.preview_holdback:
            return text
        # Preserve punctuation and internal spacing in the visible prefix.
        parts = text.rsplit(None, self.preview_holdback)
        return parts[0].rstrip() if len(parts) > self.preview_holdback else ""

    def observe(self):
        current = self.frames[self.index]
        released = self.index == len(self.frames) - 1
        candidate = self.result
        allowed = bool(candidate and candidate.verified and candidate.text.strip())
        actions = ["cancel"]
        if not self.outcome:
            if not released:
                actions.append("wait")
            else:
                actions.append("abstain")
                if self.route != "strong":
                    actions.append("strong")
            if not candidate:
                actions.append("fast")
            if allowed:
                if released:
                    actions.append("finalize")
                else:
                    prefix = self._preview_text()
                    if prefix and (not self.previews or self.previews[-1] != prefix):
                        actions.append("preview")
        return Observation(
            self.clock, current.end_ms, self.budget - self.cost, released, self.route,
            candidate.score if candidate else None, allowed,
            len(candidate.text.split()) if candidate else 0,
            bool(candidate and self.previous and self.previous == candidate.text),
            bool(self.previews), () if self.outcome else tuple(actions),
            candidate.confidence if candidate else None,
            current.low_band_fraction, current.trailing_quiet_ms,
        )

    def _finish(self, reason):
        text = self.result.text if reason == "finalize" else ""
        if text and self.visible is None:
            self.visible = self.clock
        if self.previews and self.previews[-1] != text:
            self.revisions += 1
        self.outcome = Outcome(reason, text, self.cost,
                               max(0, self.clock - self.frames[-1].end_ms),
                               self.visible, self.revisions, tuple(self.previews))

    def _advance_capture(self, until_ms):
        """Coalesce queued prefixes while the decoder is busy.

        A completed prefix can inform stability, but it cannot authorize
        delivery of audio that arrived after the request began.
        """
        self.clock = until_ms
        while self.index + 1 < len(self.frames) and self.frames[self.index + 1].end_ms <= self.clock:
            self.index += 1
            if self.result is not None:
                self.previous = self.result.text
                self.result = None
                self.route = "none"

    def step(self, action):
        if action not in self.observe().actions:
            raise ValueError("action unavailable in this state")
        if action == "wait":
            self._advance_capture(self.frames[self.index + 1].end_ms)
        elif action in ("fast", "strong"):
            result = self.frames[self.index].fast if action == "fast" else self.stronger
            if result.cost_ms > self.budget - self.cost:
                self._advance_capture(self.clock + (self.budget - self.cost))
                self.cost = self.budget
                self._finish("timeout")
            else:
                if self.result:
                    self.previous = self.result.text
                self.result, self.route = result, action
                self._advance_capture(self.clock + result.cost_ms)
                self.cost += result.cost_ms
        elif action == "preview":
            if self.visible is None:
                self.visible = self.clock
            if self.previews:
                self.revisions += 1
            self.previews.append(self._preview_text())
        else:
            self._finish(action)
        return self.observe()
