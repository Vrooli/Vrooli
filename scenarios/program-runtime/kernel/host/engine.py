"""Small, isolated Python execution host for one program-runtime session.

The host deliberately exposes bounded handles instead of printing result rows.
The standard-library engine keeps the session protocol deterministic and
portable; data shaping remains inside bounded Handle operations.
"""
from __future__ import annotations

import contextlib
import ast
import asyncio
import builtins
import contextvars
import concurrent.futures
import io
import json
import os
import queue
import sys
import threading
import traceback
import urllib.error
import urllib.parse
import urllib.request
from typing import Any, Iterable

_OPEN = builtins.open


def _guarded_open(file: Any, mode: str = "r", *args: Any, **kwargs: Any):
    """Keep ordinary program writes inside the supervisor-pinned cwd.

    This is a cooperative defense-in-depth layer. The process boundary and
    resource limits remain authoritative; a hostile local program can still
    deliberately bypass Python-level helpers through native subprocesses.
    """
    if any(flag in mode for flag in ("w", "a", "x", "+")):
        candidate = os.path.abspath(os.fspath(file))
        root = os.path.abspath(os.getcwd())
        if os.path.commonpath((candidate, root)) != root:
            raise PermissionError(f"program write is outside the pinned workspace: {candidate}")
    return _OPEN(file, mode, *args, **kwargs)


builtins.open = _guarded_open

_INVOCATION_CONTEXT: contextvars.ContextVar[dict[str, str]] = contextvars.ContextVar(
    "program_runtime_invocation_context", default={}
)

# Execution-local agent proof stays separate from caller/learning metadata and
# session globals. Resetting it prevents later submissions inheriting authority.
class _Budgets:
    """Client-side timeouts, handed down by the Go supervisor.

    These numbers are not declared here. `internal/budgets` is the single
    authority and marshals them into PROGRAM_RUNTIME_BUDGETS at spawn, because
    two independent lists of the same budgets is exactly how `discover` came to
    allow 10 seconds for a call the bridge is allowed 90 seconds to make.

    The fallbacks below apply only when the kernel is run outside its
    supervisor — a direct pytest invocation, say. They are deliberately equal
    to the shipped ladder so a test does not silently exercise a different
    contract, and `test_budgets_match_go_authority` pins them to it.
    """

    telemetry = 2.0
    describe = 20.0
    invoke = 100.0
    binding_invokes = {}

    @classmethod
    def load(cls, raw: str) -> None:
        try:
            declared = json.loads(raw) if raw.strip() else {}
        except json.JSONDecodeError:
            return
        if not isinstance(declared, dict):
            return
        for attribute, key in (("telemetry", "telemetry_seconds"), ("describe", "describe_seconds"), ("invoke", "invoke_seconds")):
            value = declared.get(key)
            if isinstance(value, (int, float)) and value > 0:
                setattr(cls, attribute, float(value))
        profiles = declared.get("binding_invoke_seconds", {})
        if isinstance(profiles, dict):
            cls.binding_invokes = {
                key: float(value) for key, value in profiles.items()
                if isinstance(key, str) and isinstance(value, (int, float)) and value > 0
            }

try:
    from safebuiltins import SAFE_BUILTIN_NAMES as _SAFE_BUILTIN_NAMES, SAFE_BUILTINS as _SAFE_BUILTINS
except ImportError:  # launched by absolute path without the host dir on sys.path
    sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
    from safebuiltins import SAFE_BUILTIN_NAMES as _SAFE_BUILTIN_NAMES, SAFE_BUILTINS as _SAFE_BUILTINS

try:
    from .bridge_transport import open_bridge_request as _open_bridge_request
except ImportError:  # The kernel also imports host modules as top-level modules.
    from bridge_transport import open_bridge_request as _open_bridge_request

# `open` is re-bound to the workspace-guarded wrapper installed above, so a
# program receives the guarded callable rather than the raw builtin.
_SAFE_BUILTINS = dict(_SAFE_BUILTINS)
_SAFE_BUILTINS["open"] = _guarded_open


from contracts import resolve_inputs
from program_helper import (
    HELPER_VERSION,
    SUPPORTED_HELPER_VERSIONS,
    AmbiguousResponse,
    BindingError,
    InvalidInput,
    ProgramHelper,
    ScenarioUnreachable,
    bridge_error,
    exception_for,
    validate_output_schema,
)
from tasks import Tasks, ACTIVE_TASK, library_result_metadata
from learn import Learn


_LIBRARY_STACK: contextvars.ContextVar[tuple[str, ...]] = contextvars.ContextVar("library_stack", default=())

_MISSING = object()


def _resolve_keyword_alias(
    canonical_name: str,
    canonical: object,
    alias_name: str,
    alias: object,
    *additional_aliases: object,
) -> Any:
    """Resolve additive keyword aliases without silently choosing a winner."""
    if len(additional_aliases) % 2:
        raise RuntimeError("keyword alias declaration must contain name/value pairs")
    candidates = [(canonical_name, canonical), (alias_name, alias)]
    candidates.extend(
        (str(additional_aliases[index]), additional_aliases[index + 1])
        for index in range(0, len(additional_aliases), 2)
    )
    provided = [(name, value) for name, value in candidates if value is not _MISSING]
    if len(provided) > 1:
        accepted = ", ".join(f"{name}=" for name, _ in candidates)
        received = ", ".join(f"{name}=" for name, _ in provided)
        raise TypeError(f"pass only one of {accepted}; received {received}")
    if not provided:
        accepted = ", ".join(name for name, _ in candidates)
        raise TypeError(f"missing required argument; accepted keywords: {accepted}")
    return provided[0][1]


def _reject_unknown_keywords(callable_name: str, unknown: dict[str, Any], accepted: Iterable[str]) -> None:
    """Raise one recovery-oriented error for every public convenience facade."""
    if not unknown:
        return
    offending = ", ".join(repr(name) for name in sorted(unknown))
    available = ", ".join(sorted(set(accepted)))
    noun = "keyword" if len(unknown) == 1 else "keywords"
    raise TypeError(f"{callable_name}() got unexpected {noun} {offending}; accepted keywords: {available}")


def _resolve_labels_schema(schema: object, labels: object) -> Any:
    """Turn the bounded classification convenience form into JSON Schema."""
    schema_provided = schema is not _MISSING
    labels_provided = labels is not _MISSING
    if schema_provided and labels_provided:
        raise TypeError("pass either schema= or labels=, not both")
    if not labels_provided:
        return None if not schema_provided else schema
    if not isinstance(labels, (list, tuple)):
        raise TypeError(f"labels must be a non-empty list of strings; got {labels!r}")
    if not labels:
        raise ValueError("labels must not be empty")
    for label in labels:
        if not isinstance(label, str):
            raise TypeError(f"labels must contain only strings; offending value {label!r}")
    return {
        "type": "object",
        "properties": {"label": {"type": "string", "enum": list(labels)}},
        "required": ["label"],
    }


class GroupedCount(int):
    """One group's bounded row count, usable as an int or via ``count()``."""

    def count(self) -> int:
        return int(self)


class GroupedCounts(dict[Any, GroupedCount]):
    """Mapping returned by ``Handle.group_by`` with a bounded count helper.

    The mapping remains a normal dict for existing callers. ``count`` reports
    the number of source rows represented by the groups, which makes the
    common ``handle.group_by(key).count()`` shape explicit without requiring
    callers to materialize the handle.
    """

    def count(self) -> int:
        return sum(self.values())


