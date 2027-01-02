"""Offline sensitivity analysis of a voice match to individual enrollment takes."""
import numpy as np

from audio_speaker_windows import unit


def enrollment_views(takes):
    """Return full centroid then each leave-one-out centroid in take order.

    Callers must establish independent recording provenance separately.
    """
    rows = np.stack([unit(take) for take in takes])
    if len(rows) < 3:
        raise ValueError("need at least three enrollment takes")
    for i, row in enumerate(rows):
        if np.any(rows[:i] @ row >= 1 - 1e-12):
            raise ValueError("duplicate enrollment embedding")
    total = rows.sum(axis=0)
    return np.stack([unit(total), *(unit(total - row) for row in rows)])


def stable_match(scores, floor):
    """Return a unique profile or abstain. Each row includes every view."""
    if type(floor) not in (float, int) or not -1 <= floor <= 1:
        raise ValueError("invalid cosine floor")
    matches = []
    for profile, views in scores.items():
        values = np.asarray(views)
        if (not isinstance(profile, str) or not profile.strip()
                or values.ndim != 1 or values.size < 4 or values.dtype.kind not in "fiu"
                or not np.all((values >= -1.000001) & (values <= 1.000001))):
            raise ValueError("expected named profile with finite cosine scores")
        if values.min() > floor:
            matches.append(profile)
    return matches[0] if len(matches) == 1 else None


def profile_score(model, vector):
    """Weakest full or leave-one-out cosine after cohort centering."""
    x = unit(vector)
    center = np.asarray(model["center"], dtype=float)
    views = np.asarray(model["views"], dtype=float)
    if (center.shape != x.shape or views.ndim != 2 or views.shape[0] < 4
            or views.shape[1] != x.size or not np.isfinite(views).all()
            or not np.allclose(np.linalg.norm(views, axis=1), 1)):
        raise ValueError("invalid profile geometry")
    return float(np.min(views @ unit(x - center)))


def calibrate_profile(takes, cohort, *, present, absent):
    """Offline veto for a previously verified draft, never an admission rule.

    Supply one group of clean takes per other identity, plus confirmed
    positive and absent observations from separate calibration scenes.
    Each identity contributes equally to the center. A strict score above
    floor is required. Overlapping calibration classes favor abstention.
    """
    takes = [unit(v) for v in takes]
    others = [[unit(v) for v in group] for group in cohort]
    positive = list(present)
    negative = list(absent)
    if not takes or not others or not all(others) or not positive or not negative:
        raise ValueError("need enrollment, contrast identities and both scene classes")
    center = np.mean([unit(np.mean(group, axis=0)) for group in [takes, *others]], axis=0)
    views = enrollment_views([v - center for v in takes])
    model = {"center": center.tolist(), "views": views.tolist()}
    negative.extend(v for group in others for v in group)
    high = max(profile_score(model, v) for v in negative)
    low = min(profile_score(model, v) for v in positive)
    model["floor"] = max(high, (high + low) / 2)
    return model


def shared_veto_floors(profiles, outsiders, *, separated):
    """Tighten calibrated floors using disjoint absent-speaker controls.

    Raw outsider vectors apply to every profile. Each separated estimate
    applies only to the profile requested from the separator. Keep the
    original decision and veto it on a tie or lower score. Evaluate on new
    speakers before considering any use outside offline comparisons.
    """
    raw = tuple(outsiders)
    if not profiles or not raw or set(separated) - set(profiles):
        raise ValueError("expected profiles, raw controls and known separation requests")
    highest = -1.
    floors = {}
    for name, model in profiles.items():
        floor = model.get("floor")
        if (not isinstance(name, str) or not name.strip()
                or type(floor) not in (float, int) or not -1.000001 <= floor <= 1.000001):
            raise ValueError("invalid calibrated profile")
        floors[name] = floor
        for vector in (*raw, *separated.get(name, ())):
            highest = max(highest, profile_score(model, vector))
    return {name: max(floor, highest) for name, floor in floors.items()}
