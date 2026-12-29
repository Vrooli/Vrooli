"""Offline full-feedback action values for already verified speaker drafts.

The caller assigns rewards using references after replay. Inference sees only
observable measurements from admitted routes. Withholding has value zero.
"""
from dataclasses import dataclass
from math import isfinite

import numpy as np


def _vector(row, names):
    if not isinstance(row, dict) or row.keys() != set(names) or any(
        type(x) not in (int, float) or not isfinite(x) for x in row.values()
    ):
        raise ValueError("expected the same finite features for every route")
    return [row[k] for k in names]


@dataclass(frozen=True)
class Policy:
    weights: dict
    intercept: float

    def choose(self, routes):
        """Return a route key or None. Preserve input order for positive ties."""
        if not self.weights or not isfinite(self.intercept):
            raise ValueError("invalid policy")
        best, value = None, 0.
        for key, row in routes.items():
            features = _vector(row, self.weights)
            score = self.intercept + sum(x*w for x, w in zip(features, self.weights.values()))
            if not isfinite(score) or key is None:
                raise ValueError("invalid route or value")
            if score > value:
                best, value = key, score
        return best


def fit(examples, *, penalty=10.):
    """Fit standardized ridge regression on (measurement dict, reward) pairs."""
    examples = list(examples)
    if not examples or not isfinite(penalty) or penalty <= 0:
        raise ValueError("expected training examples and positive regularization")
    rows, rewards = zip(*examples)
    names = tuple(rows[0])
    if not names or any(not isinstance(k, str) or not k for k in names):
        raise ValueError("expected named features")
    if any(type(r) not in (float, int) or not isfinite(r) for r in rewards):
        raise ValueError("invalid training reward")
    x = np.array([_vector(row, names) for row in rows], dtype=float)
    y = np.asarray(rewards, dtype=float)
    mean, scale = x.mean(0), x.std(0).clip(.01)
    z = (x - mean) / scale
    coef = np.linalg.solve(z.T @ z + penalty * np.eye(len(names)), z.T @ (y-y.mean())) / scale
    return Policy(dict(zip(names, coef.tolist())), float(y.mean() - mean @ coef))


def cross_fit(groups, requests, rewards):
    """Hold out whole groups, including all views and absent queries.

    Each request maps eligible route keys to features. Rewards must cover
    exactly those keys. Empty requests are counted as withheld.
    """
    if len(groups) != len(requests) or len(groups) != len(rewards) or len(set(groups)) < 2:
        raise ValueError("expected aligned requests in at least two groups")
    for routes, labels in zip(requests, rewards):
        if routes.keys() != labels.keys():
            raise ValueError("incomplete route rewards")
    predictions = [None] * len(groups)
    for held in dict.fromkeys(groups):
        policy = fit((row, labels[key])
                     for group, routes, labels in zip(groups, requests, rewards)
                     if group != held for key, row in routes.items())
        for i, group in enumerate(groups):
            if group == held:
                predictions[i] = policy.choose(requests[i])
    return predictions


def support(routes):
    """Compute transcript agreement using only the routes in this replay arm.

    Values are (verified, transcript) pairs. Rejected drafts never vote.
    Two drafts can agree and still belong to the wrong speaker.
    """
    from audio_conflict import tokens
    from collections import Counter

    eligible = {}
    for key, (verified, text) in routes.items():
        if type(verified) is not bool or not isinstance(text, str):
            raise ValueError("expected a verification decision and transcript")
        if verified and (words := tokens(text)):
            eligible[key] = tuple(words)
    votes = Counter(eligible.values())
    return {key: {"support": votes[words] / len(routes),
                  "admitted": len(eligible) / len(routes)}
            for key, words in eligible.items()}