class Handle:
    def __init__(self, rows: Iterable[Any], label: str = "result", *, metadata: dict[str, Any] | None = None, raw: Any = None) -> None:
        self._rows = list(rows)
        self.label = label
        self._metadata = dict(metadata or {})
        self._raw = raw if raw is not None else list(self._rows)

    def __repr__(self) -> str:
        return f"Handle(label={self.label!r}, rows={len(self._rows)})"

    def count(self) -> int:
        return len(self._rows)

    def head(self, n: int = 5) -> list[Any]:
        return self._rows[: max(0, n)]

    def filter(self, predicate) -> "Handle":
        return Handle((row for row in self._rows if predicate(row)), self.label)

    def map(self, transform) -> "Handle":
        return Handle((transform(row) for row in self._rows), f"{self.label}.map")

    def select(self, *fields: str) -> "Handle":
        names = _field_names(fields)
        return Handle(({name: _field(row, name, "select") for name in names} for row in self._rows), f"{self.label}.select")

    def sort(self, key: str, reverse: bool = False) -> "Handle":
        return Handle(sorted(self._rows, key=lambda row: _field(row, key, "sort"), reverse=reverse), f"{self.label}.sort")

    def unique(self, key: str | None = None) -> "Handle":
        seen: set[Any] = set()
        unique_rows = []
        for row in self._rows:
            value = _field(row, key, "unique") if key else row
            try:
                marker = value if hash(value) is not None else repr(value)
            except TypeError:
                marker = repr(value)
            if marker not in seen:
                seen.add(marker)
                unique_rows.append(row)
        return Handle(unique_rows, f"{self.label}.unique")

    def agg(self, key: str, operation: str) -> int | float:
        values = [_field(row, key, "agg") for row in self._rows]
        if not values:
            raise ValueError("agg requires at least one row")
        operation = operation.lower().strip()
        if operation == "sum":
            return sum(values)
        if operation == "min":
            return min(values)
        if operation == "max":
            return max(values)
        if operation == "mean":
            return sum(values) / len(values)
        raise ValueError("agg operation must be one of: sum, min, max, mean")

    def join(self, other: "Handle", key: str | object = _MISSING, *, on: str | object = _MISSING) -> "Handle":
        key = _resolve_keyword_alias("key", key, "on", on)
        if not isinstance(other, Handle):
            raise TypeError("join requires another Handle")
        if len(self._rows) * max(1, len(other._rows)) > 100_000_000:
            raise MemoryError("join exceeds bounded comparison budget of 100000000 row pairs")
        right = {}
        for row in other._rows:
            right.setdefault(_field(row, key, "join"), []).append(row)
        joined = []
        for left in self._rows:
            for match in right.get(_field(left, key, "join"), []):
                if isinstance(left, dict) and isinstance(match, dict):
                    row = dict(left)
                    row.update(match)
                    joined.append(row)
                else:
                    joined.append((left, match))
        return Handle(joined, f"{self.label}.join")

    def group_by(self, key: str) -> GroupedCounts:
        if not self._rows:
            return GroupedCounts()
        counts: GroupedCounts = GroupedCounts()
        for row in self._rows:
            value = _field(row, key, "group_by")
            counts[value] = GroupedCount(counts.get(value, 0) + 1)
        return counts

    def materialize(self, limit: int | None = None) -> list[Any]:
        return list(self._rows if limit is None else self._rows[: max(0, limit)])

    def meta(self) -> dict[str, Any]:
        """Return non-row response fields without changing row materialization."""
        return dict(self._metadata)

    def raw(self) -> Any:
        """Return the decoded response message exactly as received."""
        return self._raw

    def __getitem__(self, item: int | slice) -> Any:
        if isinstance(item, slice):
            return Handle(self._rows[item], f"{self.label}[slice]")
        if isinstance(item, int):
            return self._rows[item]
        raise TypeError("Handle indices must be integers or slices")

    def __await__(self):
        async def return_self():
            return self

        return return_self().__await__()


def _looks_like_binding_name(name: str) -> bool:
    """Could this name plausibly have been an attempt to reach a binding?

    Python's own vocabulary is excluded: a dunder, a builtin the program did not
    receive, or a single-character loop variable is a language miss. Everything
    else is treated as a capability the agent expected to exist, which is the
    signal the Act denominator is built from.
    """
    if name.startswith("__") or len(name) < 3:
        return False
    return name not in _PYTHON_VOCABULARY


# Builtins the kernel deliberately withholds. A program referencing one of these
# made a language mistake, not a capability request.
_PYTHON_VOCABULARY = frozenset(
    set(dir(builtins))
    | {"self", "cls", "args", "kwargs", "exc", "err", "idx", "key", "val", "row", "item", "text", "data", "result", "handle1", "handle2", "handle_one", "handle_two", "prior_result", "data_store", "left", "right", "scenario"}
)


def _nearest_name(name: str, candidates: Iterable[str]) -> str:
    """Closest candidate by normalized edit distance, or empty when none is close.

    The floor matches the Go resolver's: a wrong suggestion is worse than none,
    because a model acts on it.
    """
    best, score = "", 0.0
    lower = name.lower()
    for candidate in candidates:
        value = _similarity(lower, candidate.lower())
        if value > score:
            best, score = candidate, value
    return best if score >= 0.62 else ""


def _similarity(left: str, right: str) -> float:
    if left == right:
        return 1.0
    if not left or not right:
        return 0.0
    previous = list(range(len(right) + 1))
    for i, left_char in enumerate(left, start=1):
        current = [i]
        for j, right_char in enumerate(right, start=1):
            current.append(min(current[j - 1] + 1, previous[j] + 1, previous[j - 1] + (left_char != right_char)))
        previous = current
    return 1 - previous[len(right)] / max(len(left), len(right))


def _projection_verb(
    root: "Namespace",
    verb: str,
    primary: str,
    *,
    aliases: tuple[str, ...] = (),
    options: tuple[str, ...] = (),
):
    """Bind one projection verb to its primary argument name.

    The returned callable accepts the primary argument positionally or by
    keyword and forwards every other keyword unchanged, so a verb reads the same
    way as ``discover`` at a call site.
    """

    accepted = (primary, *aliases, *options)

    def invoke(value: Any = _MISSING, **kwargs: Any) -> Handle:
        _reject_unknown_keywords(verb, {key: item for key, item in kwargs.items() if key not in accepted}, accepted)
        canonical = kwargs.pop(primary, _MISSING)
        if value is not _MISSING:
            if canonical is not _MISSING:
                raise TypeError(f"{verb}() got {primary!r} twice")
            canonical = value
        if aliases:
            alias_values: list[object] = []
            for alias in aliases:
                alias_values.extend((alias, kwargs.pop(alias, _MISSING)))
            canonical = _resolve_keyword_alias(primary, canonical, str(alias_values[0]), alias_values[1], *alias_values[2:])
        elif canonical is _MISSING:
            available = ", ".join(sorted(accepted))
            raise TypeError(f"{verb}() requires {primary}; accepted keywords: {available}")
        if not str(canonical).strip():
            available = ", ".join(sorted(accepted))
            raise TypeError(f"{verb}() requires a non-empty {primary}; accepted keywords: {available}")
        kwargs[primary] = canonical
        return root.projection(verb, **kwargs)

    invoke.__name__ = verb
    invoke.__doc__ = f"Governed {verb} projection; pass {primary} positionally or by keyword."
    return invoke


class ProgramGlobals(dict):
    """Session globals with a small, stable runtime-owned protected surface."""

    def __init__(self, *, protected: set[str], known_names: Iterable[str], unresolved_url: str = "", session_id: str = "") -> None:
        super().__init__()
        self._protected = frozenset(protected)
        self._known_names = tuple(sorted(set(known_names)))
        self._unresolved_url = unresolved_url.strip()
        self._session_id = session_id

    def _record_unresolved(self, name: str) -> None:
        if not self._unresolved_url:
            return
        endpoint = self._unresolved_url.rsplit("/", 1)[0] + "/unresolved"
        provenance = str(_INVOCATION_CONTEXT.get({}).get("provenance", ""))
        request = urllib.request.Request(
            endpoint,
            data=json.dumps({"session_id": self._session_id, "provenance": provenance, "attempted_name": name}).encode(),
            headers={"Content-Type": "application/json"},
            method="POST",
        )
        try:
            with _open_bridge_request(request, timeout=_Budgets.telemetry):
                pass
        except (urllib.error.HTTPError, urllib.error.URLError, TimeoutError, OSError):
            # Telemetry must never change the program's deterministic failure.
            pass

    def __missing__(self, name: str) -> Any:
        builtins = self.get("__builtins__", _SAFE_BUILTINS)
        if name in builtins:
            return builtins[name]
        # A name that only Python could have supplied is a language-level miss,
        # not an attempt to reach a governed capability. Recording it would fill
        # the unresolved-attempt ledger — the Act denominator's feedback signal —
        # with builtin and local-variable names.
        if not _looks_like_binding_name(name):
            raise NameError(f"name {name!r} is not defined")
        self._record_unresolved(name)
        nearest = _nearest_name(name, self._known_names)
        detail = f"; nearest match: {nearest!r}" if nearest else ""
        raise NameError(f"name {name!r} does not resolve to a governed binding namespace or a built-in{detail}")

    def __setitem__(self, name: str, value: Any) -> None:
        if name in self._protected and name in self:
            raise NameError(f"protected runtime name {name!r} cannot be assigned")
        super().__setitem__(name, value)


# The runtime verb surface, declared once.
#
# Every consumer derives from this tuple: the top-level builtin surface, the
# protected-name set that refuses shadowing, and `_ProjectNamespace`'s error
# message. Before it existed the same list was written out three times in three
# shapes, which is how the surface came to expose seven of ten verbs under
# `vrooli.` and three only at the top level.
_RUNTIME_VERB_NAMES = (
    "discover",
    "recall",
    "guide",
    "validate",
    "capture",
    "ai",
    "agent",
    "gather",
    "describe",
    "reachable",
    "lib",
    "tasks",
    "program",
    "learn",
)



def _discovery_unavailable_row(reason: str, mode: str) -> dict[str, Any]:
    """One row shape for every way discovery can fail to reach a verdict.

    `unavailable` is True and `null_verdict` is True: the caller has no binding
    *and* the absence is not evidence. A caller that only checks binding_id
    still behaves as before; one that checks `unavailable` can retry, fall back
    to `mode="fast"`, or report the dependency instead of concluding the fleet
    has no such capability.
    """
    return {"binding_id": "", "null_verdict": True, "unavailable": True, "reason": reason, "mode": mode}


