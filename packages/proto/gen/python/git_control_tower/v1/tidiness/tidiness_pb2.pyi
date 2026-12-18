from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class GetScoreRequest(_message.Message):
    __slots__ = ("repository_id", "scenario_name")
    REPOSITORY_ID_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_NAME_FIELD_NUMBER: _ClassVar[int]
    repository_id: str
    scenario_name: str
    def __init__(self, repository_id: _Optional[str] = ..., scenario_name: _Optional[str] = ...) -> None: ...

class Score(_message.Message):
    __slots__ = ("scenario", "score", "violations", "last_scan", "breakdown", "metrics")
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    SCORE_FIELD_NUMBER: _ClassVar[int]
    VIOLATIONS_FIELD_NUMBER: _ClassVar[int]
    LAST_SCAN_FIELD_NUMBER: _ClassVar[int]
    BREAKDOWN_FIELD_NUMBER: _ClassVar[int]
    METRICS_FIELD_NUMBER: _ClassVar[int]
    scenario: str
    score: float
    violations: int
    last_scan: str
    breakdown: Breakdown
    metrics: MetricsSummary
    def __init__(self, scenario: _Optional[str] = ..., score: _Optional[float] = ..., violations: _Optional[int] = ..., last_scan: _Optional[str] = ..., breakdown: _Optional[_Union[Breakdown, _Mapping]] = ..., metrics: _Optional[_Union[MetricsSummary, _Mapping]] = ...) -> None: ...

class Breakdown(_message.Message):
    __slots__ = ("lint_score", "type_safety_score", "complexity_score", "file_length_score", "test_coverage_score", "tech_debt_score", "comments_score", "duplication_score", "lint_issues", "type_issues", "long_files", "complex_functions", "tech_debt_markers", "duplication_issues", "type_safety_markers", "tested_files", "testable_files")
    LINT_SCORE_FIELD_NUMBER: _ClassVar[int]
    TYPE_SAFETY_SCORE_FIELD_NUMBER: _ClassVar[int]
    COMPLEXITY_SCORE_FIELD_NUMBER: _ClassVar[int]
    FILE_LENGTH_SCORE_FIELD_NUMBER: _ClassVar[int]
    TEST_COVERAGE_SCORE_FIELD_NUMBER: _ClassVar[int]
    TECH_DEBT_SCORE_FIELD_NUMBER: _ClassVar[int]
    COMMENTS_SCORE_FIELD_NUMBER: _ClassVar[int]
    DUPLICATION_SCORE_FIELD_NUMBER: _ClassVar[int]
    LINT_ISSUES_FIELD_NUMBER: _ClassVar[int]
    TYPE_ISSUES_FIELD_NUMBER: _ClassVar[int]
    LONG_FILES_FIELD_NUMBER: _ClassVar[int]
    COMPLEX_FUNCTIONS_FIELD_NUMBER: _ClassVar[int]
    TECH_DEBT_MARKERS_FIELD_NUMBER: _ClassVar[int]
    DUPLICATION_ISSUES_FIELD_NUMBER: _ClassVar[int]
    TYPE_SAFETY_MARKERS_FIELD_NUMBER: _ClassVar[int]
    TESTED_FILES_FIELD_NUMBER: _ClassVar[int]
    TESTABLE_FILES_FIELD_NUMBER: _ClassVar[int]
    lint_score: float
    type_safety_score: float
    complexity_score: float
    file_length_score: float
    test_coverage_score: float
    tech_debt_score: float
    comments_score: float
    duplication_score: float
    lint_issues: int
    type_issues: int
    long_files: int
    complex_functions: int
    tech_debt_markers: int
    duplication_issues: int
    type_safety_markers: int
    tested_files: int
    testable_files: int
    def __init__(self, lint_score: _Optional[float] = ..., type_safety_score: _Optional[float] = ..., complexity_score: _Optional[float] = ..., file_length_score: _Optional[float] = ..., test_coverage_score: _Optional[float] = ..., tech_debt_score: _Optional[float] = ..., comments_score: _Optional[float] = ..., duplication_score: _Optional[float] = ..., lint_issues: _Optional[int] = ..., type_issues: _Optional[int] = ..., long_files: _Optional[int] = ..., complex_functions: _Optional[int] = ..., tech_debt_markers: _Optional[int] = ..., duplication_issues: _Optional[int] = ..., type_safety_markers: _Optional[int] = ..., tested_files: _Optional[int] = ..., testable_files: _Optional[int] = ...) -> None: ...

