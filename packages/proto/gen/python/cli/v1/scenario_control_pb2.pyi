from cli.v1 import scenario_list_pb2 as _scenario_list_pb2
from cli.v1 import scenario_status_pb2 as _scenario_status_pb2
from cli.v1 import scenario_freshness_pb2 as _scenario_freshness_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class ListScenariosRequest(_message.Message):
    __slots__ = ("include_ports",)
    INCLUDE_PORTS_FIELD_NUMBER: _ClassVar[int]
    include_ports: bool
    def __init__(self, include_ports: _Optional[bool] = ...) -> None: ...

class GetScenarioStatusRequest(_message.Message):
    __slots__ = ("name",)
    NAME_FIELD_NUMBER: _ClassVar[int]
    name: str
    def __init__(self, name: _Optional[str] = ...) -> None: ...

class WaitScenarioRequest(_message.Message):
    __slots__ = ("name", "timeout_seconds", "operation_id")
    NAME_FIELD_NUMBER: _ClassVar[int]
    TIMEOUT_SECONDS_FIELD_NUMBER: _ClassVar[int]
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    name: str
    timeout_seconds: int
    operation_id: str
    def __init__(self, name: _Optional[str] = ..., timeout_seconds: _Optional[int] = ..., operation_id: _Optional[str] = ...) -> None: ...

class GetScenarioDeployReportRequest(_message.Message):
    __slots__ = ("name",)
    NAME_FIELD_NUMBER: _ClassVar[int]
    name: str
    def __init__(self, name: _Optional[str] = ...) -> None: ...

class ScenarioDeployReportResponse(_message.Message):
    __slots__ = ("success", "scenario", "changed", "source_role", "artifacts", "changed_paths", "build_key_names", "environment_switch_names", "truncated")
    SUCCESS_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    CHANGED_FIELD_NUMBER: _ClassVar[int]
    SOURCE_ROLE_FIELD_NUMBER: _ClassVar[int]
    ARTIFACTS_FIELD_NUMBER: _ClassVar[int]
    CHANGED_PATHS_FIELD_NUMBER: _ClassVar[int]
    BUILD_KEY_NAMES_FIELD_NUMBER: _ClassVar[int]
    ENVIRONMENT_SWITCH_NAMES_FIELD_NUMBER: _ClassVar[int]
    TRUNCATED_FIELD_NUMBER: _ClassVar[int]
    success: bool
    scenario: str
    changed: bool
    source_role: str
    artifacts: _containers.RepeatedCompositeFieldContainer[ScenarioDeployArtifactSummary]
    changed_paths: _containers.RepeatedScalarFieldContainer[str]
    build_key_names: _containers.RepeatedScalarFieldContainer[str]
    environment_switch_names: _containers.RepeatedScalarFieldContainer[str]
    truncated: bool
    def __init__(self, success: _Optional[bool] = ..., scenario: _Optional[str] = ..., changed: _Optional[bool] = ..., source_role: _Optional[str] = ..., artifacts: _Optional[_Iterable[_Union[ScenarioDeployArtifactSummary, _Mapping]]] = ..., changed_paths: _Optional[_Iterable[str]] = ..., build_key_names: _Optional[_Iterable[str]] = ..., environment_switch_names: _Optional[_Iterable[str]] = ..., truncated: _Optional[bool] = ...) -> None: ...

class ScenarioDeployArtifactSummary(_message.Message):
    __slots__ = ("component", "check_type", "baseline", "running")
    COMPONENT_FIELD_NUMBER: _ClassVar[int]
    CHECK_TYPE_FIELD_NUMBER: _ClassVar[int]
    BASELINE_FIELD_NUMBER: _ClassVar[int]
    RUNNING_FIELD_NUMBER: _ClassVar[int]
    component: str
    check_type: str
    baseline: str
    running: str
    def __init__(self, component: _Optional[str] = ..., check_type: _Optional[str] = ..., baseline: _Optional[str] = ..., running: _Optional[str] = ...) -> None: ...

class GetScenarioFreshnessRequest(_message.Message):
    __slots__ = ("name",)
    NAME_FIELD_NUMBER: _ClassVar[int]
    name: str
    def __init__(self, name: _Optional[str] = ...) -> None: ...