class _ProjectNamespace:
    """The `vrooli.` root: project control-plane bindings and nothing else.

    This exists because `vrooli` used to be a full `Namespace`, and `Namespace`
    carries the runtime verbs as *methods*. Ordinary attribute lookup found
    those methods before `__getattr__` ran, so `vrooli.discover`, `vrooli.ai`,
    `vrooli.gather`, `vrooli.describe`, `vrooli.reachable`, `vrooli.agent`, and
    `vrooli.lib` all silently worked — while `vrooli.recall`, `vrooli.validate`,
    and `vrooli.capture`, which are closures rather than methods, did not.

    Nobody chose that 7-of-10 split; it was an artefact of how each verb
    happened to be implemented. It is the worst possible shape for a surface an
    agent has to learn, because it works often enough to be internalised and
    then fails unpredictably — two of twelve authoring-eval cases failed on
    exactly this. The documented rule has always been that `vrooli.` addresses
    the project CLI and never a verb, so the code now matches the rule.
    """

    def __init__(self, bindings: dict[str, Any] | None = None, invocations: list[dict[str, str]] | None = None) -> None:
        self._bindings = _normalize_bindings(bindings or {})
        self._invocations = invocations if invocations is not None else []

    def __getattr__(self, group: str) -> Any:
        if group in self._bindings:
            return _NamespaceGroup(group, self._bindings[group], self._invocations)
        if group in _RUNTIME_VERB_NAMES:
            raise AttributeError(
                f"{group!r} is a runtime verb, not a project command: call {group}(...) at the top level. "
                "`vrooli.` addresses the project control plane only."
            )
        raise AttributeError(f"no project command group {group!r} under `vrooli`")

    def __dir__(self) -> list[str]:
        return sorted(self._bindings)


