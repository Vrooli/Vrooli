"""Offline lower bounds on unwanted releases under stronger speaker-score gates."""
from math import isfinite


def unavoidable(exact, unwanted, *, fields):
    """Find unavoidable mistakes if every existing exact release must be retained.

    Inputs map disjoint case IDs to measurements, with larger values always
    favoring admission. Separate lower cutoffs must preserve every good case's
    weakest component. Any coordinatewise monotone rule must also accept every
    point above a good case. Neither test supplies a production cutoff.
    """
    if not exact or not unwanted or exact.keys() & unwanted.keys():
        raise ValueError("expected disjoint nonempty correct and unwanted cases")
    if isinstance(fields, str) or not fields or len(set(fields)) != len(fields):
        raise ValueError("expected distinct measurements")

    def project(row):
        values = tuple(row.get(field) for field in fields)
        if any(type(v) not in (float, int) or not isfinite(v) for v in values):
            raise ValueError("missing or invalid measurement")
        return values

    good = {k: project(row) for k, row in exact.items()}
    minima = tuple(min(col) for col in zip(*good.values()))
    cutoffs = []
    monotone = {}
    for key in sorted(unwanted):
        point = project(unwanted[key])
        if all(a >= b for a, b in zip(point, minima)):
            cutoffs.append(key)
            witnesses = sorted(k for k, v in good.items() if all(a >= b for a, b in zip(point, v)))
            if witnesses:
                monotone[key] = witnesses
    return dict(independent_floors=cutoffs, monotone_witnesses=monotone)


def retention_ceiling(exact, unwanted, *, fields):
    """Maximum exact cases a monotone rule could retain with zero unwanted.

    An unwanted point dominating an exact case forces that case out. All
    remaining cases can coexist: their upward closures contain no unwanted
    point. This is a finite-set diagnostic, not a fitted serving rule.
    """
    witnesses = unavoidable(exact, unwanted, fields=fields)["monotone_witnesses"]
    blocked = {case for cases in witnesses.values() for case in cases}
    return dict(exact=len(exact), maximum=len(exact) - len(blocked), blocked=sorted(blocked))