class GetScenarioLogsRequest(_message.Message):
    __slots__ = ("name", "tail_lines", "step", "runtime", "lifecycle", "previous")
    NAME_FIELD_NUMBER: _ClassVar[int]
    TAIL_LINES_FIELD_NUMBER: _ClassVar[int]
    STEP_FIELD_NUMBER: _ClassVar[int]
    RUNTIME_FIELD_NUMBER: _ClassVar[int]
    LIFECYCLE_FIELD_NUMBER: _ClassVar[int]
    PREVIOUS_FIELD_NUMBER: _ClassVar[int]
    name: str
    tail_lines: int
    step: str
    runtime: bool
    lifecycle: bool
    previous: bool
    def __init__(self, name: _Optional[str] = ..., tail_lines: _Optional[int] = ..., step: _Optional[str] = ..., runtime: _Optional[bool] = ..., lifecycle: _Optional[bool] = ..., previous: _Optional[bool] = ...) -> None: ...

class StartScenarioRequest(_message.Message):
    __slots__ = ("name", "timeout_seconds", "path", "best_effort", "clean_stale", "force", "accept_credential_loss", "demand_managed", "variant_dependencies")
    NAME_FIELD_NUMBER: _ClassVar[int]
    TIMEOUT_SECONDS_FIELD_NUMBER: _ClassVar[int]
    PATH_FIELD_NUMBER: _ClassVar[int]
    BEST_EFFORT_FIELD_NUMBER: _ClassVar[int]
    CLEAN_STALE_FIELD_NUMBER: _ClassVar[int]
    FORCE_FIELD_NUMBER: _ClassVar[int]
    ACCEPT_CREDENTIAL_LOSS_FIELD_NUMBER: _ClassVar[int]
    DEMAND_MANAGED_FIELD_NUMBER: _ClassVar[int]
    VARIANT_DEPENDENCIES_FIELD_NUMBER: _ClassVar[int]
    name: str
    timeout_seconds: int
    path: str
    best_effort: bool
    clean_stale: bool
    force: bool
    accept_credential_loss: bool
    demand_managed: bool
    variant_dependencies: str
    def __init__(self, name: _Optional[str] = ..., timeout_seconds: _Optional[int] = ..., path: _Optional[str] = ..., best_effort: _Optional[bool] = ..., clean_stale: _Optional[bool] = ..., force: _Optional[bool] = ..., accept_credential_loss: _Optional[bool] = ..., demand_managed: _Optional[bool] = ..., variant_dependencies: _Optional[str] = ...) -> None: ...

class StopScenarioRequest(_message.Message):
    __slots__ = ("name",)
    NAME_FIELD_NUMBER: _ClassVar[int]
    name: str
    def __init__(self, name: _Optional[str] = ...) -> None: ...

class RestartScenarioRequest(_message.Message):
    __slots__ = ("name", "timeout_seconds", "path", "best_effort", "clean_stale", "force", "accept_credential_loss", "demand_managed", "force_lifecycle", "lifecycle_override_reason", "variant_dependencies")
    NAME_FIELD_NUMBER: _ClassVar[int]
    TIMEOUT_SECONDS_FIELD_NUMBER: _ClassVar[int]
    PATH_FIELD_NUMBER: _ClassVar[int]
    BEST_EFFORT_FIELD_NUMBER: _ClassVar[int]
    CLEAN_STALE_FIELD_NUMBER: _ClassVar[int]
    FORCE_FIELD_NUMBER: _ClassVar[int]
    ACCEPT_CREDENTIAL_LOSS_FIELD_NUMBER: _ClassVar[int]
    DEMAND_MANAGED_FIELD_NUMBER: _ClassVar[int]
    FORCE_LIFECYCLE_FIELD_NUMBER: _ClassVar[int]
    LIFECYCLE_OVERRIDE_REASON_FIELD_NUMBER: _ClassVar[int]
    VARIANT_DEPENDENCIES_FIELD_NUMBER: _ClassVar[int]
    name: str
    timeout_seconds: int
    path: str
    best_effort: bool
    clean_stale: bool
    force: bool
    accept_credential_loss: bool
    demand_managed: bool
    force_lifecycle: bool
    lifecycle_override_reason: str
    variant_dependencies: str
    def __init__(self, name: _Optional[str] = ..., timeout_seconds: _Optional[int] = ..., path: _Optional[str] = ..., best_effort: _Optional[bool] = ..., clean_stale: _Optional[bool] = ..., force: _Optional[bool] = ..., accept_credential_loss: _Optional[bool] = ..., demand_managed: _Optional[bool] = ..., force_lifecycle: _Optional[bool] = ..., lifecycle_override_reason: _Optional[str] = ..., variant_dependencies: _Optional[str] = ...) -> None: ...

class SetupScenarioRequest(_message.Message):
    __slots__ = ("name", "path")
    NAME_FIELD_NUMBER: _ClassVar[int]
    PATH_FIELD_NUMBER: _ClassVar[int]
    name: str
    path: str
    def __init__(self, name: _Optional[str] = ..., path: _Optional[str] = ...) -> None: ...
