from google.protobuf import struct_pb2 as _struct_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class CapabilitiesDescription(_message.Message):
    __slots__ = ("report",)
    REPORT_FIELD_NUMBER: _ClassVar[int]
    report: _struct_pb2.Struct
    def __init__(self, report: _Optional[_Union[_struct_pb2.Struct, _Mapping]] = ...) -> None: ...

class DeploymentReceipt(_message.Message):
    __slots__ = ("id", "storage_provider", "content_id", "content_uri", "state", "names", "compute_reference", "entry_path", "pending_content_id")
    ID_FIELD_NUMBER: _ClassVar[int]
    STORAGE_PROVIDER_FIELD_NUMBER: _ClassVar[int]
    CONTENT_ID_FIELD_NUMBER: _ClassVar[int]
    CONTENT_URI_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    NAMES_FIELD_NUMBER: _ClassVar[int]
    COMPUTE_REFERENCE_FIELD_NUMBER: _ClassVar[int]
    ENTRY_PATH_FIELD_NUMBER: _ClassVar[int]
    PENDING_CONTENT_ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    storage_provider: str
    content_id: str
    content_uri: str
    state: str
    names: _containers.RepeatedCompositeFieldContainer[NamedContent]
    compute_reference: str
    entry_path: str
    pending_content_id: str
    def __init__(self, id: _Optional[str] = ..., storage_provider: _Optional[str] = ..., content_id: _Optional[str] = ..., content_uri: _Optional[str] = ..., state: _Optional[str] = ..., names: _Optional[_Iterable[_Union[NamedContent, _Mapping]]] = ..., compute_reference: _Optional[str] = ..., entry_path: _Optional[str] = ..., pending_content_id: _Optional[str] = ...) -> None: ...

class NamedContent(_message.Message):
    __slots__ = ("provider", "name", "target")
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    TARGET_FIELD_NUMBER: _ClassVar[int]
    provider: str
    name: str
    target: str
    def __init__(self, provider: _Optional[str] = ..., name: _Optional[str] = ..., target: _Optional[str] = ...) -> None: ...

class DeployRequest(_message.Message):
    __slots__ = ("id", "name", "compute_reference", "storage_provider", "entry_path")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    COMPUTE_REFERENCE_FIELD_NUMBER: _ClassVar[int]
    STORAGE_PROVIDER_FIELD_NUMBER: _ClassVar[int]
    ENTRY_PATH_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    compute_reference: str
    storage_provider: str
    entry_path: str
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., compute_reference: _Optional[str] = ..., storage_provider: _Optional[str] = ..., entry_path: _Optional[str] = ...) -> None: ...

class DeployResponse(_message.Message):
    __slots__ = ("deployment",)
    DEPLOYMENT_FIELD_NUMBER: _ClassVar[int]
    deployment: DeploymentReceipt
    def __init__(self, deployment: _Optional[_Union[DeploymentReceipt, _Mapping]] = ...) -> None: ...

class UpdateRequest(_message.Message):
    __slots__ = ("id", "update_id", "expected_content_id", "entry_path", "artifact_car")
    ID_FIELD_NUMBER: _ClassVar[int]
    UPDATE_ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_CONTENT_ID_FIELD_NUMBER: _ClassVar[int]
    ENTRY_PATH_FIELD_NUMBER: _ClassVar[int]
    ARTIFACT_CAR_FIELD_NUMBER: _ClassVar[int]
    id: str
    update_id: str
    expected_content_id: str
    entry_path: str
    artifact_car: bytes
    def __init__(self, id: _Optional[str] = ..., update_id: _Optional[str] = ..., expected_content_id: _Optional[str] = ..., entry_path: _Optional[str] = ..., artifact_car: _Optional[bytes] = ...) -> None: ...

class UpdateResponse(_message.Message):
    __slots__ = ("deployment",)
    DEPLOYMENT_FIELD_NUMBER: _ClassVar[int]
    deployment: DeploymentReceipt
    def __init__(self, deployment: _Optional[_Union[DeploymentReceipt, _Mapping]] = ...) -> None: ...