class Namespace:
    def __init__(self, bindings: dict[str, Any] | None = None, invocations: list[dict[str, str]] | None = None, session_id: str = "", agent_bridge_url: str = "", bridge_url: str = "", discovery_url: str = "", reachability: dict[str, Any] | None = None, libraries: list[dict[str, Any]] | None = None, namespace_prefix: str = "") -> None:
        self._bindings = _normalize_bindings(bindings or {})
        self._invocations = invocations if invocations is not None else []
        self._session_id = session_id
        self._bridge_url = bridge_url.strip()
        self._bare_groups: dict[str, list[str]] = {}
        for scenario, groups in self._bindings.items():
            if not _is_scenario_map(groups):
                continue
            for group, commands in groups.items():
                paths = self._bare_groups.setdefault(group, [])
                paths.extend(f"{scenario}.{group}.{command}" for command in commands)
        for paths in self._bare_groups.values():
            paths.sort()
        self._agent = _DelegationSurface(session_id, agent_bridge_url, self._invocations) if agent_bridge_url else _DeferredSurface("agent-manager delegation")
        self._inference = _InferenceSurface(session_id, bridge_url, self._invocations) if bridge_url else _DeferredSurface("ai-gateway inference")
        self._discovery_url = discovery_url.strip()
        self._reachability_url = self._bridge_url.rsplit("/", 1)[0] + "/reachability" if self._bridge_url else ""
        self._reachability = _normalize_bindings(reachability or {})
        self.lib = _LibraryNamespace(self, libraries or [])
        self._project = _ProjectNamespace({}, self._invocations)
        self._namespace_prefix = namespace_prefix.strip(".")

    @property
    def ai(self) -> "_DeferredSurface":
        return self._inference

    @property
    def agent(self) -> "_DeferredSurface":
        return self._agent

    def describe(self, binding: str | object = _MISSING, *, binding_id: str | object = _MISSING, **unknown: Any) -> Handle:
        """Read a binding contract through the registry's live descriptor path."""
        _reject_unknown_keywords("describe", unknown, ("binding", "binding_id"))
        binding = _resolve_keyword_alias("binding", binding, "binding_id", binding_id)
        if not self._bridge_url:
            raise RuntimeError("program-runtime binding bridge is unavailable")
        endpoint = self._bridge_url.rsplit("/", 1)[0] + "/describe"
        request = urllib.request.Request(
            endpoint,
            data=json.dumps({"session_id": self._session_id, "binding": binding}).encode(),
            headers={"Content-Type": "application/json"},
            method="POST",
        )
        try:
            with _open_bridge_request(request, timeout=_Budgets.describe) as response:
                payload = json.loads(response.read().decode())
        except urllib.error.HTTPError as exc:
            detail = exc.read().decode(errors="replace")
            try:
                detail = json.loads(detail).get("error", detail)
            except json.JSONDecodeError:
                pass
            raise RuntimeError(str(detail)) from exc
        except (urllib.error.URLError, TimeoutError) as exc:
            raise RuntimeError(f"binding description bridge unavailable: {exc}") from exc
        rows = payload.get("arguments", []) if isinstance(payload, dict) else []
        return Handle(rows, f"vrooli.describe({binding})")

    def reachable(self, **unknown: Any) -> Handle:
        _reject_unknown_keywords("reachable", unknown, ())
        if self._reachability_url:
            request = urllib.request.Request(
                self._reachability_url,
                data=json.dumps({"session_id": self._session_id}).encode(),
                headers={"Content-Type": "application/json"},
                method="POST",
            )
            try:
                with _open_bridge_request(request, timeout=_Budgets.describe) as response:
                    live = json.loads(response.read().decode())
                if isinstance(live, dict):
                    rows = []
                    for scenario, status in sorted(live.items()):
                        status = status if isinstance(status, dict) else {}
                        rows.append({"scenario": scenario, "reachable": bool(status.get("reachable", False)), "reason": status.get("reason", ""), "checked_at": status.get("checked_at", "")})
                    return Handle(rows, "vrooli.reachable")
            except (urllib.error.HTTPError, urllib.error.URLError, TimeoutError, OSError, json.JSONDecodeError):
                pass
        rows = []
        for scenario, status in sorted(self._reachability.items()):
            rows.append({
                "scenario": scenario,
                "reachable": bool(status.get("reachable", True)) if isinstance(status, dict) else True,
                "reason": status.get("reason", "") if isinstance(status, dict) else "",
            })
        return Handle(rows, "vrooli.reachable")

    def __getattr__(self, group: str) -> Any:
        if group in self._bindings:
            value = self._bindings[group]
            if _is_scenario_map(value):
                return _NamespaceScenario(group, value, self._invocations)
            return _NamespaceGroup(group, value, self._invocations)
        if group in self._bare_groups:
            alternatives = ", ".join(self._bare_groups[group][:4])
            omitted = len(self._bare_groups[group]) - 4
            if omitted > 0:
                alternatives += f", (+{omitted} more)"
            raise AttributeError(
                f"bare governed binding group {group!r} has no unqualified namespace; "
                f"owning scenario path required, use qualified alternatives: {alternatives}"
            )
        raise AttributeError(f"no governed binding scenario or group {group!r}")

    def discover(self, intent: str | object = _MISSING, mode: str = "judged", **unknown: Any) -> Handle:
        """Resolve one governed capability by intent.

        `mode` selects the retrieval strategy and is accepted here because the
        kernel previously hardcoded `judged` with no way to opt out. That made a
        degraded judge indistinguishable from an empty fleet from inside a
        program, and it contradicted the skill, which has always documented
        three modes:

        - `fast`    deterministic provider ranking, no inference, sub-second.
        - `judged`  a governed judge picks one candidate. Highest precision,
                    but it costs a model round-trip and inherits its health.
        - `deep`    `judged` over paraphrased queries; widest recall.
        """
        _reject_unknown_keywords("discover", unknown, ("intent", "mode"))
        if intent is _MISSING or not str(intent).strip():
            raise TypeError("discover() requires a non-empty intent; accepted keywords: intent, mode")
        if mode not in ("fast", "judged", "deep"):
            raise ValueError('discover mode must be "fast", "judged", or "deep"')
        return self._discover_bridge(intent, mode)

    def projection(self, verb: str, **kwargs: Any) -> Handle:
        """Call a projection verb through the runtime's private bridge."""
        if not self._bridge_url:
            raise RuntimeError(f"program-runtime projection {verb} is unavailable")
        endpoint = self._bridge_url.rsplit("/", 1)[0] + "/projection/" + verb
        context = _INVOCATION_CONTEXT.get()
        payload = {**kwargs, "session_id": self._session_id, "program_id": context.get("program_id", ""), "provenance": context.get("provenance", "")}
        request = urllib.request.Request(endpoint, data=json.dumps(payload).encode(), headers={"Content-Type": "application/json"}, method="POST")
        try:
            with _open_bridge_request(request, timeout=_Budgets.invoke) as response:
                payload = json.loads(response.read().decode())
        except urllib.error.HTTPError as exc:
            detail = exc.read().decode(errors="replace")
            try:
                detail = json.loads(detail).get("error", detail)
            except json.JSONDecodeError:
                pass
            raise RuntimeError(str(detail)) from exc
        except (urllib.error.URLError, TimeoutError, OSError, json.JSONDecodeError) as exc:
            raise RuntimeError(f"program-runtime projection {verb} unavailable: {exc}") from exc
        if not isinstance(payload, dict):
            payload = {"value": payload}
        result = payload.get("result", {})
        if not isinstance(result, dict):
            result = {"value": result}
        rows_field = str(payload.get("rows_field", "")).strip()
        if rows_field:
            # Protobuf JSON omits empty repeated fields. That is an honest
            # zero-row Handle, not a malformed response. A present scalar or
            # object still violates the descriptor-derived projection contract.
            rows = result.get(rows_field, [])
            if not isinstance(rows, list):
                raise RuntimeError(
                    f"program-runtime projection {verb} response field {rows_field!r} is not a list"
                )
        else:
            rows = [result]
        metadata = {
            "verb": payload.get("verb", verb),
            "binding_id": payload.get("binding_id", ""),
            "owner": payload.get("owner", ""),
        }
        metadata.update({key: value for key, value in result.items() if key != rows_field})
        return Handle(rows, verb, metadata=metadata, raw=result)

    def _execute_library_source(self, spec: dict[str, Any], args: tuple[Any, ...], kwargs: dict[str, Any], *, _task_root=False) -> Handle:
        """Execute one library snapshot with the governed public runtime surface."""
        if args:
            raise TypeError("library programs accept named inputs")
        if spec.get("declaration", {}).get("learning_task") and not ACTIVE_TASK.get():
            name = str(spec.get("name", ""))
            identity = name if "." in name else str(spec.get("scenario", "")) + "." + name
            return Tasks(self, _INVOCATION_CONTEXT, Handle, _Budgets.invoke).run(
                operation=identity, inputs=kwargs, expected_digest=spec.get("digest", ""))
        name = str(spec.get("name", "program_runtime_library"))
        identity = name if "." in name or not spec.get("scenario") else f"{spec['scenario']}.{name}"
        source_name = identity
        free_text_inputs = [key for key, value in (spec.get("declaration", {}).get("inputs") or {}).items() if isinstance(value, dict) and value.get("free_text") is True]
        note_kinds = (spec.get("declaration", {}).get("learning", {}) or {}).get("note_kinds", {})
        bindings = spec.get("declaration", {}).get("bindings", [])
        declaration = spec.get("declaration", {})
        if declaration.get("output_schema") and not isinstance(declaration.get("_runtime_output_schema"), dict):
            raise exception_for("invalid_response", f"declared output schema is unavailable for {identity}", binding_id=identity)
        declared_helper = str((declaration.get("helpers") or {}).get("program", "")).strip() or HELPER_VERSION
        if declared_helper not in SUPPORTED_HELPER_VERSIONS:
            supported = ", ".join(sorted(SUPPORTED_HELPER_VERSIONS))
            raise ValueError(f"declared program requires program helper version {declared_helper!r}; this kernel supports {supported}")
        environment = _program_globals(
            self, self._project, source_name, free_text_inputs, note_kinds, bindings,
            (declaration.get("learning") or {}).get("baselines", {}),
            helper_version=declared_helper,
            output_contract=declaration.get("outputs") or {},
        )
        if spec.get("contract", False):
            environment["inputs"] = resolve_inputs(spec.get("declaration", {}), kwargs)
        elif kwargs:
            raise TypeError(f"unknown library inputs: {', '.join(sorted(kwargs))}")
        else:
            environment["inputs"] = {}
        # Preserve the existing library-local shorthands using the admitted
        # copies, so an alias cannot mutate the caller's supplied object.
        environment["intent"] = environment["inputs"].get("intent", "")
        environment["text"] = environment["inputs"].get("text", "")
        printed: list[dict[str, Any]] = []
        if spec.get("contract", False):
            # Contract programs print one envelope. Capture that value locally:
            # nested reads must not leak stdout or consume the parent's budget.
            def unique_pairs(pairs: list[tuple[str, Any]]) -> dict[str, Any]:
                obj: dict[str, Any] = {}
                for key, value in pairs:
                    if key in obj:
                        raise ValueError("declared contract envelope contains duplicate JSON keys")
                    obj[key] = value
                return obj

            def capture_envelope(*values: Any, **options: Any) -> None:
                if options or len(values) != 1 or printed:
                    raise ValueError("declared contract must print exactly one envelope")
                envelope = json.loads(values[0], object_pairs_hook=unique_pairs) if isinstance(values[0], str) else values[0]
                if not isinstance(envelope, dict):
                    raise ValueError("declared contract must print exactly one envelope")
                encoded = json.dumps(envelope, allow_nan=False)
                limit = spec.get("declaration", {}).get("budget", {}).get("output_bytes", 4096)
                if len(encoded.encode("utf-8")) > limit:
                    raise ValueError(f"declared contract envelope exceeds {limit} bytes")
                printed.append(json.loads(encoded))
            environment["__builtins__"]["print"] = capture_envelope
        stack = _LIBRARY_STACK.get()
        if identity in stack:
            raise ValueError(f"recursive library call: {' -> '.join((*stack, identity))}")
        if len(stack) >= 32:
            raise ValueError("library call depth exceeds 32")
        parent_context = dict(_INVOCATION_CONTEXT.get({}))
        if parent_context:
            # A nested library call is made by the running program harness.
            # Preserve explicit caller fields and identify this hop honestly.
            parent_context["harness"] = "program"
        parent_context["source"] = spec.get("source", "")
        caller_token = _INVOCATION_CONTEXT.set(parent_context)
        token = _LIBRARY_STACK.set((*stack, identity))
        try:
            exec(compile(str(spec.get("source", "")), f"<library:{name}>", "exec"), environment, environment)
        except Exception:
            learn = environment.get("learn")
            if isinstance(learn, Learn) and learn.started:
                try:
                    learn.finalize({"status": "failed", "evidence": []})
                except Exception:
                    pass
            raise
        finally:
            _LIBRARY_STACK.reset(token)
            _INVOCATION_CONTEXT.reset(caller_token)
        if spec.get("contract", False):
            if not printed:
                raise ValueError("declared contract must print exactly one envelope")
            value = printed[0]
            learn = environment.get("learn")
            if isinstance(learn, Learn):
                value = learn.finalize(value)
            if declaration.get("output_schema"):
                output_schema = declaration.get("_runtime_output_schema")
                if not isinstance(output_schema, dict):
                    raise exception_for("invalid_response", f"declared output schema is unavailable for {identity}", binding_id=identity)
                schema_issues = validate_output_schema(value, output_schema)
                if schema_issues:
                    detail = "; ".join(schema_issues[:4])
                    raise exception_for("invalid_response", f"output schema mismatch for {identity}: {detail}", binding_id=identity)
            # Finalization may attach learning evidence; enforce the same
            # declared budget on the actual value delivered to the caller.
            # A started learning finalizer may already have committed its
            # checkpoint and attached the only resume receipt. Do not turn that
            # result into an exception that discards both after the effect.
            # Legacy task roots likewise need the actual result for completion.
            if not _task_root and not (isinstance(learn, Learn) and learn.started):
                encoded = json.dumps(value, allow_nan=False)
                limit = spec.get("declaration", {}).get("budget", {}).get("output_bytes", 4096)
                if len(encoded.encode("utf-8")) > limit:
                    raise ValueError(f"declared contract envelope exceeds {limit} bytes after finalization")
            metadata = library_result_metadata(spec)
            schema_validation = metadata.get("output_schema_validation")
            if declaration.get("output_schema") and isinstance(schema_validation, dict):
                schema_validation["state"] = "validated"
                schema_validation.pop("reason", None)
            return Handle([value], f"lib.{identity}", metadata=metadata)
        value = environment.get("result")
        if isinstance(value, Handle):
            return value
        return Handle([{"library": name, "version": spec.get("version", 0), "value": value}], f"lib.{name}")

    def _discover_bridge(self, intent: str, mode: str = "judged") -> Handle:
        """Private bridge used by the seeded discover facade."""
        if self._discovery_url:
            try:
                request = urllib.request.Request(
                    self._discovery_url,
                    data=json.dumps({"intent": intent, "limit": 20, "mode": mode}).encode(),
                    headers={"Content-Type": "application/json"},
                    method="POST",
                )
                with _open_bridge_request(request, timeout=_Budgets.invoke) as response:
                    payload = json.loads(response.read().decode())
                result = payload.get("result") or {}
                binding = result.get("binding") or {}
                binding_id = result.get("bindingId", result.get("binding_id", ""))
                row = {
                    "id": binding_id,
                    "binding_id": binding_id,
                    "scenario": _segment(binding.get("scenario", "")),
                    "group": _segment(binding.get("group", "")),
                    "command": _segment(binding.get("command", "")),
                    "effect": binding.get("effect", ""),
                    "confidence": result.get("confidence", ""),
                    "method": result.get("method", ""),
                    "reason": result.get("reason", payload.get("reason", "")),
                    "alternatives": result.get("alternatives", []),
                    "arguments": result.get("arguments", []),
                    "null_verdict": not bool(binding_id),
                    # `unavailable` separates "discovery could not reach a
                    # verdict" from "the verdict is that nothing serves this".
                    # Both carry an empty binding_id, and the skill tells an
                    # agent that an empty binding_id is a stop — so before this
                    # field a degraded judge silently taught agents that no
                    # capability existed.
                    "unavailable": bool(result.get("unavailable", False)),
                    "mode": payload.get("mode", mode),
                }
                return Handle([row], "vrooli.discover")
            except (urllib.error.HTTPError, urllib.error.URLError, TimeoutError, OSError, json.JSONDecodeError) as exc:
                return Handle([_discovery_unavailable_row(f"discovery unavailable: {exc}", mode)], "vrooli.discover")
        return Handle([_discovery_unavailable_row("discovery unavailable: bridge is not configured", mode)], "vrooli.discover")

    def gather(self, *calls: Any, max_workers: int = 8, **unknown: Any) -> list[Handle]:
        """Run zero-argument binding callables concurrently and preserve order."""
        _reject_unknown_keywords("gather", unknown, ("max_workers",))
        if not calls:
            return []
        if any(not callable(call) for call in calls):
            raise TypeError("vrooli.gather accepts zero-argument callables")
        if max_workers <= 0:
            raise ValueError("vrooli.gather max_workers must be positive")
        with concurrent.futures.ThreadPoolExecutor(max_workers=max_workers) as executor:
            results: list[Handle] = []
            for offset in range(0, len(calls), max_workers):
                batch = calls[offset : offset + max_workers]
                futures = [executor.submit(contextvars.copy_context().run, call) for call in batch]
                results.extend(future.result() for future in futures)
            return results

    def callable_namespace(self) -> list[str]:
        paths: list[str] = []
        for scenario, groups in self._bindings.items():
            if not _is_scenario_map(groups):
                groups = {"": groups}
            for group, commands in groups.items():
                for command in commands:
                    parts = [scenario]
                    if group:
                        parts.append(group)
                    parts.append(command)
                    path = ".".join(parts)
                    if self._namespace_prefix:
                        path = self._namespace_prefix + "." + path
                    paths.append(path)
        return sorted(paths)


