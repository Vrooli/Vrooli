from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class GetPolicyRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class Permission(_message.Message):
    __slots__ = ("id", "title", "description", "actor", "resource", "action", "enabled", "operator_approval_required", "disabled_until", "rationale", "level", "effective_enabled")
    ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    ACTOR_FIELD_NUMBER: _ClassVar[int]
    RESOURCE_FIELD_NUMBER: _ClassVar[int]
    ACTION_FIELD_NUMBER: _ClassVar[int]
    ENABLED_FIELD_NUMBER: _ClassVar[int]
    OPERATOR_APPROVAL_REQUIRED_FIELD_NUMBER: _ClassVar[int]
    DISABLED_UNTIL_FIELD_NUMBER: _ClassVar[int]
    RATIONALE_FIELD_NUMBER: _ClassVar[int]
    LEVEL_FIELD_NUMBER: _ClassVar[int]
    EFFECTIVE_ENABLED_FIELD_NUMBER: _ClassVar[int]
    id: str
    title: str
    description: str
    actor: str
    resource: str
    action: str
    enabled: bool
    operator_approval_required: bool
    disabled_until: str
    rationale: str
    level: str
    effective_enabled: bool
    def __init__(self, id: _Optional[str] = ..., title: _Optional[str] = ..., description: _Optional[str] = ..., actor: _Optional[str] = ..., resource: _Optional[str] = ..., action: _Optional[str] = ..., enabled: _Optional[bool] = ..., operator_approval_required: _Optional[bool] = ..., disabled_until: _Optional[str] = ..., rationale: _Optional[str] = ..., level: _Optional[str] = ..., effective_enabled: _Optional[bool] = ...) -> None: ...

class PermissionPolicy(_message.Message):
    __slots__ = ("revision", "updated_at", "updated_by", "permissions", "catalog_digest", "status", "diagnostic", "history", "protections_suspended_until", "protections_suspended_by", "protections_suspended_reason", "max_suspension_seconds")
    REVISION_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    UPDATED_BY_FIELD_NUMBER: _ClassVar[int]
    PERMISSIONS_FIELD_NUMBER: _ClassVar[int]
    CATALOG_DIGEST_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    DIAGNOSTIC_FIELD_NUMBER: _ClassVar[int]
    HISTORY_FIELD_NUMBER: _ClassVar[int]
    PROTECTIONS_SUSPENDED_UNTIL_FIELD_NUMBER: _ClassVar[int]
    PROTECTIONS_SUSPENDED_BY_FIELD_NUMBER: _ClassVar[int]
    PROTECTIONS_SUSPENDED_REASON_FIELD_NUMBER: _ClassVar[int]
    MAX_SUSPENSION_SECONDS_FIELD_NUMBER: _ClassVar[int]
    revision: int
    updated_at: str
    updated_by: str
    permissions: _containers.RepeatedCompositeFieldContainer[Permission]
    catalog_digest: str
    status: str
    diagnostic: str
    history: _containers.RepeatedCompositeFieldContainer[PermissionChange]
    protections_suspended_until: str
    protections_suspended_by: str
    protections_suspended_reason: str
    max_suspension_seconds: int
    def __init__(self, revision: _Optional[int] = ..., updated_at: _Optional[str] = ..., updated_by: _Optional[str] = ..., permissions: _Optional[_Iterable[_Union[Permission, _Mapping]]] = ..., catalog_digest: _Optional[str] = ..., status: _Optional[str] = ..., diagnostic: _Optional[str] = ..., history: _Optional[_Iterable[_Union[PermissionChange, _Mapping]]] = ..., protections_suspended_until: _Optional[str] = ..., protections_suspended_by: _Optional[str] = ..., protections_suspended_reason: _Optional[str] = ..., max_suspension_seconds: _Optional[int] = ...) -> None: ...

class PermissionChange(_message.Message):
    __slots__ = ("revision", "changed_at", "changed_by", "approval_ask_id", "summary")
    REVISION_FIELD_NUMBER: _ClassVar[int]
    CHANGED_AT_FIELD_NUMBER: _ClassVar[int]
    CHANGED_BY_FIELD_NUMBER: _ClassVar[int]
    APPROVAL_ASK_ID_FIELD_NUMBER: _ClassVar[int]
    SUMMARY_FIELD_NUMBER: _ClassVar[int]
    revision: int
    changed_at: str
    changed_by: str
    approval_ask_id: str
    summary: str
    def __init__(self, revision: _Optional[int] = ..., changed_at: _Optional[str] = ..., changed_by: _Optional[str] = ..., approval_ask_id: _Optional[str] = ..., summary: _Optional[str] = ...) -> None: ...

