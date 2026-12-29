from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class Cursor(_message.Message):
    __slots__ = ("captured_unix_ms", "message_id")
    CAPTURED_UNIX_MS_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_ID_FIELD_NUMBER: _ClassVar[int]
    captured_unix_ms: int
    message_id: str
    def __init__(self, captured_unix_ms: _Optional[int] = ..., message_id: _Optional[str] = ...) -> None: ...

class MessageSummary(_message.Message):
    __slots__ = ("account_id", "message_id", "thread_id", "subject", "sender", "snippet", "label_ids", "provider_internal_date", "captured_unix_ms", "match_source", "match_part_path")
    ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_ID_FIELD_NUMBER: _ClassVar[int]
    THREAD_ID_FIELD_NUMBER: _ClassVar[int]
    SUBJECT_FIELD_NUMBER: _ClassVar[int]
    SENDER_FIELD_NUMBER: _ClassVar[int]
    SNIPPET_FIELD_NUMBER: _ClassVar[int]
    LABEL_IDS_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_INTERNAL_DATE_FIELD_NUMBER: _ClassVar[int]
    CAPTURED_UNIX_MS_FIELD_NUMBER: _ClassVar[int]
    MATCH_SOURCE_FIELD_NUMBER: _ClassVar[int]
    MATCH_PART_PATH_FIELD_NUMBER: _ClassVar[int]
    account_id: str
    message_id: str
    thread_id: str
    subject: str
    sender: str
    snippet: str
    label_ids: _containers.RepeatedScalarFieldContainer[str]
    provider_internal_date: str
    captured_unix_ms: int
    match_source: str
    match_part_path: _containers.RepeatedScalarFieldContainer[int]
    def __init__(self, account_id: _Optional[str] = ..., message_id: _Optional[str] = ..., thread_id: _Optional[str] = ..., subject: _Optional[str] = ..., sender: _Optional[str] = ..., snippet: _Optional[str] = ..., label_ids: _Optional[_Iterable[str]] = ..., provider_internal_date: _Optional[str] = ..., captured_unix_ms: _Optional[int] = ..., match_source: _Optional[str] = ..., match_part_path: _Optional[_Iterable[int]] = ...) -> None: ...

