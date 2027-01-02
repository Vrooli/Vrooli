from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class SharedField(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    SHARED_FIELD_UNSPECIFIED: _ClassVar[SharedField]
    SHARED_FIELD_RESULT: _ClassVar[SharedField]
    SHARED_FIELD_PROMISED_BOUNDARY: _ClassVar[SharedField]
    SHARED_FIELD_STATUS: _ClassVar[SharedField]
    SHARED_FIELD_UPDATED_AT: _ClassVar[SharedField]
    SHARED_FIELD_FORECAST: _ClassVar[SharedField]
    SHARED_FIELD_COMPLETION_CRITERIA: _ClassVar[SharedField]
    SHARED_FIELD_REASON: _ClassVar[SharedField]
    SHARED_FIELD_NOTE: _ClassVar[SharedField]
    SHARED_FIELD_HISTORY: _ClassVar[SharedField]
SHARED_FIELD_UNSPECIFIED: SharedField
SHARED_FIELD_RESULT: SharedField
SHARED_FIELD_PROMISED_BOUNDARY: SharedField
SHARED_FIELD_STATUS: SharedField
SHARED_FIELD_UPDATED_AT: SharedField
SHARED_FIELD_FORECAST: SharedField
SHARED_FIELD_COMPLETION_CRITERIA: SharedField
SHARED_FIELD_REASON: SharedField
SHARED_FIELD_NOTE: SharedField
SHARED_FIELD_HISTORY: SharedField

class ShareSelection(_message.Message):
    __slots__ = ("commitment_id", "public_result", "public_completion_criteria", "public_reason", "public_note")
    COMMITMENT_ID_FIELD_NUMBER: _ClassVar[int]
    PUBLIC_RESULT_FIELD_NUMBER: _ClassVar[int]
    PUBLIC_COMPLETION_CRITERIA_FIELD_NUMBER: _ClassVar[int]
    PUBLIC_REASON_FIELD_NUMBER: _ClassVar[int]
    PUBLIC_NOTE_FIELD_NUMBER: _ClassVar[int]
    commitment_id: str
    public_result: str
    public_completion_criteria: str
    public_reason: str
    public_note: str
    def __init__(self, commitment_id: _Optional[str] = ..., public_result: _Optional[str] = ..., public_completion_criteria: _Optional[str] = ..., public_reason: _Optional[str] = ..., public_note: _Optional[str] = ...) -> None: ...

class ShareDraft(_message.Message):
    __slots__ = ("recipient_code", "expires_at_unix_seconds", "fields", "records")
    RECIPIENT_CODE_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_UNIX_SECONDS_FIELD_NUMBER: _ClassVar[int]
    FIELDS_FIELD_NUMBER: _ClassVar[int]
    RECORDS_FIELD_NUMBER: _ClassVar[int]
    recipient_code: str
    expires_at_unix_seconds: int
    fields: _containers.RepeatedScalarFieldContainer[SharedField]
    records: _containers.RepeatedCompositeFieldContainer[ShareSelection]
    def __init__(self, recipient_code: _Optional[str] = ..., expires_at_unix_seconds: _Optional[int] = ..., fields: _Optional[_Iterable[_Union[SharedField, str]]] = ..., records: _Optional[_Iterable[_Union[ShareSelection, _Mapping]]] = ...) -> None: ...

class PromisedBoundary(_message.Message):
    __slots__ = ("value", "timezone")
    VALUE_FIELD_NUMBER: _ClassVar[int]
    TIMEZONE_FIELD_NUMBER: _ClassVar[int]
    value: str
    timezone: str
    def __init__(self, value: _Optional[str] = ..., timezone: _Optional[str] = ...) -> None: ...

class SharedPromiseRevision(_message.Message):
    __slots__ = ("promised_boundary", "recorded_at_unix_seconds")
    PROMISED_BOUNDARY_FIELD_NUMBER: _ClassVar[int]
    RECORDED_AT_UNIX_SECONDS_FIELD_NUMBER: _ClassVar[int]
    promised_boundary: PromisedBoundary
    recorded_at_unix_seconds: int
    def __init__(self, promised_boundary: _Optional[_Union[PromisedBoundary, _Mapping]] = ..., recorded_at_unix_seconds: _Optional[int] = ...) -> None: ...

class SharedHistory(_message.Message):
    __slots__ = ("revisions",)
    REVISIONS_FIELD_NUMBER: _ClassVar[int]
    revisions: _containers.RepeatedCompositeFieldContainer[SharedPromiseRevision]
    def __init__(self, revisions: _Optional[_Iterable[_Union[SharedPromiseRevision, _Mapping]]] = ...) -> None: ...

class SharedCommitment(_message.Message):
    __slots__ = ("result", "promised_boundary", "status", "updated_at_unix_seconds", "forecast_date", "completion_criteria", "reason", "note", "history")
    RESULT_FIELD_NUMBER: _ClassVar[int]
    PROMISED_BOUNDARY_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_UNIX_SECONDS_FIELD_NUMBER: _ClassVar[int]
    FORECAST_DATE_FIELD_NUMBER: _ClassVar[int]
    COMPLETION_CRITERIA_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    NOTE_FIELD_NUMBER: _ClassVar[int]
    HISTORY_FIELD_NUMBER: _ClassVar[int]
    result: str
    promised_boundary: PromisedBoundary
    status: str
    updated_at_unix_seconds: int
    forecast_date: str
    completion_criteria: str
    reason: str
    note: str
    history: SharedHistory
    def __init__(self, result: _Optional[str] = ..., promised_boundary: _Optional[_Union[PromisedBoundary, _Mapping]] = ..., status: _Optional[str] = ..., updated_at_unix_seconds: _Optional[int] = ..., forecast_date: _Optional[str] = ..., completion_criteria: _Optional[str] = ..., reason: _Optional[str] = ..., note: _Optional[str] = ..., history: _Optional[_Union[SharedHistory, _Mapping]] = ...) -> None: ...

class ViewerProjection(_message.Message):
    __slots__ = ("commitments",)
    COMMITMENTS_FIELD_NUMBER: _ClassVar[int]
    commitments: _containers.RepeatedCompositeFieldContainer[SharedCommitment]
    def __init__(self, commitments: _Optional[_Iterable[_Union[SharedCommitment, _Mapping]]] = ...) -> None: ...

class ShareGrant(_message.Message):
    __slots__ = ("grant_id", "owner_code", "draft", "created_at_unix_seconds", "revoked_at_unix_seconds", "version")
    GRANT_ID_FIELD_NUMBER: _ClassVar[int]
    OWNER_CODE_FIELD_NUMBER: _ClassVar[int]
    DRAFT_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_UNIX_SECONDS_FIELD_NUMBER: _ClassVar[int]
    REVOKED_AT_UNIX_SECONDS_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    grant_id: str
    owner_code: str
    draft: ShareDraft
    created_at_unix_seconds: int
    revoked_at_unix_seconds: int
    version: int
    def __init__(self, grant_id: _Optional[str] = ..., owner_code: _Optional[str] = ..., draft: _Optional[_Union[ShareDraft, _Mapping]] = ..., created_at_unix_seconds: _Optional[int] = ..., revoked_at_unix_seconds: _Optional[int] = ..., version: _Optional[int] = ...) -> None: ...

class PreviewProjectionRequest(_message.Message):
    __slots__ = ("draft",)
    DRAFT_FIELD_NUMBER: _ClassVar[int]
    draft: ShareDraft
    def __init__(self, draft: _Optional[_Union[ShareDraft, _Mapping]] = ...) -> None: ...

class PreviewProjectionResponse(_message.Message):
    __slots__ = ("projection", "preview_digest")
    PROJECTION_FIELD_NUMBER: _ClassVar[int]
    PREVIEW_DIGEST_FIELD_NUMBER: _ClassVar[int]
    projection: ViewerProjection
    preview_digest: str
    def __init__(self, projection: _Optional[_Union[ViewerProjection, _Mapping]] = ..., preview_digest: _Optional[str] = ...) -> None: ...

class CreateGrantRequest(_message.Message):
    __slots__ = ("draft", "preview_digest")
    DRAFT_FIELD_NUMBER: _ClassVar[int]
    PREVIEW_DIGEST_FIELD_NUMBER: _ClassVar[int]
    draft: ShareDraft
    preview_digest: str
    def __init__(self, draft: _Optional[_Union[ShareDraft, _Mapping]] = ..., preview_digest: _Optional[str] = ...) -> None: ...

class CreateGrantResponse(_message.Message):
    __slots__ = ("grant",)
    GRANT_FIELD_NUMBER: _ClassVar[int]
    grant: ShareGrant
    def __init__(self, grant: _Optional[_Union[ShareGrant, _Mapping]] = ...) -> None: ...

class ListOwnerGrantsRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListOwnerGrantsResponse(_message.Message):
    __slots__ = ("grants",)
    GRANTS_FIELD_NUMBER: _ClassVar[int]
    grants: _containers.RepeatedCompositeFieldContainer[ShareGrant]
    def __init__(self, grants: _Optional[_Iterable[_Union[ShareGrant, _Mapping]]] = ...) -> None: ...

class RevokeGrantRequest(_message.Message):
    __slots__ = ("grant_id",)
    GRANT_ID_FIELD_NUMBER: _ClassVar[int]
    grant_id: str
    def __init__(self, grant_id: _Optional[str] = ...) -> None: ...

class RevokeGrantResponse(_message.Message):
    __slots__ = ("grant",)
    GRANT_FIELD_NUMBER: _ClassVar[int]
    grant: ShareGrant
    def __init__(self, grant: _Optional[_Union[ShareGrant, _Mapping]] = ...) -> None: ...

class ViewGrantedRecordsRequest(_message.Message):
    __slots__ = ("owner_code", "grant_id", "after")
    OWNER_CODE_FIELD_NUMBER: _ClassVar[int]
    GRANT_ID_FIELD_NUMBER: _ClassVar[int]
    AFTER_FIELD_NUMBER: _ClassVar[int]
    owner_code: str
    grant_id: str
    after: str
    def __init__(self, owner_code: _Optional[str] = ..., grant_id: _Optional[str] = ..., after: _Optional[str] = ...) -> None: ...

class ViewGrantedRecordsResponse(_message.Message):
    __slots__ = ("projection", "cursor")
    PROJECTION_FIELD_NUMBER: _ClassVar[int]
    CURSOR_FIELD_NUMBER: _ClassVar[int]
    projection: ViewerProjection
    cursor: str
    def __init__(self, projection: _Optional[_Union[ViewerProjection, _Mapping]] = ..., cursor: _Optional[str] = ...) -> None: ...
