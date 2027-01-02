from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class ListScenariosRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListScenariosResponse(_message.Message):
    __slots__ = ("scenarios",)
    SCENARIOS_FIELD_NUMBER: _ClassVar[int]
    scenarios: _containers.RepeatedCompositeFieldContainer[ScenarioInfo]
    def __init__(self, scenarios: _Optional[_Iterable[_Union[ScenarioInfo, _Mapping]]] = ...) -> None: ...

class ScenarioInfo(_message.Message):
    __slots__ = ("name", "display_name", "description", "status", "health_status", "tags", "runtime")
    NAME_FIELD_NUMBER: _ClassVar[int]
    DISPLAY_NAME_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    HEALTH_STATUS_FIELD_NUMBER: _ClassVar[int]
    TAGS_FIELD_NUMBER: _ClassVar[int]
    RUNTIME_FIELD_NUMBER: _ClassVar[int]
    name: str
    display_name: str
    description: str
    status: str
    health_status: str
    tags: _containers.RepeatedScalarFieldContainer[str]
    runtime: str
    def __init__(self, name: _Optional[str] = ..., display_name: _Optional[str] = ..., description: _Optional[str] = ..., status: _Optional[str] = ..., health_status: _Optional[str] = ..., tags: _Optional[_Iterable[str]] = ..., runtime: _Optional[str] = ...) -> None: ...

class GetScenarioEnvelopeRequest(_message.Message):
    __slots__ = ("slug",)
    SLUG_FIELD_NUMBER: _ClassVar[int]
    slug: str
    def __init__(self, slug: _Optional[str] = ...) -> None: ...

class ScenarioEnvelope(_message.Message):
    __slots__ = ("name", "display_name", "description", "path", "tags", "dependencies", "lifecycle")
    NAME_FIELD_NUMBER: _ClassVar[int]
    DISPLAY_NAME_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    PATH_FIELD_NUMBER: _ClassVar[int]
    TAGS_FIELD_NUMBER: _ClassVar[int]
    DEPENDENCIES_FIELD_NUMBER: _ClassVar[int]
    LIFECYCLE_FIELD_NUMBER: _ClassVar[int]
    name: str
    display_name: str
    description: str
    path: str
    tags: _containers.RepeatedScalarFieldContainer[str]
    dependencies: ScenarioEnvelopeDependencies
    lifecycle: ScenarioEnvelopeLifecycle
    def __init__(self, name: _Optional[str] = ..., display_name: _Optional[str] = ..., description: _Optional[str] = ..., path: _Optional[str] = ..., tags: _Optional[_Iterable[str]] = ..., dependencies: _Optional[_Union[ScenarioEnvelopeDependencies, _Mapping]] = ..., lifecycle: _Optional[_Union[ScenarioEnvelopeLifecycle, _Mapping]] = ...) -> None: ...

class ScenarioEnvelopeDependencies(_message.Message):
    __slots__ = ("scenarios", "resources")
    class ScenariosEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    class ResourcesEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    SCENARIOS_FIELD_NUMBER: _ClassVar[int]
    RESOURCES_FIELD_NUMBER: _ClassVar[int]
    scenarios: _containers.ScalarMap[str, str]
    resources: _containers.ScalarMap[str, str]
    def __init__(self, scenarios: _Optional[_Mapping[str, str]] = ..., resources: _Optional[_Mapping[str, str]] = ...) -> None: ...

class ScenarioEnvelopeLifecycle(_message.Message):
    __slots__ = ("test_command", "build_command")
    TEST_COMMAND_FIELD_NUMBER: _ClassVar[int]
    BUILD_COMMAND_FIELD_NUMBER: _ClassVar[int]
    test_command: str
    build_command: str
    def __init__(self, test_command: _Optional[str] = ..., build_command: _Optional[str] = ...) -> None: ...

class GetScenarioIsolationRequest(_message.Message):
    __slots__ = ("slug",)
    SLUG_FIELD_NUMBER: _ClassVar[int]
    slug: str
    def __init__(self, slug: _Optional[str] = ...) -> None: ...

class ScenarioIsolation(_message.Message):
    __slots__ = ("status", "reasons", "violations")
    STATUS_FIELD_NUMBER: _ClassVar[int]
    REASONS_FIELD_NUMBER: _ClassVar[int]
    VIOLATIONS_FIELD_NUMBER: _ClassVar[int]
    status: str
    reasons: _containers.RepeatedScalarFieldContainer[str]
    violations: _containers.RepeatedCompositeFieldContainer[ScenarioIsolationViolation]
    def __init__(self, status: _Optional[str] = ..., reasons: _Optional[_Iterable[str]] = ..., violations: _Optional[_Iterable[_Union[ScenarioIsolationViolation, _Mapping]]] = ...) -> None: ...

class ScenarioIsolationViolation(_message.Message):
    __slots__ = ("rule_id", "severity", "file", "line", "excerpt")
    RULE_ID_FIELD_NUMBER: _ClassVar[int]
    SEVERITY_FIELD_NUMBER: _ClassVar[int]
    FILE_FIELD_NUMBER: _ClassVar[int]
    LINE_FIELD_NUMBER: _ClassVar[int]
    EXCERPT_FIELD_NUMBER: _ClassVar[int]
    rule_id: str
    severity: str
    file: str
    line: int
    excerpt: str
    def __init__(self, rule_id: _Optional[str] = ..., severity: _Optional[str] = ..., file: _Optional[str] = ..., line: _Optional[int] = ..., excerpt: _Optional[str] = ...) -> None: ...