def _segment(value: str) -> str:
    return value.replace("-", "_")


def _normalize_bindings(bindings: dict[str, Any]) -> dict[str, Any]:
    return {_segment(key): _normalize_bindings(value) if isinstance(value, dict) else value for key, value in bindings.items()}


def _is_scenario_map(value: Any) -> bool:
    return isinstance(value, dict) and any(isinstance(child, dict) for child in value.values())


def _field_names(fields: tuple[str, ...]) -> tuple[str, ...]:
    if not fields:
        raise ValueError("select requires at least one field")
    names = tuple(str(field) for field in fields)
    if any(not name for name in names):
        raise ValueError("select field names must not be empty")
    return names


def _field(row: Any, key: str, operation: str) -> Any:
    if isinstance(row, dict):
        if key in row:
            return row[key]
        available = ", ".join(sorted(str(name) for name in row)) or "<none>"
    else:
        try:
            return getattr(row, key)
        except AttributeError:
            available = ", ".join(sorted(vars(row))) if hasattr(row, "__dict__") else "<unknown>"
    raise KeyError(f"{operation} key {key!r} is missing; available keys: {available}")


class _NamespaceScenario:
    def __init__(self, scenario: str, groups: dict[str, Any], invocations: list[dict[str, str]]) -> None:
        self._scenario = scenario
        self._groups = groups
        self._invocations = invocations

    def __getattr__(self, group: str) -> Any:
        root_commands = self._groups.get("")
        if isinstance(root_commands, dict) and group in root_commands:
            return root_commands[group]
        if group not in self._groups:
            raise AttributeError(f"no governed binding group {group!r} in scenario {self._scenario!r}")
        return _NamespaceGroup(f"{self._scenario}/{group}", self._groups[group], self._invocations)


class _LibraryNamespace:
    """Versioned, allowlisted facades for the promoted program library.

    Library source is retained as auditable metadata and evaluated only after
    operator promotion, inside the same bounded runtime environment. Library
    entries are not seeded aliases: ``lib`` is an explicit inventory of the
    programs an operator has promoted for reuse.
    """

    def __init__(self, owner: Namespace, libraries: list[dict[str, Any]]) -> None:
        self._owner = owner
        self._libraries = {
            _segment(str(item.get("name", ""))): item
            for item in libraries
            if item.get("name") and bool(item.get("current", True))
        }
        self._contracts: dict[str, dict[str, dict[str, Any]]] = {}
        for item in libraries:
            if item.get("contract") and item.get("scenario") and item.get("name"):
                scenario = _segment(str(item.get("scenario")))
                name = _segment(str(item.get("name")).split(".", 1)[-1])
                self._contracts.setdefault(scenario, {})[name] = item

    def available(self, name: str) -> bool:
        return name in self._libraries

    def list(self) -> Handle:
        rows = [
            {key: item.get(key, "") for key in ("name", "version", "description", "origin", "current", "scenario")}
            for item in sorted(self._libraries.values(), key=lambda value: str(value.get("name", "")))
        ]
        return Handle(rows, "lib.list")

    def __getattr__(self, name: str) -> Any:
        if name in self._contracts:
            return _ContractNamespace(self._owner, self._contracts[name])
        spec = self._libraries.get(name)
        if spec is None:
            raise AttributeError(f"library program {name!r} is not current and promoted")

        def invoke(*args: Any, **kwargs: Any) -> Handle:
            return self._owner._execute_library_source(spec, args, kwargs)

        invoke.__name__ = name
        return invoke


class _ContractNamespace:
    def __init__(self, owner: Namespace, contracts: dict[str, dict[str, Any]]) -> None:
        self._owner = owner
        self._contracts = contracts

    def __getattr__(self, name: str) -> Any:
        spec = self._contracts.get(name)
        if spec is None:
            raise AttributeError(f"declared contract {name!r} is not available")

        def invoke(*args: Any, **kwargs: Any) -> Handle:
            return self._owner._execute_library_source(spec, args, kwargs)

        invoke.__name__ = name
        return invoke


class _DeferredSurface:
    """Explicit placeholders for capabilities not promoted into this runtime."""

    def __init__(self, capability: str) -> None:
        self._capability = capability

    def __getattr__(self, operation: str) -> Any:
        def unavailable(*_args: Any, **_kwargs: Any) -> Any:
            raise RuntimeError(
                f"{self._capability} is unavailable: the required capability promotion is not complete; "
                "request an explicit governed binding"
            )

        unavailable.__name__ = operation
        return unavailable

    def __call__(self, *_args: Any, **_kwargs: Any) -> Any:
        raise RuntimeError(
            f"{self._capability} is unavailable: the required capability promotion is not complete; "
            "request an explicit governed binding"
        )


