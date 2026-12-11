from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class PublicationIntent(_message.Message):
    __slots__ = ("id", "draft_id", "version", "source_revision_id", "body_sha256", "destination", "desired_local_date", "time_zone", "daypart", "status", "created_at")
    ID_FIELD_NUMBER: _ClassVar[int]
    DRAFT_ID_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    SOURCE_REVISION_ID_FIELD_NUMBER: _ClassVar[int]
    BODY_SHA256_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_FIELD_NUMBER: _ClassVar[int]
    DESIRED_LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    TIME_ZONE_FIELD_NUMBER: _ClassVar[int]
    DAYPART_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    id: str
    draft_id: str
    version: int
    source_revision_id: str
    body_sha256: str
    destination: str
    desired_local_date: str
    time_zone: str
    daypart: str
    status: str
    created_at: str
    def __init__(self, id: _Optional[str] = ..., draft_id: _Optional[str] = ..., version: _Optional[int] = ..., source_revision_id: _Optional[str] = ..., body_sha256: _Optional[str] = ..., destination: _Optional[str] = ..., desired_local_date: _Optional[str] = ..., time_zone: _Optional[str] = ..., daypart: _Optional[str] = ..., status: _Optional[str] = ..., created_at: _Optional[str] = ...) -> None: ...

class ListPublicationIntentsRequest(_message.Message):
    __slots__ = ("draft_id", "destination")
    DRAFT_ID_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_FIELD_NUMBER: _ClassVar[int]
    draft_id: str
    destination: str
    def __init__(self, draft_id: _Optional[str] = ..., destination: _Optional[str] = ...) -> None: ...

class ListPublicationIntentsResponse(_message.Message):
    __slots__ = ("intents",)
    INTENTS_FIELD_NUMBER: _ClassVar[int]
    intents: _containers.RepeatedCompositeFieldContainer[PublicationIntent]
    def __init__(self, intents: _Optional[_Iterable[_Union[PublicationIntent, _Mapping]]] = ...) -> None: ...

class SetPublicationIntentRequest(_message.Message):
    __slots__ = ("draft_id", "destination", "desired_local_date", "time_zone", "daypart", "expected_revision_id", "expected_body", "expected_intent_version", "idempotency_key")
    DRAFT_ID_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_FIELD_NUMBER: _ClassVar[int]
    DESIRED_LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    TIME_ZONE_FIELD_NUMBER: _ClassVar[int]
    DAYPART_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_BODY_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_INTENT_VERSION_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    draft_id: str
    destination: str
    desired_local_date: str
    time_zone: str
    daypart: str
    expected_revision_id: str
    expected_body: str
    expected_intent_version: int
    idempotency_key: str
    def __init__(self, draft_id: _Optional[str] = ..., destination: _Optional[str] = ..., desired_local_date: _Optional[str] = ..., time_zone: _Optional[str] = ..., daypart: _Optional[str] = ..., expected_revision_id: _Optional[str] = ..., expected_body: _Optional[str] = ..., expected_intent_version: _Optional[int] = ..., idempotency_key: _Optional[str] = ...) -> None: ...

class SetPublicationIntentResponse(_message.Message):
    __slots__ = ("intent",)
    INTENT_FIELD_NUMBER: _ClassVar[int]
    intent: PublicationIntent
    def __init__(self, intent: _Optional[_Union[PublicationIntent, _Mapping]] = ...) -> None: ...
