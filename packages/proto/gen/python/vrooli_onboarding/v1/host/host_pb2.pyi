from buf.validate import validate_pb2 as _validate_pb2
from google.protobuf import struct_pb2 as _struct_pb2
from vrooli_onboarding.v1.library import library_pb2 as _library_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class SafeguardDisposition(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    SAFEGUARD_DISPOSITION_UNSPECIFIED: _ClassVar[SafeguardDisposition]
    SAFEGUARD_DISPOSITION_READY: _ClassVar[SafeguardDisposition]
    SAFEGUARD_DISPOSITION_MISSING: _ClassVar[SafeguardDisposition]
    SAFEGUARD_DISPOSITION_PERMISSION_DENIED: _ClassVar[SafeguardDisposition]
    SAFEGUARD_DISPOSITION_CONTENT_MISMATCH: _ClassVar[SafeguardDisposition]
    SAFEGUARD_DISPOSITION_DEFERRED: _ClassVar[SafeguardDisposition]
    SAFEGUARD_DISPOSITION_UNSUPPORTED: _ClassVar[SafeguardDisposition]
    SAFEGUARD_DISPOSITION_NOT_APPLICABLE: _ClassVar[SafeguardDisposition]
SAFEGUARD_DISPOSITION_UNSPECIFIED: SafeguardDisposition
SAFEGUARD_DISPOSITION_READY: SafeguardDisposition
SAFEGUARD_DISPOSITION_MISSING: SafeguardDisposition
SAFEGUARD_DISPOSITION_PERMISSION_DENIED: SafeguardDisposition
SAFEGUARD_DISPOSITION_CONTENT_MISMATCH: SafeguardDisposition
SAFEGUARD_DISPOSITION_DEFERRED: SafeguardDisposition
SAFEGUARD_DISPOSITION_UNSUPPORTED: SafeguardDisposition
SAFEGUARD_DISPOSITION_NOT_APPLICABLE: SafeguardDisposition

class ListHostRequirementsRequest(_message.Message):
    __slots__ = ("target",)
    TARGET_FIELD_NUMBER: _ClassVar[int]
    target: str
    def __init__(self, target: _Optional[str] = ...) -> None: ...

class HostRequirement(_message.Message):
    __slots__ = ("name", "required", "reason", "notes", "description", "risk", "privilege", "bundling", "platforms", "commands", "config_schema", "config", "status", "disposition", "detail", "remediation", "plain_name", "plain_line")
    NAME_FIELD_NUMBER: _ClassVar[int]
    REQUIRED_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    NOTES_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    RISK_FIELD_NUMBER: _ClassVar[int]
    PRIVILEGE_FIELD_NUMBER: _ClassVar[int]
    BUNDLING_FIELD_NUMBER: _ClassVar[int]
    PLATFORMS_FIELD_NUMBER: _ClassVar[int]
    COMMANDS_FIELD_NUMBER: _ClassVar[int]
    CONFIG_SCHEMA_FIELD_NUMBER: _ClassVar[int]
    CONFIG_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    DISPOSITION_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    REMEDIATION_FIELD_NUMBER: _ClassVar[int]
    PLAIN_NAME_FIELD_NUMBER: _ClassVar[int]
    PLAIN_LINE_FIELD_NUMBER: _ClassVar[int]
    name: str
    required: bool
    reason: str
    notes: str
    description: str
    risk: str
    privilege: str
    bundling: str
    platforms: _containers.RepeatedScalarFieldContainer[str]
    commands: _containers.RepeatedScalarFieldContainer[str]
    config_schema: _struct_pb2.Struct
    config: _struct_pb2.Struct
    status: str
    disposition: SafeguardDisposition
    detail: str
    remediation: str
    plain_name: str
    plain_line: str
    def __init__(self, name: _Optional[str] = ..., required: _Optional[bool] = ..., reason: _Optional[str] = ..., notes: _Optional[str] = ..., description: _Optional[str] = ..., risk: _Optional[str] = ..., privilege: _Optional[str] = ..., bundling: _Optional[str] = ..., platforms: _Optional[_Iterable[str]] = ..., commands: _Optional[_Iterable[str]] = ..., config_schema: _Optional[_Union[_struct_pb2.Struct, _Mapping]] = ..., config: _Optional[_Union[_struct_pb2.Struct, _Mapping]] = ..., status: _Optional[str] = ..., disposition: _Optional[_Union[SafeguardDisposition, str]] = ..., detail: _Optional[str] = ..., remediation: _Optional[str] = ..., plain_name: _Optional[str] = ..., plain_line: _Optional[str] = ...) -> None: ...

class ListHostRequirementsResponse(_message.Message):
    __slots__ = ("tools", "safeguards", "computer")
    TOOLS_FIELD_NUMBER: _ClassVar[int]
    SAFEGUARDS_FIELD_NUMBER: _ClassVar[int]
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    tools: _containers.RepeatedCompositeFieldContainer[HostRequirement]
    safeguards: _containers.RepeatedCompositeFieldContainer[HostRequirement]
    computer: _library_pb2.Computer
    def __init__(self, tools: _Optional[_Iterable[_Union[HostRequirement, _Mapping]]] = ..., safeguards: _Optional[_Iterable[_Union[HostRequirement, _Mapping]]] = ..., computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ...) -> None: ...

class PatchHostSafeguardConfigRequest(_message.Message):
    __slots__ = ("target", "safeguard_name", "config_key", "value")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    SAFEGUARD_NAME_FIELD_NUMBER: _ClassVar[int]
    CONFIG_KEY_FIELD_NUMBER: _ClassVar[int]
    VALUE_FIELD_NUMBER: _ClassVar[int]
    target: str
    safeguard_name: str
    config_key: str
    value: _struct_pb2.Value
    def __init__(self, target: _Optional[str] = ..., safeguard_name: _Optional[str] = ..., config_key: _Optional[str] = ..., value: _Optional[_Union[_struct_pb2.Value, _Mapping]] = ...) -> None: ...

class PatchHostSafeguardConfigResponse(_message.Message):
    __slots__ = ("status",)
    STATUS_FIELD_NUMBER: _ClassVar[int]
    status: str
    def __init__(self, status: _Optional[str] = ...) -> None: ...

class SetNotificationRecipientRequest(_message.Message):
    __slots__ = ("target", "subject")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    SUBJECT_FIELD_NUMBER: _ClassVar[int]
    target: str
    subject: str
    def __init__(self, target: _Optional[str] = ..., subject: _Optional[str] = ...) -> None: ...

class SetNotificationRecipientResponse(_message.Message):
    __slots__ = ("status",)
    STATUS_FIELD_NUMBER: _ClassVar[int]
    status: str
    def __init__(self, status: _Optional[str] = ...) -> None: ...