class MetricsSummary(_message.Message):
    __slots__ = ("total_files", "total_lines", "total_code_lines", "kloc", "avg_file_length", "max_complexity", "avg_complexity", "duplication_pct", "test_coverage_pct")
    TOTAL_FILES_FIELD_NUMBER: _ClassVar[int]
    TOTAL_LINES_FIELD_NUMBER: _ClassVar[int]
    TOTAL_CODE_LINES_FIELD_NUMBER: _ClassVar[int]
    KLOC_FIELD_NUMBER: _ClassVar[int]
    AVG_FILE_LENGTH_FIELD_NUMBER: _ClassVar[int]
    MAX_COMPLEXITY_FIELD_NUMBER: _ClassVar[int]
    AVG_COMPLEXITY_FIELD_NUMBER: _ClassVar[int]
    DUPLICATION_PCT_FIELD_NUMBER: _ClassVar[int]
    TEST_COVERAGE_PCT_FIELD_NUMBER: _ClassVar[int]
    total_files: int
    total_lines: int
    total_code_lines: int
    kloc: float
    avg_file_length: float
    max_complexity: int
    avg_complexity: float
    duplication_pct: float
    test_coverage_pct: float
    def __init__(self, total_files: _Optional[int] = ..., total_lines: _Optional[int] = ..., total_code_lines: _Optional[int] = ..., kloc: _Optional[float] = ..., avg_file_length: _Optional[float] = ..., max_complexity: _Optional[int] = ..., avg_complexity: _Optional[float] = ..., duplication_pct: _Optional[float] = ..., test_coverage_pct: _Optional[float] = ...) -> None: ...

class ListIssuesRequest(_message.Message):
    __slots__ = ("repository_id", "scenario_name", "file", "category", "severity", "limit")
    REPOSITORY_ID_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_NAME_FIELD_NUMBER: _ClassVar[int]
    FILE_FIELD_NUMBER: _ClassVar[int]
    CATEGORY_FIELD_NUMBER: _ClassVar[int]
    SEVERITY_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    repository_id: str
    scenario_name: str
    file: str
    category: str
    severity: str
    limit: int
    def __init__(self, repository_id: _Optional[str] = ..., scenario_name: _Optional[str] = ..., file: _Optional[str] = ..., category: _Optional[str] = ..., severity: _Optional[str] = ..., limit: _Optional[int] = ...) -> None: ...

class ListIssuesResponse(_message.Message):
    __slots__ = ("issues",)
    ISSUES_FIELD_NUMBER: _ClassVar[int]
    issues: _containers.RepeatedCompositeFieldContainer[Issue]
    def __init__(self, issues: _Optional[_Iterable[_Union[Issue, _Mapping]]] = ...) -> None: ...

class Issue(_message.Message):
    __slots__ = ("id", "scenario", "file_path", "category", "severity", "title", "description", "line_number", "column_number", "agent_notes", "remediation_steps", "status", "created_at")
    ID_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    FILE_PATH_FIELD_NUMBER: _ClassVar[int]
    CATEGORY_FIELD_NUMBER: _ClassVar[int]
    SEVERITY_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    LINE_NUMBER_FIELD_NUMBER: _ClassVar[int]
    COLUMN_NUMBER_FIELD_NUMBER: _ClassVar[int]
    AGENT_NOTES_FIELD_NUMBER: _ClassVar[int]
    REMEDIATION_STEPS_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    id: int
    scenario: str
    file_path: str
    category: str
    severity: str
    title: str
    description: str
    line_number: int
    column_number: int
    agent_notes: str
    remediation_steps: str
    status: str
    created_at: str
    def __init__(self, id: _Optional[int] = ..., scenario: _Optional[str] = ..., file_path: _Optional[str] = ..., category: _Optional[str] = ..., severity: _Optional[str] = ..., title: _Optional[str] = ..., description: _Optional[str] = ..., line_number: _Optional[int] = ..., column_number: _Optional[int] = ..., agent_notes: _Optional[str] = ..., remediation_steps: _Optional[str] = ..., status: _Optional[str] = ..., created_at: _Optional[str] = ...) -> None: ...

class GetStalenessRequest(_message.Message):
    __slots__ = ("repository_id", "scenario_name")
    REPOSITORY_ID_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_NAME_FIELD_NUMBER: _ClassVar[int]
    repository_id: str
    scenario_name: str
    def __init__(self, repository_id: _Optional[str] = ..., scenario_name: _Optional[str] = ...) -> None: ...

class Staleness(_message.Message):
    __slots__ = ("last_scan_at", "is_stale", "modified_files", "stale_reason", "rescan_command")
    LAST_SCAN_AT_FIELD_NUMBER: _ClassVar[int]
    IS_STALE_FIELD_NUMBER: _ClassVar[int]
    MODIFIED_FILES_FIELD_NUMBER: _ClassVar[int]
    STALE_REASON_FIELD_NUMBER: _ClassVar[int]
    RESCAN_COMMAND_FIELD_NUMBER: _ClassVar[int]
    last_scan_at: str
    is_stale: bool
    modified_files: int
    stale_reason: str
    rescan_command: str
    def __init__(self, last_scan_at: _Optional[str] = ..., is_stale: _Optional[bool] = ..., modified_files: _Optional[int] = ..., stale_reason: _Optional[str] = ..., rescan_command: _Optional[str] = ...) -> None: ...

class TriggerLightScanRequest(_message.Message):
    __slots__ = ("repository_id", "scenario_name", "timeout_sec", "incremental")
    REPOSITORY_ID_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_NAME_FIELD_NUMBER: _ClassVar[int]
    TIMEOUT_SEC_FIELD_NUMBER: _ClassVar[int]
    INCREMENTAL_FIELD_NUMBER: _ClassVar[int]
    repository_id: str
    scenario_name: str
    timeout_sec: int
    incremental: bool
    def __init__(self, repository_id: _Optional[str] = ..., scenario_name: _Optional[str] = ..., timeout_sec: _Optional[int] = ..., incremental: _Optional[bool] = ...) -> None: ...

