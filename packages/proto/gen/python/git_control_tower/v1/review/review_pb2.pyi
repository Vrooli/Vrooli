from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class GetReviewSummaryRequest(_message.Message):
    __slots__ = ("repository_id", "scenario_name", "details")
    REPOSITORY_ID_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_NAME_FIELD_NUMBER: _ClassVar[int]
    DETAILS_FIELD_NUMBER: _ClassVar[int]
    repository_id: int
    scenario_name: str
    details: int
    def __init__(self, repository_id: _Optional[int] = ..., scenario_name: _Optional[str] = ..., details: _Optional[int] = ...) -> None: ...

class GetReviewJobStatusRequest(_message.Message):
    __slots__ = ("repository_id", "job_id")
    REPOSITORY_ID_FIELD_NUMBER: _ClassVar[int]
    JOB_ID_FIELD_NUMBER: _ClassVar[int]
    repository_id: int
    job_id: str
    def __init__(self, repository_id: _Optional[int] = ..., job_id: _Optional[str] = ...) -> None: ...

class ReviewSummary(_message.Message):
    __slots__ = ("scenario_name", "readiness", "dimensions", "dimension_statuses", "check_statuses", "capabilities", "timestamp")
    class DimensionStatusesEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    class CheckStatusesEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    class CapabilitiesEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: bool
        def __init__(self, key: _Optional[str] = ..., value: _Optional[bool] = ...) -> None: ...
    SCENARIO_NAME_FIELD_NUMBER: _ClassVar[int]
    READINESS_FIELD_NUMBER: _ClassVar[int]
    DIMENSIONS_FIELD_NUMBER: _ClassVar[int]
    DIMENSION_STATUSES_FIELD_NUMBER: _ClassVar[int]
    CHECK_STATUSES_FIELD_NUMBER: _ClassVar[int]
    CAPABILITIES_FIELD_NUMBER: _ClassVar[int]
    TIMESTAMP_FIELD_NUMBER: _ClassVar[int]
    scenario_name: str
    readiness: str
    dimensions: ReviewDimensions
    dimension_statuses: _containers.ScalarMap[str, str]
    check_statuses: _containers.ScalarMap[str, str]
    capabilities: _containers.ScalarMap[str, bool]
    timestamp: str
    def __init__(self, scenario_name: _Optional[str] = ..., readiness: _Optional[str] = ..., dimensions: _Optional[_Union[ReviewDimensions, _Mapping]] = ..., dimension_statuses: _Optional[_Mapping[str, str]] = ..., check_statuses: _Optional[_Mapping[str, str]] = ..., capabilities: _Optional[_Mapping[str, bool]] = ..., timestamp: _Optional[str] = ...) -> None: ...

class ReviewDimensions(_message.Message):
    __slots__ = ("code_quality", "tests", "standards", "visual", "provenance")
    CODE_QUALITY_FIELD_NUMBER: _ClassVar[int]
    TESTS_FIELD_NUMBER: _ClassVar[int]
    STANDARDS_FIELD_NUMBER: _ClassVar[int]
    VISUAL_FIELD_NUMBER: _ClassVar[int]
    PROVENANCE_FIELD_NUMBER: _ClassVar[int]
    code_quality: CodeQualityDimension
    tests: TestsDimension
    standards: StandardsDimension
    visual: VisualDimension
    provenance: ProvenanceDimension
    def __init__(self, code_quality: _Optional[_Union[CodeQualityDimension, _Mapping]] = ..., tests: _Optional[_Union[TestsDimension, _Mapping]] = ..., standards: _Optional[_Union[StandardsDimension, _Mapping]] = ..., visual: _Optional[_Union[VisualDimension, _Mapping]] = ..., provenance: _Optional[_Union[ProvenanceDimension, _Mapping]] = ...) -> None: ...

class CodeQualityDimension(_message.Message):
    __slots__ = ("available", "score", "violations", "stale", "last_scan", "top_issues")
    AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    SCORE_FIELD_NUMBER: _ClassVar[int]
    VIOLATIONS_FIELD_NUMBER: _ClassVar[int]
    STALE_FIELD_NUMBER: _ClassVar[int]
    LAST_SCAN_FIELD_NUMBER: _ClassVar[int]
    TOP_ISSUES_FIELD_NUMBER: _ClassVar[int]
    available: bool
    score: float
    violations: int
    stale: bool
    last_scan: str
    top_issues: _containers.RepeatedCompositeFieldContainer[CodeQualityIssue]
    def __init__(self, available: _Optional[bool] = ..., score: _Optional[float] = ..., violations: _Optional[int] = ..., stale: _Optional[bool] = ..., last_scan: _Optional[str] = ..., top_issues: _Optional[_Iterable[_Union[CodeQualityIssue, _Mapping]]] = ...) -> None: ...