class PortableNameAuthority(_message.Message):
    __slots__ = ("provider", "name", "target", "authority_bytes", "authority_sha256")
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    TARGET_FIELD_NUMBER: _ClassVar[int]
    AUTHORITY_BYTES_FIELD_NUMBER: _ClassVar[int]
    AUTHORITY_SHA256_FIELD_NUMBER: _ClassVar[int]
    provider: str
    name: str
    target: str
    authority_bytes: bytes
    authority_sha256: str
    def __init__(self, provider: _Optional[str] = ..., name: _Optional[str] = ..., target: _Optional[str] = ..., authority_bytes: _Optional[bytes] = ..., authority_sha256: _Optional[str] = ...) -> None: ...

class PortableDeployment(_message.Message):
    __slots__ = ("schema_version", "deployment", "artifact_car", "artifact_car_sha256", "name_authorities")
    SCHEMA_VERSION_FIELD_NUMBER: _ClassVar[int]
    DEPLOYMENT_FIELD_NUMBER: _ClassVar[int]
    ARTIFACT_CAR_FIELD_NUMBER: _ClassVar[int]
    ARTIFACT_CAR_SHA256_FIELD_NUMBER: _ClassVar[int]
    NAME_AUTHORITIES_FIELD_NUMBER: _ClassVar[int]
    schema_version: int
    deployment: DeploymentReceipt
    artifact_car: bytes
    artifact_car_sha256: str
    name_authorities: _containers.RepeatedCompositeFieldContainer[PortableNameAuthority]
    def __init__(self, schema_version: _Optional[int] = ..., deployment: _Optional[_Union[DeploymentReceipt, _Mapping]] = ..., artifact_car: _Optional[bytes] = ..., artifact_car_sha256: _Optional[str] = ..., name_authorities: _Optional[_Iterable[_Union[PortableNameAuthority, _Mapping]]] = ...) -> None: ...

class ExportRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class ExportResponse(_message.Message):
    __slots__ = ("portable",)
    PORTABLE_FIELD_NUMBER: _ClassVar[int]
    portable: PortableDeployment
    def __init__(self, portable: _Optional[_Union[PortableDeployment, _Mapping]] = ...) -> None: ...

class RestoreRequest(_message.Message):
    __slots__ = ("portable",)
    PORTABLE_FIELD_NUMBER: _ClassVar[int]
    portable: PortableDeployment
    def __init__(self, portable: _Optional[_Union[PortableDeployment, _Mapping]] = ...) -> None: ...

class RestoreResponse(_message.Message):
    __slots__ = ("deployment",)
    DEPLOYMENT_FIELD_NUMBER: _ClassVar[int]
    deployment: DeploymentReceipt
    def __init__(self, deployment: _Optional[_Union[DeploymentReceipt, _Mapping]] = ...) -> None: ...

class GetRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class GetResponse(_message.Message):
    __slots__ = ("deployment",)
    DEPLOYMENT_FIELD_NUMBER: _ClassVar[int]
    deployment: DeploymentReceipt
    def __init__(self, deployment: _Optional[_Union[DeploymentReceipt, _Mapping]] = ...) -> None: ...

class ResolveRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class ResolveResponse(_message.Message):
    __slots__ = ("deployment", "content")
    DEPLOYMENT_FIELD_NUMBER: _ClassVar[int]
    CONTENT_FIELD_NUMBER: _ClassVar[int]
    deployment: DeploymentReceipt
    content: bytes
    def __init__(self, deployment: _Optional[_Union[DeploymentReceipt, _Mapping]] = ..., content: _Optional[bytes] = ...) -> None: ...

class RenewRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class RenewResponse(_message.Message):
    __slots__ = ("deployment",)
    DEPLOYMENT_FIELD_NUMBER: _ClassVar[int]
    deployment: DeploymentReceipt
    def __init__(self, deployment: _Optional[_Union[DeploymentReceipt, _Mapping]] = ...) -> None: ...

class TeardownRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class TeardownResponse(_message.Message):
    __slots__ = ("deployment",)
    DEPLOYMENT_FIELD_NUMBER: _ClassVar[int]
    deployment: DeploymentReceipt
    def __init__(self, deployment: _Optional[_Union[DeploymentReceipt, _Mapping]] = ...) -> None: ...
