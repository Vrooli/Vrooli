from google.protobuf import struct_pb2 as _struct_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class GetCapabilitiesRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetCapabilitiesResponse(_message.Message):
    __slots__ = ("capabilities", "timestamp")
    CAPABILITIES_FIELD_NUMBER: _ClassVar[int]
    TIMESTAMP_FIELD_NUMBER: _ClassVar[int]
    capabilities: _containers.RepeatedCompositeFieldContainer[_struct_pb2.Struct]
    timestamp: str
    def __init__(self, capabilities: _Optional[_Iterable[_Union[_struct_pb2.Struct, _Mapping]]] = ..., timestamp: _Optional[str] = ...) -> None: ...

class GetCollaborationStatusRequest(_message.Message):
    __slots__ = ("kind", "instance_url", "installation_id", "account_id", "repository_id")
    KIND_FIELD_NUMBER: _ClassVar[int]
    INSTANCE_URL_FIELD_NUMBER: _ClassVar[int]
    INSTALLATION_ID_FIELD_NUMBER: _ClassVar[int]
    ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    REPOSITORY_ID_FIELD_NUMBER: _ClassVar[int]
    kind: str
    instance_url: str
    installation_id: str
    account_id: str
    repository_id: str
    def __init__(self, kind: _Optional[str] = ..., instance_url: _Optional[str] = ..., installation_id: _Optional[str] = ..., account_id: _Optional[str] = ..., repository_id: _Optional[str] = ...) -> None: ...

class GetCollaborationStatusResponse(_message.Message):
    __slots__ = ("status", "host", "capabilities", "reason")
    STATUS_FIELD_NUMBER: _ClassVar[int]
    HOST_FIELD_NUMBER: _ClassVar[int]
    CAPABILITIES_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    status: str
    host: CollaborationHostIdentity
    capabilities: _containers.RepeatedCompositeFieldContainer[CollaborationCapabilityStatus]
    reason: str
    def __init__(self, status: _Optional[str] = ..., host: _Optional[_Union[CollaborationHostIdentity, _Mapping]] = ..., capabilities: _Optional[_Iterable[_Union[CollaborationCapabilityStatus, _Mapping]]] = ..., reason: _Optional[str] = ...) -> None: ...

class CollaborationHostIdentity(_message.Message):
    __slots__ = ("kind", "instance_url", "installation_id", "account_id", "repository_id")
    KIND_FIELD_NUMBER: _ClassVar[int]
    INSTANCE_URL_FIELD_NUMBER: _ClassVar[int]
    INSTALLATION_ID_FIELD_NUMBER: _ClassVar[int]
    ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    REPOSITORY_ID_FIELD_NUMBER: _ClassVar[int]
    kind: str
    instance_url: str
    installation_id: str
    account_id: str
    repository_id: str
    def __init__(self, kind: _Optional[str] = ..., instance_url: _Optional[str] = ..., installation_id: _Optional[str] = ..., account_id: _Optional[str] = ..., repository_id: _Optional[str] = ...) -> None: ...

class CollaborationCapabilityStatus(_message.Message):
    __slots__ = ("capability", "standing", "scopes", "reason")
    CAPABILITY_FIELD_NUMBER: _ClassVar[int]
    STANDING_FIELD_NUMBER: _ClassVar[int]
    SCOPES_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    capability: str
    standing: str
    scopes: _containers.RepeatedScalarFieldContainer[str]
    reason: str
    def __init__(self, capability: _Optional[str] = ..., standing: _Optional[str] = ..., scopes: _Optional[_Iterable[str]] = ..., reason: _Optional[str] = ...) -> None: ...