class _InferenceSurface:
    """Typed convenience facade over the governed ai-gateway Run binding."""

    def __init__(self, session_id: str, bridge_url: str, invocations: list[dict[str, str]]) -> None:
        self._run = BridgeBinding("ai-gateway/inference/run", "read", session_id, bridge_url, invocations)
        self._run_batch = BridgeBinding("ai-gateway/inference/run-batch", "read", session_id, bridge_url, invocations)

    def _invoke(self, role: str, source: str, schema: Any = None, instruction: str = "", *, turns: Any = None, attachments: Any = None, profile: str | None = None, temperature: float | None = None, max_output_tokens: int | None = None) -> Any:
        if schema is None:
            schema_json = ""
        elif isinstance(schema, str):
            schema_json = schema
        else:
            schema_json = json.dumps(schema, separators=(",", ":"))
        kwargs: dict[str, Any] = {"source": source, "schema_json": schema_json, "role": role}
        if instruction:
            kwargs["instruction"] = instruction
        if turns is not None:
            kwargs["turns"] = turns
        if attachments is not None:
            kwargs["attachments"] = attachments
        if profile is not None:
            kwargs["profile"] = profile
        # `is not None` rather than truthiness: 0.0 is a meaningful temperature
        # (deterministic sampling), so it must not be swallowed as "unset". Omitting
        # the key entirely is what lets the role's own declared sampling apply.
        if temperature is not None:
            kwargs["sampling"] = {"temperature": float(temperature)}
        if max_output_tokens is not None:
            kwargs["max_output_tokens"] = int(max_output_tokens)
        return self._run(**kwargs)

    def classify(self, source: str | Iterable[str] | object = _MISSING, schema: Any | object = _MISSING, instruction: str = "", *, text: str | Iterable[str] | object = _MISSING, texts: Iterable[str] | object = _MISSING, labels: Any | object = _MISSING, turns: Any = None, attachments: Any = None, profile: str | None = None, **unknown: Any) -> Any:
        _reject_unknown_keywords("ai.classify", unknown, ("source", "text", "texts", "schema", "labels", "instruction", "turns", "attachments", "profile"))
        source = _resolve_keyword_alias("source", source, "text", text, "texts", texts)
        schema = _resolve_labels_schema(schema, labels)
        if isinstance(source, (list, tuple)):
            if turns is not None or attachments is not None or profile is not None:
                raise TypeError("batch classification accepts source and schema only")
            return self._classify_batch(source, schema, instruction)
        return self._invoke("classify.fast", source, schema, instruction, turns=turns, attachments=attachments, profile=profile)

    def _classify_batch(self, sources: Iterable[str], schema: Any, instruction: str) -> Handle:
        values = list(sources)
        if any(not isinstance(value, str) for value in values):
            raise TypeError("classify source batches must contain only strings")
        if not values:
            return Handle([], "ai.classify(batch)", metadata={"role": "classify.fast"})
        if schema is None:
            schema_json = ""
        elif isinstance(schema, str):
            schema_json = schema
        else:
            schema_json = json.dumps(schema, separators=(",", ":"))
        response = self._run_batch(
            items=[{"source": value} for value in values],
            schema_json=schema_json,
            instruction=instruction,
            role="classify.fast",
        )
        payload = response.raw()
        results = payload.get("results", []) if isinstance(payload, dict) else []
        rows: list[dict[str, Any]] = []
        for source_value, result in zip(values, results):
            if not isinstance(result, dict):
                raise RuntimeError("ai-gateway batch returned a malformed result")
            error = result.get("error")
            if error:
                message = error.get("message", str(error)) if isinstance(error, dict) else str(error)
                raise RuntimeError(f"ai-gateway batch classification failed: {message}")
            raw_value = result.get("valueJson", result.get("value_json", ""))
            try:
                value = json.loads(raw_value) if isinstance(raw_value, str) else raw_value
            except json.JSONDecodeError as exc:
                raise RuntimeError("ai-gateway batch returned invalid JSON") from exc
            if isinstance(value, dict):
                row = dict(value)
            else:
                row = {"value": value}
            row.setdefault("text", source_value)
            rows.append(row)
        if len(results) != len(values):
            raise RuntimeError("ai-gateway batch returned an incomplete result set")
        return Handle(rows, "ai.classify(batch)", metadata={"role": "classify.fast"}, raw=payload)

    def extract(self, source: str | object = _MISSING, schema: Any = None, instruction: str = "", *, text: str | object = _MISSING, texts: Iterable[str] | object = _MISSING, turns: Any = None, attachments: Any = None, profile: str | None = None, **unknown: Any) -> Any:
        _reject_unknown_keywords("ai.extract", unknown, ("source", "text", "texts", "schema", "instruction", "turns", "attachments", "profile"))
        source = _resolve_keyword_alias("source", source, "text", text, "texts", texts)
        return self._invoke("extract.structured", source, schema, instruction, turns=turns, attachments=attachments, profile=profile)

    def judge(self, source: str | object = _MISSING, schema: Any = None, instruction: str = "", *, text: str | object = _MISSING, texts: Iterable[str] | object = _MISSING, turns: Any = None, attachments: Any = None, profile: str | None = None, **unknown: Any) -> Any:
        _reject_unknown_keywords("ai.judge", unknown, ("source", "text", "texts", "schema", "instruction", "turns", "attachments", "profile"))
        source = _resolve_keyword_alias("source", source, "text", text, "texts", texts)
        return self._invoke("judge.default", source, schema, instruction, turns=turns, attachments=attachments, profile=profile)

    def write(self, source: str | object = _MISSING, schema: Any = None, instruction: str = "", *, text: str | object = _MISSING, texts: Iterable[str] | object = _MISSING, turns: Any = None, attachments: Any = None, profile: str | None = None, temperature: float | None = None, max_output_tokens: int | None = None, **unknown: Any) -> Any:
        """Natural-prose generation. Unlike classify/extract/judge this role is
        overridable, so `temperature` is accepted here and refused there."""
        _reject_unknown_keywords("ai.write", unknown, ("source", "text", "texts", "schema", "instruction", "turns", "attachments", "profile", "temperature", "max_output_tokens"))
        source = _resolve_keyword_alias("source", source, "text", text, "texts", texts)
        return self._invoke("write.default", source, schema, instruction, turns=turns, attachments=attachments, profile=profile, temperature=temperature, max_output_tokens=max_output_tokens)

    def batch(self, sources: Iterable[Any], schema: Any = None, instruction: str = "", role: str = "classify.fast", **unknown: Any) -> Any:
        _reject_unknown_keywords("ai.batch", unknown, ("sources", "schema", "instruction", "role"))
        if schema is None:
            schema_json = ""
        elif isinstance(schema, str):
            schema_json = schema
        else:
            schema_json = json.dumps(schema, separators=(",", ":"))
        items = [source if isinstance(source, dict) else {"source": str(source)} for source in sources]
        kwargs: dict[str, Any] = {"items": items, "schema_json": schema_json, "role": role}
        if instruction:
            kwargs["instruction"] = instruction
        return self._run_batch(**kwargs)


class _DelegationSurface:
    def __init__(self, session_id: str, bridge_url: str, invocations: list[dict[str, str]]) -> None:
        self._session_id = session_id
        self._bridge_url = bridge_url
        self._invocations = invocations

    def _request(self, endpoint: str, request: dict[str, Any], timeout: float) -> dict[str, Any]:
        body = json.dumps(request).encode()
        http_request = urllib.request.Request(endpoint, data=body, headers={"Content-Type": "application/json"}, method="POST")
        try:
            with _open_bridge_request(http_request, timeout=timeout) as response:
                return json.loads(response.read().decode())
        except urllib.error.HTTPError as exc:
            detail = exc.read().decode(errors="replace")
            try:
                failure = json.loads(detail)
            except json.JSONDecodeError:
                failure = None
            if isinstance(failure, dict):
                detail = failure.get("error", detail)
                if failure.get("class"):
                    raise exception_for(
                        failure["class"], detail, binding_id=failure.get("binding_id", ""),
                        status=failure.get("status", ""), http_status=failure.get("http_status") or exc.code,
                    ) from exc
            raise RuntimeError(str(detail)) from exc
        except (urllib.error.URLError, TimeoutError) as exc:
            raise RuntimeError(f"agent-manager delegation unavailable: {exc}") from exc

    def start(self, **kwargs: Any) -> Handle:
        request = dict(kwargs)
        request["session_id"] = self._session_id
        request["program_id"] = _INVOCATION_CONTEXT.get({}).get("program_id", "")
        payload = self._request(self._bridge_url.rsplit("/", 1)[0] + "/start", request, 15)
        self._invocations.append({"binding_id": "agent/start", "effect": "write"})
        return Handle([payload], "agent/start")

    def collect(self, handle: Handle, wait_seconds: int = 0) -> Handle:
        if not isinstance(handle, Handle):
            raise TypeError("agent.collect requires a delegation Handle")
        rows = handle.head(1)
        if not rows or not isinstance(rows[0], dict) or not rows[0].get("execution_id"):
            raise ValueError("agent.collect requires a Handle returned by agent.start")
        seconds = max(0, min(int(wait_seconds), 300))
        row = rows[0]
        request = {
            "session_id": self._session_id,
            "execution_id": row["execution_id"],
            "recoverable": row.get("recoverable", False),
            "idempotency_key": row.get("idempotency_key", ""),
            "wait_seconds": seconds,
        }
        request["program_id"] = _INVOCATION_CONTEXT.get({}).get("program_id", "")
        payload = self._request(self._bridge_url.rsplit("/", 1)[0] + "/collect", request, max(15, seconds + 15))
        self._invocations.append({"binding_id": "agent/collect", "effect": "read"})
        return Handle([payload], "agent/collect")

    def run(self, **kwargs: Any) -> Handle:
        started = self.start(**kwargs)
        return self.collect(started, 30)


class _NamespaceGroup:
    def __init__(self, group: str, commands: dict[str, Any], invocations: list[dict[str, str]]) -> None:
        self._group = group
        self._commands = commands
        self._invocations = invocations

    def __getattr__(self, command: str) -> Any:
        if command not in self._commands:
            raise AttributeError(f"no governed binding command {command!r}")
        value = self._commands[command]
        if isinstance(value, dict):
            return _NamespaceGroup(f"{self._group}/{command}", value, self._invocations)
        if not callable(value):
            return value
        if getattr(value, "_records_invocation", False):
            return value

        def invoke(*args: Any, **kwargs: Any) -> Any:
            self._invocations.append({"binding_id": f"{self._group}/{command}"})
            return value(*args, **kwargs)

        invoke.__name__ = command
        return invoke


