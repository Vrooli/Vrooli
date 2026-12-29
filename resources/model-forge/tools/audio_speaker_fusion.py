"""Offline balanced logistic fit for named speaker-similarity measurements."""
import math

import numpy as np

from audio_presence_calibration import cutoff


def _finite(value):
    return type(value) in (float, int) and math.isfinite(value)


def _values(row, names):
    if (not isinstance(row, dict) or row.keys() != set(names)
            or any(not _finite(v) or abs(v) > 1 + 1e-6 for v in row.values())):
        raise ValueError("expected a complete row of finite cosine similarities")
    return [row[name] for name in names]


def _score(weights, row):
    return math.fsum(a * b for a, b in zip(weights.values(), _values(row, weights)))


def margin(model, row):
    """A positive margin passes the offline comparison. Ties are withheld."""
    weights = model.get("weights")
    if (not isinstance(weights, dict) or not weights
            or not all(_finite(v) for v in weights.values())
            or not _finite(model.get("threshold"))):
        raise ValueError("invalid speaker model")
    return _score(weights, row) - model["threshold"]


def fit(rows, labels, *, calibration_negatives=None):
    """Fit on training speakers only. Evaluate separately on disjoint voices.

    Use equal total weight for each class and L2 regularization on standardized
    coefficients. The strict cutoff rejects every supplied calibration
    negative, defaulting to the training negatives if omitted. Calibration
    rows do not affect the weights. Keep evaluation rows separate.
    """
    rows, labels = list(rows), list(labels)
    if (len(rows) != len(labels) or not rows or not isinstance(rows[0], dict)
            or not rows[0] or not all(isinstance(k, str) and k.strip() for k in rows[0])
            or any(type(t) is not int for t in labels) or set(labels) != {0, 1}):
        raise ValueError("expected named features and aligned binary labels of both classes")
    names = list(rows[0])
    x = np.array([_values(row, names) for row in rows], dtype=float)
    y = np.array(labels)
    scale = x.std(axis=0)
    if np.any(scale <= np.finfo(float).eps):
        raise ValueError("constant speaker measurement")
    design = np.column_stack([np.ones(len(x)), (x - x.mean(axis=0)) / scale])
    weight = np.where(y == 1, .5 / y.sum(), .5 / (1 - y).sum())
    penalty = np.eye(design.shape[1]) * .01
    penalty[0, 0] = 0
    w = np.zeros(design.shape[1])
    for _ in range(25):
        p = 1 / (1 + np.exp(-np.clip(design @ w, -40, 40)))
        gradient = design.T @ (weight * (p - y)) + penalty @ w
        curvature = (weight * p * (1 - p))[:, None]
        hessian = design.T @ (curvature * design) + penalty
        w -= np.linalg.solve(hessian, gradient)
    if not np.linalg.norm(gradient) < 1e-7:
        raise ValueError("speaker fit did not converge")

    # Fold centering and intercept into the cutoff on raw cosines. Use exactly
    # the inference reduction order so rounding cannot admit a tied negative.
    weights = dict(zip(names, (w[1:] / scale).tolist()))
    if calibration_negatives is None:
        calibration_negatives = (row for row, y_i in zip(rows, labels) if not y_i)
    scores = [_score(weights, row) for row in calibration_negatives]
    return dict(weights=weights, threshold=cutoff(scores))
