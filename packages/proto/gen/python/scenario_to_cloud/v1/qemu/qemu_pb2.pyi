import datetime

from scenario_to_cloud.v1.identity import identity_pb2 as _identity_pb2
from google.protobuf import timestamp_pb2 as _timestamp_pb2
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class AcquireRequest(_message.Message):
    __slots__ = ("idempotency_key", "region", "size", "image", "lifetime_seconds", "memory", "cpus", "ssh_user", "ssh_port", "profile")
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    REGION_FIELD_NUMBER: _ClassVar[int]
    SIZE_FIELD_NUMBER: _ClassVar[int]
    IMAGE_FIELD_NUMBER: _ClassVar[int]
    LIFETIME_SECONDS_FIELD_NUMBER: _ClassVar[int]
    MEMORY_FIELD_NUMBER: _ClassVar[int]
    CPUS_FIELD_NUMBER: _ClassVar[int]
    SSH_USER_FIELD_NUMBER: _ClassVar[int]
    SSH_PORT_FIELD_NUMBER: _ClassVar[int]
    PROFILE_FIELD_NUMBER: _ClassVar[int]
    idempotency_key: str
    region: str
    size: str
    image: str
    lifetime_seconds: int
    memory: str
    cpus: int
    ssh_user: str
    ssh_port: int
    profile: str
    def __init__(self, idempotency_key: _Optional[str] = ..., region: _Optional[str] = ..., size: _Optional[str] = ..., image: _Optional[str] = ..., lifetime_seconds: _Optional[int] = ..., memory: _Optional[str] = ..., cpus: _Optional[int] = ..., ssh_user: _Optional[str] = ..., ssh_port: _Optional[int] = ..., profile: _Optional[str] = ...) -> None: ...

class GetRequest(_message.Message):
    __slots__ = ("instance_id",)
    INSTANCE_ID_FIELD_NUMBER: _ClassVar[int]
    instance_id: str
    def __init__(self, instance_id: _Optional[str] = ...) -> None: ...

class ReleaseRequest(_message.Message):
    __slots__ = ("instance_id",)
    INSTANCE_ID_FIELD_NUMBER: _ClassVar[int]
    instance_id: str
    def __init__(self, instance_id: _Optional[str] = ...) -> None: ...

class ReleaseResponse(_message.Message):
    __slots__ = ("instance_id", "status")
    INSTANCE_ID_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    instance_id: str
    status: str
    def __init__(self, instance_id: _Optional[str] = ..., status: _Optional[str] = ...) -> None: ...

class InstanceReference(_message.Message):
    __slots__ = ("manager_instance_id", "provider", "region", "size", "image", "target", "expires_at")
    MANAGER_INSTANCE_ID_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    REGION_FIELD_NUMBER: _ClassVar[int]
    SIZE_FIELD_NUMBER: _ClassVar[int]
    IMAGE_FIELD_NUMBER: _ClassVar[int]
    TARGET_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    manager_instance_id: str
    provider: str
    region: str
    size: str
    image: str
    target: _identity_pb2.TargetRef
    expires_at: _timestamp_pb2.Timestamp
    def __init__(self, manager_instance_id: _Optional[str] = ..., provider: _Optional[str] = ..., region: _Optional[str] = ..., size: _Optional[str] = ..., image: _Optional[str] = ..., target: _Optional[_Union[_identity_pb2.TargetRef, _Mapping]] = ..., expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...