class BridgeBinding:
    """A callable that can only reach the Go governance bridge."""

    def __init__(self, binding_id: str, effect: str, session_id: str, bridge_url: str, invocations: list[dict[str, str]], reachable: bool = True, reachability_reason: str = "", rows_field: str = "", meta_fields: list[str] | None = None, row_field_candidates: list[str] | None = None, reachability_url: str = "", demand_start: bool = False, *, owner_relay: bool = False) -> None:
        self.binding_id = binding_id
        self.effect = effect
        self.session_id = session_id
        self.bridge_url = bridge_url
        self.invocations = invocations
        self.reachable = reachable
        self.reachability_reason = reachability_reason
        self.rows_field = rows_field
        self.meta_fields = list(meta_fields or [])
        self.row_field_candidates = list(row_field_candidates or [])
        self.reachability_url = reachability_url
        self.demand_start = demand_start
        self.owner_relay = owner_relay
        self.invoke_timeout = _Budgets.binding_invokes.get(binding_id, _Budgets.invoke)
        self._records_invocation = True

    def __call__(self, *args: Any, **kwargs: Any) -> Handle:
        if args:
            raise InvalidInput(f"{self.binding_id} accepts named proto fields, not positional arguments", binding_id=self.binding_id)
        confirmed = bool(kwargs.pop("_confirm", False))
        rows_override = kwargs.pop("rows", None)
        if rows_override is not None:
            rows_override = str(rows_override)
            if rows_override not in self.row_field_candidates:
                candidates = ", ".join(self.row_field_candidates) or "<none>"
                raise AmbiguousResponse(f"binding {self.binding_id} rows must be one of: {candidates}", binding_id=self.binding_id)
        elif self.row_field_candidates:
            candidates = ", ".join(self.row_field_candidates)
            raise AmbiguousResponse(f"binding {self.binding_id} has no determinable primary response field; candidate repeated fields: {candidates}", binding_id=self.binding_id)
        if not self.bridge_url:
            raise ScenarioUnreachable("program-runtime binding bridge is unavailable", binding_id=self.binding_id)
        # Go Execute owns live reachability admission. The separate
        # reachability endpoint remains available through reachable(), but
        # probing it here repeats the same decision before every invocation.
        # Keep the static guard for direct kernels without a Go bridge.
        if not self.reachability_url and not self.reachable and not self.demand_start:
            raise ScenarioUnreachable(f"binding {self.binding_id} is unreachable: {self.reachability_reason}", binding_id=self.binding_id)
        return self._invoke(kwargs, confirmed, rows_override)

    def _invoke(self, kwargs: dict[str, Any], confirmed: bool, rows_override: str | None = None) -> Handle:
        context = _INVOCATION_CONTEXT.get()
        request = json.dumps({"session_id": self.session_id, "program_id": context.get("program_id", ""), "provenance": context.get("provenance", ""), "binding_id": self.binding_id, "args": kwargs, "confirmed": confirmed, "rows": rows_override or ""}).encode()
        headers = {"Content-Type": "application/json"}
        if context.get("test_mode") == "1":
            headers["X-Vrooli-Test-Mode"] = "1"
        http_request = urllib.request.Request(self.bridge_url, data=request, headers=headers, method="POST")
        try:
            with _open_bridge_request(http_request, timeout=self.invoke_timeout, owner_relay=self.owner_relay) as response:
                payload = json.loads(response.read().decode())
        except urllib.error.HTTPError as exc:
            # The bridge writes a structured body: error, class, status,
            # http_status. The typed exception carries the closed class so a
            # program branches on `exc.klass`, never on the message text.
            detail: Any = exc.read().decode(errors="replace")
            try:
                detail = json.loads(detail)
            except json.JSONDecodeError:
                pass
            raise bridge_error(self.binding_id, exc.code, detail) from exc
        except (urllib.error.URLError, TimeoutError) as exc:
            raise ScenarioUnreachable(f"binding bridge unavailable: {exc}", binding_id=self.binding_id) from exc
        self.invocations.append({"binding_id": self.binding_id, "effect": self.effect})
        if not isinstance(payload, dict):
            raise BindingError(f"binding {self.binding_id} returned a non-object response", binding_id=self.binding_id)
        selected_rows_field = rows_override or self.rows_field
        if selected_rows_field == "$response":
            # A declared scalar primary field means the aggregate response
            # itself is the one Handle row. This keeps multi-list responses
            # usable without selecting an arbitrary repeated field.
            rows = [payload]
        elif selected_rows_field:
            rows = payload.get(selected_rows_field, [])
            if not isinstance(rows, list):
                raise BindingError(f"binding {self.binding_id} response field {selected_rows_field!r} is not a list", binding_id=self.binding_id)
        else:
            rows = [payload]
        metadata = {name: payload[name] for name in self.meta_fields if name in payload}
        return Handle(rows, self.binding_id, metadata=metadata, raw=payload)


class _ProgressBuffer(io.StringIO):
    def __init__(self, on_write) -> None:
        super().__init__()
        self._on_write = on_write

    def write(self, value: str) -> int:
        written = super().write(value)
        if self._on_write is not None:
            self._on_write(self.getvalue())
        return written


def _program_globals(root: Namespace, project: _ProjectNamespace, name: str, free_text_inputs=(), note_kinds=None, bindings=(), baselines=None, *, helper_version: str = HELPER_VERSION, output_contract: dict[str, Any] | None = None) -> ProgramGlobals:
    """Build one public surface for both session and library execution."""
    builtin_surface: dict[str, Any] = {
        "discover": root.discover,
        # Each verb accepts the same positional-or-keyword shape as
        # `discover`, so `recall("intent")` and `recall(intent="intent")`
        # are both valid. A keyword-only surface reads as an inconsistency
        # next to `discover` and is a needless first-attempt failure.
        "recall": _projection_verb(root, "recall", "intent", aliases=("query",), options=("depth", "rows")),
        "guide": _projection_verb(root, "guide", "task", aliases=("intent", "query", "text"), options=("rows",)),
        "validate": _projection_verb(root, "validate", "scenario", options=("depth", "rows")),
        "capture": _projection_verb(root, "capture", "text", options=("kind", "trigger", "approach", "evidence", "outcome", "rows")),
        "ai": root.ai,
        "agent": root.agent,
        "gather": root.gather,
        "describe": root.describe,
        "reachable": root.reachable,
        "lib": root.lib,
        "tasks": Tasks(root, _INVOCATION_CONTEXT, Handle, _Budgets.invoke),
        # The scaffolding every program used to copy: envelope, fail, guarded,
        # classify, run, report. One instance per environment; bound below
        # once the globals exist so `program.inputs()` reads the injected value.
        "program": ProgramHelper(helper_version, output_contract, _INVOCATION_CONTEXT),
        "learn": None,
    }
    # The surface must cover exactly the declared verbs. A verb added to
    # the tuple without a binding here — or bound here without being
    # declared — is the drift that produced the 7-of-10 split, so it fails
    # at kernel start rather than at some agent's first attempt.
    missing = [name for name in _RUNTIME_VERB_NAMES if name not in builtin_surface]
    extra = [name for name in builtin_surface if name not in _RUNTIME_VERB_NAMES]
    if missing or extra:
        raise RuntimeError(f"runtime verb surface drifted: missing={missing} unexpected={extra}")
    builtin_surface["vrooli"] = project
    builtin_surface["__vrooli__"] = root
    protected = set(_RUNTIME_VERB_NAMES) | {"vrooli", "__vrooli__"}
    unresolved_url = root._bridge_url.rsplit("/", 1)[0] + "/execute" if root._bridge_url else ""
    holder: dict[str, Any] = {}
    builtin_surface["learn"] = Learn(root, _INVOCATION_CONTEXT, lambda: holder.get("environment", {}).get("inputs", {}), name, free_text_inputs, note_kinds, bindings, baselines)
    environment = ProgramGlobals(protected=protected, known_names=[*root._bindings, *builtin_surface], unresolved_url=unresolved_url, session_id=root._session_id)
    holder["environment"] = environment
    environment["__name__"] = name
    environment["__builtins__"] = dict(_SAFE_BUILTINS)
    environment["Handle"] = Handle
    for name, value in builtin_surface.items():
        environment[name] = value
    for scenario, value in root._bindings.items():
        environment[scenario] = (
            _NamespaceScenario(scenario, value, root._invocations)
            if _is_scenario_map(value)
            else _NamespaceGroup(scenario, value, root._invocations)
        )
    builtin_surface["program"]._bind(environment)
    return environment


