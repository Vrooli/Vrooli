from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from typing import ClassVar as _ClassVar, Optional as _Optional

DESCRIPTOR: _descriptor.FileDescriptor

class Workload(_message.Message):
    __slots__ = ("scenario", "offer_id", "browser_slots", "execution_seconds", "drain_seconds", "lease_seconds", "cpu_millis", "memory_mib", "compute_manager_review_path", "preflight_path", "image")
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    OFFER_ID_FIELD_NUMBER: _ClassVar[int]
    BROWSER_SLOTS_FIELD_NUMBER: _ClassVar[int]
    EXECUTION_SECONDS_FIELD_NUMBER: _ClassVar[int]
    DRAIN_SECONDS_FIELD_NUMBER: _ClassVar[int]
    LEASE_SECONDS_FIELD_NUMBER: _ClassVar[int]
    CPU_MILLIS_FIELD_NUMBER: _ClassVar[int]
    MEMORY_MIB_FIELD_NUMBER: _ClassVar[int]
    COMPUTE_MANAGER_REVIEW_PATH_FIELD_NUMBER: _ClassVar[int]
    PREFLIGHT_PATH_FIELD_NUMBER: _ClassVar[int]
    IMAGE_FIELD_NUMBER: _ClassVar[int]
    scenario: str
    offer_id: str
    browser_slots: int
    execution_seconds: int
    drain_seconds: int
    lease_seconds: int
    cpu_millis: int
    memory_mib: int
    compute_manager_review_path: str
    preflight_path: str
    image: str
    def __init__(self, scenario: _Optional[str] = ..., offer_id: _Optional[str] = ..., browser_slots: _Optional[int] = ..., execution_seconds: _Optional[int] = ..., drain_seconds: _Optional[int] = ..., lease_seconds: _Optional[int] = ..., cpu_millis: _Optional[int] = ..., memory_mib: _Optional[int] = ..., compute_manager_review_path: _Optional[str] = ..., preflight_path: _Optional[str] = ..., image: _Optional[str] = ...) -> None: ...
