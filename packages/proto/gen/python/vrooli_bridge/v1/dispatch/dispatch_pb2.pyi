import datetime

from google.protobuf import timestamp_pb2 as _timestamp_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class HoldDeviceLeaseRequest(_message.Message):
    __slots__ = ("device_id", "lease_token", "actor", "ttl_seconds")
    DEVICE_ID_FIELD_NUMBER: _ClassVar[int]
    LEASE_TOKEN_FIELD_NUMBER: _ClassVar[int]
    ACTOR_FIELD_NUMBER: _ClassVar[int]
    TTL_SECONDS_FIELD_NUMBER: _ClassVar[int]
    device_id: str
    lease_token: str
    actor: str
    ttl_seconds: int
    def __init__(self, device_id: _Optional[str] = ..., lease_token: _Optional[str] = ..., actor: _Optional[str] = ..., ttl_seconds: _Optional[int] = ...) -> None: ...

class ReleaseDeviceLeaseRequest(_message.Message):
    __slots__ = ("device_id", "lease_token")
    DEVICE_ID_FIELD_NUMBER: _ClassVar[int]
    LEASE_TOKEN_FIELD_NUMBER: _ClassVar[int]
    device_id: str
    lease_token: str
    def __init__(self, device_id: _Optional[str] = ..., lease_token: _Optional[str] = ...) -> None: ...

class GetDeviceLeaseRequest(_message.Message):
    __slots__ = ("device_id", "lease_token")
    DEVICE_ID_FIELD_NUMBER: _ClassVar[int]
    LEASE_TOKEN_FIELD_NUMBER: _ClassVar[int]
    device_id: str
    lease_token: str
    def __init__(self, device_id: _Optional[str] = ..., lease_token: _Optional[str] = ...) -> None: ...

class DeviceLeaseResponse(_message.Message):
    __slots__ = ("device_id", "held", "expires_at")
    DEVICE_ID_FIELD_NUMBER: _ClassVar[int]
    HELD_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    device_id: str
    held: bool
    expires_at: _timestamp_pb2.Timestamp
    def __init__(self, device_id: _Optional[str] = ..., held: _Optional[bool] = ..., expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class DispatchJobRequest(_message.Message):
    __slots__ = ("node_id", "scenario", "verb", "args", "timeout_seconds", "device_id", "lease_token", "credential_injections", "request_id", "deployment_tier")
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    VERB_FIELD_NUMBER: _ClassVar[int]
    ARGS_FIELD_NUMBER: _ClassVar[int]
    TIMEOUT_SECONDS_FIELD_NUMBER: _ClassVar[int]
    DEVICE_ID_FIELD_NUMBER: _ClassVar[int]
    LEASE_TOKEN_FIELD_NUMBER: _ClassVar[int]
    CREDENTIAL_INJECTIONS_FIELD_NUMBER: _ClassVar[int]
    REQUEST_ID_FIELD_NUMBER: _ClassVar[int]
    DEPLOYMENT_TIER_FIELD_NUMBER: _ClassVar[int]
    node_id: str
    scenario: str
    verb: str
    args: _containers.RepeatedScalarFieldContainer[str]
    timeout_seconds: int
    device_id: str
    lease_token: str
    credential_injections: _containers.RepeatedCompositeFieldContainer[CredentialInjection]
    request_id: str
    deployment_tier: str
    def __init__(self, node_id: _Optional[str] = ..., scenario: _Optional[str] = ..., verb: _Optional[str] = ..., args: _Optional[_Iterable[str]] = ..., timeout_seconds: _Optional[int] = ..., device_id: _Optional[str] = ..., lease_token: _Optional[str] = ..., credential_injections: _Optional[_Iterable[_Union[CredentialInjection, _Mapping]]] = ..., request_id: _Optional[str] = ..., deployment_tier: _Optional[str] = ...) -> None: ...

class CredentialInjection(_message.Message):
    __slots__ = ("logical_id", "field", "env_name")
    LOGICAL_ID_FIELD_NUMBER: _ClassVar[int]
    FIELD_FIELD_NUMBER: _ClassVar[int]
    ENV_NAME_FIELD_NUMBER: _ClassVar[int]
    logical_id: str
    field: str
    env_name: str
    def __init__(self, logical_id: _Optional[str] = ..., field: _Optional[str] = ..., env_name: _Optional[str] = ...) -> None: ...

class DispatchJobResponse(_message.Message):
    __slots__ = ("run_id", "dry_run", "node_id", "scenario", "verb", "args", "queued", "replayed")
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    DRY_RUN_FIELD_NUMBER: _ClassVar[int]
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    VERB_FIELD_NUMBER: _ClassVar[int]
    ARGS_FIELD_NUMBER: _ClassVar[int]
    QUEUED_FIELD_NUMBER: _ClassVar[int]
    REPLAYED_FIELD_NUMBER: _ClassVar[int]
    run_id: str
    dry_run: bool
    node_id: str
    scenario: str
    verb: str
    args: _containers.RepeatedScalarFieldContainer[str]
    queued: bool
    replayed: bool
    def __init__(self, run_id: _Optional[str] = ..., dry_run: _Optional[bool] = ..., node_id: _Optional[str] = ..., scenario: _Optional[str] = ..., verb: _Optional[str] = ..., args: _Optional[_Iterable[str]] = ..., queued: _Optional[bool] = ..., replayed: _Optional[bool] = ...) -> None: ...