class SessionKernel:
    def __init__(self, bindings: dict[str, Any] | None = None, session_id: str = "", bridge_url: str = "", agent_bridge_url: str = "", discovery_url: str = "", libraries: list[dict[str, Any]] | None = None) -> None:
        self.invocations: list[dict[str, str]] = []
        self._loop = asyncio.new_event_loop()
        if bindings is None:
            bindings = {}
        binding_contract_specs = list(bindings) if isinstance(bindings, list) else []
        if isinstance(bindings, list):
            mapped: dict[str, dict[str, dict[str, Any]]] = {}
            reachability: dict[str, dict[str, Any]] = {}
            for spec in bindings:
                scenario_name = spec.get("scenario", "")
                scenario = _segment(spec.get("namespace") or scenario_name)
                group = _segment(spec.get("group", ""))
                command = _segment(spec["command"])
                reachable = bool(spec.get("reachable", True))
                reason = spec.get("reachability_reason", "")
                reachability[scenario] = {"reachable": reachable, "reason": reason}
                reachability_url = bridge_url.rsplit("/", 1)[0] + "/reachability" if bridge_url else ""
                command_segments = [_segment(segment) for segment in str(command).split("/") if segment]
                if not command_segments:
                    raise ValueError(f"binding {spec.get('id', '')!r} has an empty command path")
                commands = mapped.setdefault(scenario, {}).setdefault(group, {})
                for segment in command_segments[:-1]:
                    child = commands.setdefault(segment, {})
                    if not isinstance(child, dict):
                        raise ValueError(f"binding command path collides at {scenario}.{group}.{segment}")
                    commands = child
                leaf = command_segments[-1]
                if leaf in commands:
                    raise ValueError(f"binding command path collides at {scenario}.{group}.{'.'.join(command_segments)}")
                commands[leaf] = BridgeBinding(
                    spec["id"], spec.get("effect", ""), session_id, bridge_url, self.invocations,
                    reachable=reachable, reachability_reason=reason,
                    rows_field=spec.get("rows_field", ""), meta_fields=spec.get("meta_fields"),
                    row_field_candidates=spec.get("row_field_candidates"), reachability_url=reachability_url,
                    demand_start=bool(spec.get("demand_start")), owner_relay=bool(spec.get("owner_relay")),
                )
            bindings = mapped
        else:
            reachability = {scenario: {"reachable": True, "reason": ""} for scenario in bindings}
        project_bindings: dict[str, Any] = {}
        scenario_bindings: dict[str, Any] = {}
        for scenario, value in bindings.items():
            if scenario == "vrooli":
                project_bindings = value
            else:
                scenario_bindings[scenario] = value
        root = Namespace(scenario_bindings, self.invocations, session_id, agent_bridge_url, bridge_url, discovery_url, reachability, libraries)
        # `vrooli` is a project-command namespace, deliberately not a Namespace:
        # see _ProjectNamespace for why the verbs must not leak onto it.
        project = _ProjectNamespace(project_bindings, self.invocations)
        root._project = project
        root._binding_contract_specs = binding_contract_specs
        self.globals = _program_globals(root, project, "program_runtime_session")

    def execute(self, source: str, include_materialized: bool = False, program_id: str = "", provenance: str = "", caller: dict[str, str] | None = None, progress=None, test_mode: bool = False, declared_helper_contract: dict[str, Any] | None = None, persistent_task_authority_unavailable: bool = False) -> dict[str, Any]:
        output = _ProgressBuffer(progress)
        self.invocations.clear()
        context = {"program_id": program_id, "provenance": provenance, "source": source}
        if persistent_task_authority_unavailable:
            context["persistent_task_authority_unavailable"] = True
        if test_mode:
            context["test_mode"] = "1"
        for key in ("run_id", "agent_profile", "skill_id", "harness"):
            value = str((caller or {}).get(key, "")).strip()
            if value:
                context[key] = value
        context_token = _INVOCATION_CONTEXT.set(context)
        task_token = ACTIVE_TASK.set(None)
        # Only the owner-provided private pipe may configure this helper. A
        # fresh instance per submission prevents a declared contract from
        # leaking into the next ad-hoc execution in a persistent session.
        declared = declared_helper_contract if isinstance(declared_helper_contract, dict) else {}
        helper_version = str(declared.get("version") or HELPER_VERSION)
        helper_outputs = declared.get("outputs") if isinstance(declared.get("outputs"), dict) else {}
        helper = ProgramHelper(helper_version, helper_outputs, _INVOCATION_CONTEXT)
        helper._bind(self.globals)
        dict.__setitem__(self.globals, "program", helper)
        learn = dict.get(self.globals, "learn")
        if isinstance(learn, Learn):
            learn.reset(program_id or "")
        learning_receipt = None
        try:
            if helper_version not in SUPPORTED_HELPER_VERSIONS:
                supported = ", ".join(sorted(SUPPORTED_HELPER_VERSIONS))
                raise ValueError(f"declared program requires program helper version {helper_version!r}; this kernel supports {supported}")
            with contextlib.redirect_stdout(output):
                tree = ast.parse(source, "<program>", "exec")
                last_expression = None
                if tree.body and isinstance(tree.body[-1], ast.Expr):
                    last_expression = tree.body[-1].value
                    tree.body[-1] = ast.Assign(targets=[ast.Name(id="__program_result", ctx=ast.Store())], value=last_expression)
                ast.fix_missing_locations(tree)
                code = compile(tree, "<program>", "exec", flags=ast.PyCF_ALLOW_TOP_LEVEL_AWAIT)
                result = eval(code, self.globals, self.globals)
                if result is not None:
                    self._loop.run_until_complete(result)
                if last_expression is not None:
                    value = self.globals.pop("__program_result", None)
                    if value is not None:
                        print(repr(value))
            if isinstance(learn, Learn) and learn.started:
                learning_receipt = learn.finalize({"status": "ok", "evidence": []}).get("learning")
            raw_stdout = output.getvalue()
            limit = MATERIALIZED_OUTPUT_LIMIT if include_materialized else DEFAULT_OUTPUT_LIMIT
            agent_stdout = _bounded_text(raw_stdout, limit)
            response = {"type": "result", "ok": True, "stdout": agent_stdout, "context_bytes": len(raw_stdout.encode()), "agent_bytes": len(agent_stdout.encode()), "output_limit_bytes": limit, "invocations": list(self.invocations)}
            if learning_receipt is not None:
                response["learning"] = learning_receipt
            return response
        except Exception as exc:  # noqa: BLE001 - wire the program failure, never crash the host
            if isinstance(learn, Learn) and learn.started:
                try:
                    learning_receipt = learn.finalize({"status": "failed", "evidence": []}).get("learning")
                except Exception:
                    pass
            raw_stdout = output.getvalue()
            limit = MATERIALIZED_OUTPUT_LIMIT if include_materialized else DEFAULT_OUTPUT_LIMIT
            agent_stdout = _bounded_text(raw_stdout, limit)
            response = {"type": "result", "ok": False, "stdout": agent_stdout, "context_bytes": len(raw_stdout.encode()), "agent_bytes": len(agent_stdout.encode()), "output_limit_bytes": limit, "error": f"{type(exc).__name__}: {exc}", "traceback": traceback.format_exc(limit=4), "invocations": list(self.invocations)}
            if learning_receipt is not None:
                response["learning"] = learning_receipt
            return response
        finally:
            _INVOCATION_CONTEXT.reset(context_token)
            ACTIVE_TASK.reset(task_token)


DEFAULT_OUTPUT_LIMIT = 4096
MATERIALIZED_OUTPUT_LIMIT = 65536


def _bounded_text(value: str, limit: int) -> str:
    if limit < 1:
        return ""
    encoded = value.encode("utf-8")
    if len(encoded) <= limit:
        return value
    suffix = "…"
    suffix_bytes = suffix.encode("utf-8")
    if len(suffix_bytes) >= limit:
        return encoded[:limit].decode("utf-8", errors="ignore")
    prefix = encoded[: limit - len(suffix_bytes)].decode("utf-8", errors="ignore")
    return prefix + suffix


def _output_response(raw_stdout: str, include_materialized: bool, response_type: str) -> dict[str, Any]:
    limit = MATERIALIZED_OUTPUT_LIMIT if include_materialized else DEFAULT_OUTPUT_LIMIT
    agent_stdout = _bounded_text(raw_stdout, limit)
    return {"type": response_type, "ok": True, "stdout": agent_stdout, "context_bytes": len(raw_stdout.encode()), "agent_bytes": len(agent_stdout.encode()), "output_limit_bytes": limit}


def serve() -> None:
    # Budgets are loaded before anything can issue a request, so no call ever
    # runs against the standalone fallbacks while supervised.
    _Budgets.load(os.environ.get("PROGRAM_RUNTIME_BUDGETS", ""))
    bindings = []
    binding_path = os.environ.get("PROGRAM_RUNTIME_BINDINGS_FILE", "")
    if binding_path:
        try:
            with open(binding_path, encoding="utf-8") as handle:
                bindings = json.load(handle)
        except (OSError, json.JSONDecodeError):
            bindings = []
    else:
        try:
            bindings = json.loads(os.environ.get("PROGRAM_RUNTIME_BINDINGS", "[]"))
        except json.JSONDecodeError:
            bindings = []
    libraries = []
    library_path = os.environ.get("PROGRAM_RUNTIME_LIBRARIES_FILE", "")
    if library_path:
        try:
            with open(library_path, encoding="utf-8") as handle:
                libraries = json.load(handle)
        except (OSError, json.JSONDecodeError):
            libraries = []
    kernel = SessionKernel(bindings, os.environ.get("PROGRAM_RUNTIME_SESSION_ID", ""), os.environ.get("PROGRAM_RUNTIME_BRIDGE_URL", ""), os.environ.get("PROGRAM_RUNTIME_AGENT_BRIDGE_URL", ""), os.environ.get("PROGRAM_RUNTIME_DISCOVERY_URL", ""), libraries)
    protocol_stdout = sys.stdout

    def send(response: dict[str, Any]) -> None:
        protocol_stdout.write(json.dumps(response, separators=(",", ":")) + "\n")
        protocol_stdout.flush()

    for line in sys.stdin:
        if not line.strip():
            continue
        try:
            request = json.loads(line)
            include_materialized = bool(request.get("include_materialized", False))
            updates: queue.Queue[dict[str, Any]] = queue.Queue(maxsize=1)

            def progress(raw_stdout: str) -> None:
                response = _output_response(raw_stdout, include_materialized, "progress")
                try:
                    updates.put_nowait(response)
                except queue.Full:
                    try:
                        updates.get_nowait()
                    except queue.Empty:
                        pass
                    try:
                        updates.put_nowait(response)
                    except queue.Full:
                        pass

            result: dict[str, Any] = {}

            def run() -> None:
                result.update(kernel.execute(str(request.get("source", "")), include_materialized, str(request.get("program_id", "")), str(request.get("provenance", "")), request.get("caller") or {}, progress, bool(request.get("test_mode", False)), request.get("declared_helper_contract"), bool(request.get("persistent_task_authority_unavailable", False))))

            worker = threading.Thread(target=run, name="program-runtime-kernel", daemon=True)
            worker.start()
            while worker.is_alive() or not updates.empty():
                try:
                    send(updates.get(timeout=0.1))
                except queue.Empty:
                    pass
            send(result)
            continue
        except Exception as exc:  # malformed transport input is a request failure
            send({"type": "result", "ok": False, "error": f"protocol error: {exc}"})


if __name__ == "__main__":
    serve()