class LightScanResult(_message.Message):
    __slots__ = ("scenario", "started_at", "completed_at", "duration_ms", "file_metrics", "long_files", "total_files", "total_lines", "lint_issues", "type_issues", "long_files_count")
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    STARTED_AT_FIELD_NUMBER: _ClassVar[int]
    COMPLETED_AT_FIELD_NUMBER: _ClassVar[int]
    DURATION_MS_FIELD_NUMBER: _ClassVar[int]
    FILE_METRICS_FIELD_NUMBER: _ClassVar[int]
    LONG_FILES_FIELD_NUMBER: _ClassVar[int]
    TOTAL_FILES_FIELD_NUMBER: _ClassVar[int]
    TOTAL_LINES_FIELD_NUMBER: _ClassVar[int]
    LINT_ISSUES_FIELD_NUMBER: _ClassVar[int]
    TYPE_ISSUES_FIELD_NUMBER: _ClassVar[int]
    LONG_FILES_COUNT_FIELD_NUMBER: _ClassVar[int]
    scenario: str
    started_at: str
    completed_at: str
    duration_ms: int
    file_metrics: _containers.RepeatedCompositeFieldContainer[FileMetric]
    long_files: _containers.RepeatedCompositeFieldContainer[LongFile]
    total_files: int
    total_lines: int
    lint_issues: int
    type_issues: int
    long_files_count: int
    def __init__(self, scenario: _Optional[str] = ..., started_at: _Optional[str] = ..., completed_at: _Optional[str] = ..., duration_ms: _Optional[int] = ..., file_metrics: _Optional[_Iterable[_Union[FileMetric, _Mapping]]] = ..., long_files: _Optional[_Iterable[_Union[LongFile, _Mapping]]] = ..., total_files: _Optional[int] = ..., total_lines: _Optional[int] = ..., lint_issues: _Optional[int] = ..., type_issues: _Optional[int] = ..., long_files_count: _Optional[int] = ...) -> None: ...

class FileMetric(_message.Message):
    __slots__ = ("path", "lines", "extension")
    PATH_FIELD_NUMBER: _ClassVar[int]
    LINES_FIELD_NUMBER: _ClassVar[int]
    EXTENSION_FIELD_NUMBER: _ClassVar[int]
    path: str
    lines: int
    extension: str
    def __init__(self, path: _Optional[str] = ..., lines: _Optional[int] = ..., extension: _Optional[str] = ...) -> None: ...

class LongFile(_message.Message):
    __slots__ = ("path", "lines", "threshold")
    PATH_FIELD_NUMBER: _ClassVar[int]
    LINES_FIELD_NUMBER: _ClassVar[int]
    THRESHOLD_FIELD_NUMBER: _ClassVar[int]
    path: str
    lines: int
    threshold: int
    def __init__(self, path: _Optional[str] = ..., lines: _Optional[int] = ..., threshold: _Optional[int] = ...) -> None: ...

class GetScenarioDetailRequest(_message.Message):
    __slots__ = ("repository_id", "scenario_name")
    REPOSITORY_ID_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_NAME_FIELD_NUMBER: _ClassVar[int]
    repository_id: str
    scenario_name: str
    def __init__(self, repository_id: _Optional[str] = ..., scenario_name: _Optional[str] = ...) -> None: ...

class ScenarioDetail(_message.Message):
    __slots__ = ("scenario", "light_issues", "ai_issues", "long_files", "files")
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    LIGHT_ISSUES_FIELD_NUMBER: _ClassVar[int]
    AI_ISSUES_FIELD_NUMBER: _ClassVar[int]
    LONG_FILES_FIELD_NUMBER: _ClassVar[int]
    FILES_FIELD_NUMBER: _ClassVar[int]
    scenario: str
    light_issues: int
    ai_issues: int
    long_files: int
    files: _containers.RepeatedCompositeFieldContainer[ScenarioFileInfo]
    def __init__(self, scenario: _Optional[str] = ..., light_issues: _Optional[int] = ..., ai_issues: _Optional[int] = ..., long_files: _Optional[int] = ..., files: _Optional[_Iterable[_Union[ScenarioFileInfo, _Mapping]]] = ...) -> None: ...

class ScenarioFileInfo(_message.Message):
    __slots__ = ("path", "lines", "total_issues", "visit_count")
    PATH_FIELD_NUMBER: _ClassVar[int]
    LINES_FIELD_NUMBER: _ClassVar[int]
    TOTAL_ISSUES_FIELD_NUMBER: _ClassVar[int]
    VISIT_COUNT_FIELD_NUMBER: _ClassVar[int]
    path: str
    lines: int
    total_issues: int
    visit_count: int
    def __init__(self, path: _Optional[str] = ..., lines: _Optional[int] = ..., total_issues: _Optional[int] = ..., visit_count: _Optional[int] = ...) -> None: ...