class Header(_message.Message):
    __slots__ = ("name", "value")
    NAME_FIELD_NUMBER: _ClassVar[int]
    VALUE_FIELD_NUMBER: _ClassVar[int]
    name: str
    value: str
    def __init__(self, name: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...

class MimePart(_message.Message):
    __slots__ = ("part_id", "mime_type", "filename", "headers", "body_base64url", "attachment_id", "size_bytes", "parts")
    PART_ID_FIELD_NUMBER: _ClassVar[int]
    MIME_TYPE_FIELD_NUMBER: _ClassVar[int]
    FILENAME_FIELD_NUMBER: _ClassVar[int]
    HEADERS_FIELD_NUMBER: _ClassVar[int]
    BODY_BASE64URL_FIELD_NUMBER: _ClassVar[int]
    ATTACHMENT_ID_FIELD_NUMBER: _ClassVar[int]
    SIZE_BYTES_FIELD_NUMBER: _ClassVar[int]
    PARTS_FIELD_NUMBER: _ClassVar[int]
    part_id: str
    mime_type: str
    filename: str
    headers: _containers.RepeatedCompositeFieldContainer[Header]
    body_base64url: str
    attachment_id: str
    size_bytes: int
    parts: _containers.RepeatedCompositeFieldContainer[MimePart]
    def __init__(self, part_id: _Optional[str] = ..., mime_type: _Optional[str] = ..., filename: _Optional[str] = ..., headers: _Optional[_Iterable[_Union[Header, _Mapping]]] = ..., body_base64url: _Optional[str] = ..., attachment_id: _Optional[str] = ..., size_bytes: _Optional[int] = ..., parts: _Optional[_Iterable[_Union[MimePart, _Mapping]]] = ...) -> None: ...

class Message(_message.Message):
    __slots__ = ("summary", "payload", "html_text", "plain_text", "plain_text_available")
    SUMMARY_FIELD_NUMBER: _ClassVar[int]
    PAYLOAD_FIELD_NUMBER: _ClassVar[int]
    HTML_TEXT_FIELD_NUMBER: _ClassVar[int]
    PLAIN_TEXT_FIELD_NUMBER: _ClassVar[int]
    PLAIN_TEXT_AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    summary: MessageSummary
    payload: MimePart
    html_text: str
    plain_text: str
    plain_text_available: bool
    def __init__(self, summary: _Optional[_Union[MessageSummary, _Mapping]] = ..., payload: _Optional[_Union[MimePart, _Mapping]] = ..., html_text: _Optional[str] = ..., plain_text: _Optional[str] = ..., plain_text_available: _Optional[bool] = ...) -> None: ...

class ListMessagesRequest(_message.Message):
    __slots__ = ("account_id", "limit", "cursor", "thread_id", "references_message_id", "label_id", "query")
    ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    CURSOR_FIELD_NUMBER: _ClassVar[int]
    THREAD_ID_FIELD_NUMBER: _ClassVar[int]
    REFERENCES_MESSAGE_ID_FIELD_NUMBER: _ClassVar[int]
    LABEL_ID_FIELD_NUMBER: _ClassVar[int]
    QUERY_FIELD_NUMBER: _ClassVar[int]
    account_id: str
    limit: int
    cursor: Cursor
    thread_id: str
    references_message_id: str
    label_id: str
    query: str
    def __init__(self, account_id: _Optional[str] = ..., limit: _Optional[int] = ..., cursor: _Optional[_Union[Cursor, _Mapping]] = ..., thread_id: _Optional[str] = ..., references_message_id: _Optional[str] = ..., label_id: _Optional[str] = ..., query: _Optional[str] = ...) -> None: ...

class ListMessagesResponse(_message.Message):
    __slots__ = ("messages", "next", "capture_coverage")
    MESSAGES_FIELD_NUMBER: _ClassVar[int]
    NEXT_FIELD_NUMBER: _ClassVar[int]
    CAPTURE_COVERAGE_FIELD_NUMBER: _ClassVar[int]
    messages: _containers.RepeatedCompositeFieldContainer[MessageSummary]
    next: Cursor
    capture_coverage: str
    def __init__(self, messages: _Optional[_Iterable[_Union[MessageSummary, _Mapping]]] = ..., next: _Optional[_Union[Cursor, _Mapping]] = ..., capture_coverage: _Optional[str] = ...) -> None: ...

class GetMessageRequest(_message.Message):
    __slots__ = ("account_id", "message_id")
    ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_ID_FIELD_NUMBER: _ClassVar[int]
    account_id: str
    message_id: str
    def __init__(self, account_id: _Optional[str] = ..., message_id: _Optional[str] = ...) -> None: ...

class GetMessageResponse(_message.Message):
    __slots__ = ("message",)
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    message: Message
    def __init__(self, message: _Optional[_Union[Message, _Mapping]] = ...) -> None: ...

class GetAttachmentRequest(_message.Message):
    __slots__ = ("account_id", "message_id", "attachment_id")
    ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_ID_FIELD_NUMBER: _ClassVar[int]
    ATTACHMENT_ID_FIELD_NUMBER: _ClassVar[int]
    account_id: str
    message_id: str
    attachment_id: str
    def __init__(self, account_id: _Optional[str] = ..., message_id: _Optional[str] = ..., attachment_id: _Optional[str] = ...) -> None: ...

class GetAttachmentResponse(_message.Message):
    __slots__ = ("filename", "media_type", "content")
    FILENAME_FIELD_NUMBER: _ClassVar[int]
    MEDIA_TYPE_FIELD_NUMBER: _ClassVar[int]
    CONTENT_FIELD_NUMBER: _ClassVar[int]
    filename: str
    media_type: str
    content: bytes
    def __init__(self, filename: _Optional[str] = ..., media_type: _Optional[str] = ..., content: _Optional[bytes] = ...) -> None: ...

class OrganizeMessageRequest(_message.Message):
    __slots__ = ("account_id", "message_id", "action")
    ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_ID_FIELD_NUMBER: _ClassVar[int]
    ACTION_FIELD_NUMBER: _ClassVar[int]
    account_id: str
    message_id: str
    action: str
    def __init__(self, account_id: _Optional[str] = ..., message_id: _Optional[str] = ..., action: _Optional[str] = ...) -> None: ...

class OrganizeMessageResponse(_message.Message):
    __slots__ = ("message_id", "label_ids", "capture_refresh_required")
    MESSAGE_ID_FIELD_NUMBER: _ClassVar[int]
    LABEL_IDS_FIELD_NUMBER: _ClassVar[int]
    CAPTURE_REFRESH_REQUIRED_FIELD_NUMBER: _ClassVar[int]
    message_id: str
    label_ids: _containers.RepeatedScalarFieldContainer[str]
    capture_refresh_required: bool
    def __init__(self, message_id: _Optional[str] = ..., label_ids: _Optional[_Iterable[str]] = ..., capture_refresh_required: _Optional[bool] = ...) -> None: ...

class SemanticSearchRequest(_message.Message):
    __slots__ = ("account_id", "query", "limit", "cursor")
    ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    QUERY_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    CURSOR_FIELD_NUMBER: _ClassVar[int]
    account_id: str
    query: str
    limit: int
    cursor: Cursor
    def __init__(self, account_id: _Optional[str] = ..., query: _Optional[str] = ..., limit: _Optional[int] = ..., cursor: _Optional[_Union[Cursor, _Mapping]] = ...) -> None: ...

class SemanticHit(_message.Message):
    __slots__ = ("message", "score")
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    SCORE_FIELD_NUMBER: _ClassVar[int]
    message: MessageSummary
    score: float
    def __init__(self, message: _Optional[_Union[MessageSummary, _Mapping]] = ..., score: _Optional[float] = ...) -> None: ...

class SemanticSearchResponse(_message.Message):
    __slots__ = ("hits", "next", "rank_scope", "capture_coverage")
    HITS_FIELD_NUMBER: _ClassVar[int]
    NEXT_FIELD_NUMBER: _ClassVar[int]
    RANK_SCOPE_FIELD_NUMBER: _ClassVar[int]
    CAPTURE_COVERAGE_FIELD_NUMBER: _ClassVar[int]
    hits: _containers.RepeatedCompositeFieldContainer[SemanticHit]
    next: Cursor
    rank_scope: str
    capture_coverage: str
    def __init__(self, hits: _Optional[_Iterable[_Union[SemanticHit, _Mapping]]] = ..., next: _Optional[_Union[Cursor, _Mapping]] = ..., rank_scope: _Optional[str] = ..., capture_coverage: _Optional[str] = ...) -> None: ...

class WaitForVerificationCodeRequest(_message.Message):
    __slots__ = ("account_id", "sender_query", "purpose", "since_unix", "timeout_seconds", "exclude_code")
    ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    SENDER_QUERY_FIELD_NUMBER: _ClassVar[int]
    PURPOSE_FIELD_NUMBER: _ClassVar[int]
    SINCE_UNIX_FIELD_NUMBER: _ClassVar[int]
    TIMEOUT_SECONDS_FIELD_NUMBER: _ClassVar[int]
    EXCLUDE_CODE_FIELD_NUMBER: _ClassVar[int]
    account_id: str
    sender_query: str
    purpose: str
    since_unix: int
    timeout_seconds: int
    exclude_code: str
    def __init__(self, account_id: _Optional[str] = ..., sender_query: _Optional[str] = ..., purpose: _Optional[str] = ..., since_unix: _Optional[int] = ..., timeout_seconds: _Optional[int] = ..., exclude_code: _Optional[str] = ...) -> None: ...

class WaitForVerificationCodeResponse(_message.Message):
    __slots__ = ("found", "account_id", "message_id", "thread_id", "code", "sender", "subject", "received_unix", "search_scope")
    FOUND_FIELD_NUMBER: _ClassVar[int]
    ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_ID_FIELD_NUMBER: _ClassVar[int]
    THREAD_ID_FIELD_NUMBER: _ClassVar[int]
    CODE_FIELD_NUMBER: _ClassVar[int]
    SENDER_FIELD_NUMBER: _ClassVar[int]
    SUBJECT_FIELD_NUMBER: _ClassVar[int]
    RECEIVED_UNIX_FIELD_NUMBER: _ClassVar[int]
    SEARCH_SCOPE_FIELD_NUMBER: _ClassVar[int]
    found: bool
    account_id: str
    message_id: str
    thread_id: str
    code: str
    sender: str
    subject: str
    received_unix: int
    search_scope: str
    def __init__(self, found: _Optional[bool] = ..., account_id: _Optional[str] = ..., message_id: _Optional[str] = ..., thread_id: _Optional[str] = ..., code: _Optional[str] = ..., sender: _Optional[str] = ..., subject: _Optional[str] = ..., received_unix: _Optional[int] = ..., search_scope: _Optional[str] = ...) -> None: ...
