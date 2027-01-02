from common.v1 import metrics_pb2 as _metrics_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class LighthouseOutcome(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    LIGHTHOUSE_OUTCOME_UNSPECIFIED: _ClassVar[LighthouseOutcome]
    LIGHTHOUSE_OUTCOME_SCORED: _ClassVar[LighthouseOutcome]
    LIGHTHOUSE_OUTCOME_SKIPPED: _ClassVar[LighthouseOutcome]
    LIGHTHOUSE_OUTCOME_FAILED: _ClassVar[LighthouseOutcome]

class LighthouseScope(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    LIGHTHOUSE_SCOPE_UNSPECIFIED: _ClassVar[LighthouseScope]
    LIGHTHOUSE_SCOPE_CONFIGURED_PAGES: _ClassVar[LighthouseScope]
    LIGHTHOUSE_SCOPE_ANONYMOUS_LANDING: _ClassVar[LighthouseScope]

class LighthouseAccessibilityStatus(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    LIGHTHOUSE_ACCESSIBILITY_STATUS_UNSPECIFIED: _ClassVar[LighthouseAccessibilityStatus]
    LIGHTHOUSE_ACCESSIBILITY_STATUS_OBSERVED_NON_GATING: _ClassVar[LighthouseAccessibilityStatus]
LIGHTHOUSE_OUTCOME_UNSPECIFIED: LighthouseOutcome
LIGHTHOUSE_OUTCOME_SCORED: LighthouseOutcome
LIGHTHOUSE_OUTCOME_SKIPPED: LighthouseOutcome
LIGHTHOUSE_OUTCOME_FAILED: LighthouseOutcome
LIGHTHOUSE_SCOPE_UNSPECIFIED: LighthouseScope
LIGHTHOUSE_SCOPE_CONFIGURED_PAGES: LighthouseScope
LIGHTHOUSE_SCOPE_ANONYMOUS_LANDING: LighthouseScope
LIGHTHOUSE_ACCESSIBILITY_STATUS_UNSPECIFIED: LighthouseAccessibilityStatus
LIGHTHOUSE_ACCESSIBILITY_STATUS_OBSERVED_NON_GATING: LighthouseAccessibilityStatus

class RunLighthouseRequest(_message.Message):
    __slots__ = ("scenario", "path", "route_path", "cold_loads", "reviewed_url")
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    PATH_FIELD_NUMBER: _ClassVar[int]
    ROUTE_PATH_FIELD_NUMBER: _ClassVar[int]
    COLD_LOADS_FIELD_NUMBER: _ClassVar[int]
    REVIEWED_URL_FIELD_NUMBER: _ClassVar[int]
    scenario: str
    path: str
    route_path: str
    cold_loads: int
    reviewed_url: str
    def __init__(self, scenario: _Optional[str] = ..., path: _Optional[str] = ..., route_path: _Optional[str] = ..., cold_loads: _Optional[int] = ..., reviewed_url: _Optional[str] = ...) -> None: ...

class RunLighthouseResponse(_message.Message):
    __slots__ = ("scenario", "outcome", "pages", "reason", "metrics", "route_path", "cold_loads", "scope")
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    OUTCOME_FIELD_NUMBER: _ClassVar[int]
    PAGES_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    METRICS_FIELD_NUMBER: _ClassVar[int]
    ROUTE_PATH_FIELD_NUMBER: _ClassVar[int]
    COLD_LOADS_FIELD_NUMBER: _ClassVar[int]
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    scenario: str
    outcome: LighthouseOutcome
    pages: _containers.RepeatedCompositeFieldContainer[PageScore]
    reason: str
    metrics: _metrics_pb2.ExecutionMetrics
    route_path: str
    cold_loads: int
    scope: LighthouseScope
    def __init__(self, scenario: _Optional[str] = ..., outcome: _Optional[_Union[LighthouseOutcome, str]] = ..., pages: _Optional[_Iterable[_Union[PageScore, _Mapping]]] = ..., reason: _Optional[str] = ..., metrics: _Optional[_Union[_metrics_pb2.ExecutionMetrics, _Mapping]] = ..., route_path: _Optional[str] = ..., cold_loads: _Optional[int] = ..., scope: _Optional[_Union[LighthouseScope, str]] = ...) -> None: ...

class PageScore(_message.Message):
    __slots__ = ("url", "performance", "accessibility", "best_practices", "seo", "violations", "accessibility_status", "error_violations", "lcp_ms")
    URL_FIELD_NUMBER: _ClassVar[int]
    PERFORMANCE_FIELD_NUMBER: _ClassVar[int]
    ACCESSIBILITY_FIELD_NUMBER: _ClassVar[int]
    BEST_PRACTICES_FIELD_NUMBER: _ClassVar[int]
    SEO_FIELD_NUMBER: _ClassVar[int]
    VIOLATIONS_FIELD_NUMBER: _ClassVar[int]
    ACCESSIBILITY_STATUS_FIELD_NUMBER: _ClassVar[int]
    ERROR_VIOLATIONS_FIELD_NUMBER: _ClassVar[int]
    LCP_MS_FIELD_NUMBER: _ClassVar[int]
    url: str
    performance: float
    accessibility: float
    best_practices: float
    seo: float
    violations: _containers.RepeatedScalarFieldContainer[str]
    accessibility_status: LighthouseAccessibilityStatus
    error_violations: _containers.RepeatedScalarFieldContainer[str]
    lcp_ms: int
    def __init__(self, url: _Optional[str] = ..., performance: _Optional[float] = ..., accessibility: _Optional[float] = ..., best_practices: _Optional[float] = ..., seo: _Optional[float] = ..., violations: _Optional[_Iterable[str]] = ..., accessibility_status: _Optional[_Union[LighthouseAccessibilityStatus, str]] = ..., error_violations: _Optional[_Iterable[str]] = ..., lcp_ms: _Optional[int] = ...) -> None: ...