class CodeQualityIssue(_message.Message):
    __slots__ = ("category", "count")
    CATEGORY_FIELD_NUMBER: _ClassVar[int]
    COUNT_FIELD_NUMBER: _ClassVar[int]
    category: str
    count: int
    def __init__(self, category: _Optional[str] = ..., count: _Optional[int] = ...) -> None: ...

class TestsDimension(_message.Message):
    __slots__ = ("available", "passed", "total", "passed_count", "failed_count", "last_run", "failures")
    AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    PASSED_FIELD_NUMBER: _ClassVar[int]
    TOTAL_FIELD_NUMBER: _ClassVar[int]
    PASSED_COUNT_FIELD_NUMBER: _ClassVar[int]
    FAILED_COUNT_FIELD_NUMBER: _ClassVar[int]
    LAST_RUN_FIELD_NUMBER: _ClassVar[int]
    FAILURES_FIELD_NUMBER: _ClassVar[int]
    available: bool
    passed: bool
    total: int
    passed_count: int
    failed_count: int
    last_run: str
    failures: _containers.RepeatedCompositeFieldContainer[TestFailure]
    def __init__(self, available: _Optional[bool] = ..., passed: _Optional[bool] = ..., total: _Optional[int] = ..., passed_count: _Optional[int] = ..., failed_count: _Optional[int] = ..., last_run: _Optional[str] = ..., failures: _Optional[_Iterable[_Union[TestFailure, _Mapping]]] = ...) -> None: ...

class TestFailure(_message.Message):
    __slots__ = ("phase", "error", "classification", "remediation")
    PHASE_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    CLASSIFICATION_FIELD_NUMBER: _ClassVar[int]
    REMEDIATION_FIELD_NUMBER: _ClassVar[int]
    phase: str
    error: str
    classification: str
    remediation: str
    def __init__(self, phase: _Optional[str] = ..., error: _Optional[str] = ..., classification: _Optional[str] = ..., remediation: _Optional[str] = ...) -> None: ...

class StandardsDimension(_message.Message):
    __slots__ = ("available", "blocking_violations", "warnings", "total_violations", "top_violations")
    AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    BLOCKING_VIOLATIONS_FIELD_NUMBER: _ClassVar[int]
    WARNINGS_FIELD_NUMBER: _ClassVar[int]
    TOTAL_VIOLATIONS_FIELD_NUMBER: _ClassVar[int]
    TOP_VIOLATIONS_FIELD_NUMBER: _ClassVar[int]
    available: bool
    blocking_violations: int
    warnings: int
    total_violations: int
    top_violations: _containers.RepeatedCompositeFieldContainer[StandardsViolationDetail]
    def __init__(self, available: _Optional[bool] = ..., blocking_violations: _Optional[int] = ..., warnings: _Optional[int] = ..., total_violations: _Optional[int] = ..., top_violations: _Optional[_Iterable[_Union[StandardsViolationDetail, _Mapping]]] = ...) -> None: ...

class StandardsViolationDetail(_message.Message):
    __slots__ = ("file_path", "line_number", "title", "severity", "recommendation")
    FILE_PATH_FIELD_NUMBER: _ClassVar[int]
    LINE_NUMBER_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    SEVERITY_FIELD_NUMBER: _ClassVar[int]
    RECOMMENDATION_FIELD_NUMBER: _ClassVar[int]
    file_path: str
    line_number: int
    title: str
    severity: str
    recommendation: str
    def __init__(self, file_path: _Optional[str] = ..., line_number: _Optional[int] = ..., title: _Optional[str] = ..., severity: _Optional[str] = ..., recommendation: _Optional[str] = ...) -> None: ...

class VisualDimension(_message.Message):
    __slots__ = ("available", "screenshot_count", "stale", "latest_capture")
    AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    SCREENSHOT_COUNT_FIELD_NUMBER: _ClassVar[int]
    STALE_FIELD_NUMBER: _ClassVar[int]
    LATEST_CAPTURE_FIELD_NUMBER: _ClassVar[int]
    available: bool
    screenshot_count: int
    stale: bool
    latest_capture: VisualCaptureMeta
    def __init__(self, available: _Optional[bool] = ..., screenshot_count: _Optional[int] = ..., stale: _Optional[bool] = ..., latest_capture: _Optional[_Union[VisualCaptureMeta, _Mapping]] = ...) -> None: ...