class GetPolicyResponse(_message.Message):
    __slots__ = ("policy",)
    POLICY_FIELD_NUMBER: _ClassVar[int]
    policy: PermissionPolicy
    def __init__(self, policy: _Optional[_Union[PermissionPolicy, _Mapping]] = ...) -> None: ...

class PermissionGrant(_message.Message):
    __slots__ = ("permission_id", "enabled")
    PERMISSION_ID_FIELD_NUMBER: _ClassVar[int]
    ENABLED_FIELD_NUMBER: _ClassVar[int]
    permission_id: str
    enabled: bool
    def __init__(self, permission_id: _Optional[str] = ..., enabled: _Optional[bool] = ...) -> None: ...

class UpdatePolicyRequest(_message.Message):
    __slots__ = ("expected_revision", "changes")
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    CHANGES_FIELD_NUMBER: _ClassVar[int]
    expected_revision: int
    changes: _containers.RepeatedCompositeFieldContainer[PermissionGrant]
    def __init__(self, expected_revision: _Optional[int] = ..., changes: _Optional[_Iterable[_Union[PermissionGrant, _Mapping]]] = ...) -> None: ...

class UpdatePolicyResponse(_message.Message):
    __slots__ = ("policy",)
    POLICY_FIELD_NUMBER: _ClassVar[int]
    policy: PermissionPolicy
    def __init__(self, policy: _Optional[_Union[PermissionPolicy, _Mapping]] = ...) -> None: ...

class RequestPermissionChangeRequest(_message.Message):
    __slots__ = ("expected_revision", "changes", "reason", "request_id", "suspended_for_seconds")
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    CHANGES_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    REQUEST_ID_FIELD_NUMBER: _ClassVar[int]
    SUSPENDED_FOR_SECONDS_FIELD_NUMBER: _ClassVar[int]
    expected_revision: int
    changes: _containers.RepeatedCompositeFieldContainer[PermissionGrant]
    reason: str
    request_id: str
    suspended_for_seconds: int
    def __init__(self, expected_revision: _Optional[int] = ..., changes: _Optional[_Iterable[_Union[PermissionGrant, _Mapping]]] = ..., reason: _Optional[str] = ..., request_id: _Optional[str] = ..., suspended_for_seconds: _Optional[int] = ...) -> None: ...

class RequestPermissionChangeResponse(_message.Message):
    __slots__ = ("ask_id", "policy_revision")
    ASK_ID_FIELD_NUMBER: _ClassVar[int]
    POLICY_REVISION_FIELD_NUMBER: _ClassVar[int]
    ask_id: str
    policy_revision: int
    def __init__(self, ask_id: _Optional[str] = ..., policy_revision: _Optional[int] = ...) -> None: ...

class ApplyApprovedPermissionChangeRequest(_message.Message):
    __slots__ = ("ask_id",)
    ASK_ID_FIELD_NUMBER: _ClassVar[int]
    ask_id: str
    def __init__(self, ask_id: _Optional[str] = ...) -> None: ...

class ApplyApprovedPermissionChangeResponse(_message.Message):
    __slots__ = ("policy",)
    POLICY_FIELD_NUMBER: _ClassVar[int]
    policy: PermissionPolicy
    def __init__(self, policy: _Optional[_Union[PermissionPolicy, _Mapping]] = ...) -> None: ...

class SetProtectionSuspensionRequest(_message.Message):
    __slots__ = ("expected_revision", "suspended_for_seconds", "reason")
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    SUSPENDED_FOR_SECONDS_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    expected_revision: int
    suspended_for_seconds: int
    reason: str
    def __init__(self, expected_revision: _Optional[int] = ..., suspended_for_seconds: _Optional[int] = ..., reason: _Optional[str] = ...) -> None: ...

class SetProtectionSuspensionResponse(_message.Message):
    __slots__ = ("policy",)
    POLICY_FIELD_NUMBER: _ClassVar[int]
    policy: PermissionPolicy
    def __init__(self, policy: _Optional[_Union[PermissionPolicy, _Mapping]] = ...) -> None: ...