class VisualCaptureMeta(_message.Message):
    __slots__ = ("captured_at", "commit_hash", "screenshot_count")
    CAPTURED_AT_FIELD_NUMBER: _ClassVar[int]
    COMMIT_HASH_FIELD_NUMBER: _ClassVar[int]
    SCREENSHOT_COUNT_FIELD_NUMBER: _ClassVar[int]
    captured_at: str
    commit_hash: str
    screenshot_count: int
    def __init__(self, captured_at: _Optional[str] = ..., commit_hash: _Optional[str] = ..., screenshot_count: _Optional[int] = ...) -> None: ...

class ProvenanceDimension(_message.Message):
    __slots__ = ("available", "traced_files", "untraced_files")
    AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    TRACED_FILES_FIELD_NUMBER: _ClassVar[int]
    UNTRACED_FILES_FIELD_NUMBER: _ClassVar[int]
    available: bool
    traced_files: int
    untraced_files: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, available: _Optional[bool] = ..., traced_files: _Optional[int] = ..., untraced_files: _Optional[_Iterable[str]] = ...) -> None: ...

class ReviewJobStatus(_message.Message):
    __slots__ = ("job_id", "status", "checks", "check_execution_ids", "summary", "started_at", "error")
    class ChecksEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    class CheckExecutionIdsEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    JOB_ID_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    CHECKS_FIELD_NUMBER: _ClassVar[int]
    CHECK_EXECUTION_IDS_FIELD_NUMBER: _ClassVar[int]
    SUMMARY_FIELD_NUMBER: _ClassVar[int]
    STARTED_AT_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    job_id: str
    status: str
    checks: _containers.ScalarMap[str, str]
    check_execution_ids: _containers.ScalarMap[str, str]
    summary: ReviewSummary
    started_at: str
    error: str
    def __init__(self, job_id: _Optional[str] = ..., status: _Optional[str] = ..., checks: _Optional[_Mapping[str, str]] = ..., check_execution_ids: _Optional[_Mapping[str, str]] = ..., summary: _Optional[_Union[ReviewSummary, _Mapping]] = ..., started_at: _Optional[str] = ..., error: _Optional[str] = ...) -> None: ...

class StartReviewRequest(_message.Message):
    __slots__ = ("repository_id", "scenario_name", "checks", "details", "thresholds")
    REPOSITORY_ID_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_NAME_FIELD_NUMBER: _ClassVar[int]
    CHECKS_FIELD_NUMBER: _ClassVar[int]
    DETAILS_FIELD_NUMBER: _ClassVar[int]
    THRESHOLDS_FIELD_NUMBER: _ClassVar[int]
    repository_id: int
    scenario_name: str
    checks: _containers.RepeatedScalarFieldContainer[str]
    details: int
    thresholds: ReadinessThresholds
    def __init__(self, repository_id: _Optional[int] = ..., scenario_name: _Optional[str] = ..., checks: _Optional[_Iterable[str]] = ..., details: _Optional[int] = ..., thresholds: _Optional[_Union[ReadinessThresholds, _Mapping]] = ...) -> None: ...

class ReadinessThresholds(_message.Message):
    __slots__ = ("code_quality_min_score", "test_min_pass_rate", "max_blocking_violations", "max_warnings", "require_screenshots", "require_tests")
    CODE_QUALITY_MIN_SCORE_FIELD_NUMBER: _ClassVar[int]
    TEST_MIN_PASS_RATE_FIELD_NUMBER: _ClassVar[int]
    MAX_BLOCKING_VIOLATIONS_FIELD_NUMBER: _ClassVar[int]
    MAX_WARNINGS_FIELD_NUMBER: _ClassVar[int]
    REQUIRE_SCREENSHOTS_FIELD_NUMBER: _ClassVar[int]
    REQUIRE_TESTS_FIELD_NUMBER: _ClassVar[int]
    code_quality_min_score: float
    test_min_pass_rate: float
    max_blocking_violations: int
    max_warnings: int
    require_screenshots: bool
    require_tests: bool
    def __init__(self, code_quality_min_score: _Optional[float] = ..., test_min_pass_rate: _Optional[float] = ..., max_blocking_violations: _Optional[int] = ..., max_warnings: _Optional[int] = ..., require_screenshots: _Optional[bool] = ..., require_tests: _Optional[bool] = ...) -> None: ...

class StartReviewResponse(_message.Message):
    __slots__ = ("job_id",)
    JOB_ID_FIELD_NUMBER: _ClassVar[int]
    job_id: str
    def __init__(self, job_id: _Optional[str] = ...) -> None: ...
